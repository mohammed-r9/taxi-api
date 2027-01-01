package rides

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/mohammed-r9/taxi-api/broker"
	"github.com/mohammed-r9/taxi-api/internal/apperrors"
	"github.com/mohammed-r9/taxi-api/internal/geo"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"
)

type RideExpansionEvent struct {
	RideID int64 `json:"ride_id"`
}

type rideSearchState struct {
	RideID          int64        `json:"ride_id"`
	UserID          int64        `json:"user_id"`
	Origin          geo.Location `json:"origin"`
	Destination     geo.Location `json:"destination"`
	Fare            float64      `json:"fare"`
	ETA             time.Time    `json:"eta"`
	Rings           int          `json:"rings"`
	Round           int          `json:"round"`
	NextExpansionAt time.Time    `json:"next_expansion_at"`
}

func (s rideSearchState) acceptRadiusMeters() float64 {
	extraRings := max(s.Rings-dispatchSearchRings, 0)
	return searchAcceptBaseRadiusMeters + float64(extraRings)*searchRadiusPerRingMeters
}

func publishRideExpansion(ctx context.Context, logger *zerolog.Logger, client *broker.Client, rideID int64) error {
	payload, err := json.Marshal(RideExpansionEvent{RideID: rideID})
	if err != nil {
		return apperrors.Here(err)
	}

	_, err = client.PublishJS(ctx, natsRideExpand, payload,
		jetstream.WithExpectStream(natsRideStream),
		jetstream.WithMsgID(fmt.Sprintf("ride-expand-%d", rideID)),
		jetstream.WithRetryAttempts(3),
	)
	if err != nil {
		return apperrors.Here(err)
	}

	logger.Info().
		Str("stream", natsRideStream).
		Str("subject", natsRideExpand).
		Msg("message published to jetstream")
	return nil
}

func saveRideSearchState(ctx context.Context, rdb *redis.Client, state rideSearchState) error {
	payload, err := json.Marshal(state)
	if err != nil {
		return apperrors.Here(err)
	}
	if err := rdb.Set(ctx, rideSearchKey(state.RideID), payload, rideSearchExpiry).Err(); err != nil {
		return apperrors.Here(err)
	}
	return nil
}

func loadRideSearchState(ctx context.Context, rdb *redis.Client, rideID int64) (rideSearchState, bool, error) {
	raw, err := rdb.Get(ctx, rideSearchKey(rideID)).Result()
	if errors.Is(err, redis.Nil) {
		return rideSearchState{}, false, nil
	}
	if err != nil {
		return rideSearchState{}, false, apperrors.Here(err)
	}

	var state rideSearchState
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		return rideSearchState{}, false, apperrors.Here(err)
	}
	return state, true, nil
}

func acquireRideLock(ctx context.Context, rdb *redis.Client, rideID int64) (bool, error) {
	ok, err := rdb.SetNX(ctx, rideLockKey(rideID), "1", rideLockExpiry).Result()
	if err != nil {
		return false, apperrors.Here(err)
	}
	return ok, nil
}

func acquireRideLockWait(ctx context.Context, rdb *redis.Client, rideID int64) (bool, error) {
	deadline := time.Now().Add(time.Second)
	for {
		ok, err := acquireRideLock(ctx, rdb, rideID)
		if err != nil || ok {
			return ok, err
		}
		if time.Now().After(deadline) {
			return false, nil
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func releaseRideLock(rdb *redis.Client, rideID int64) {
	_ = rdb.Del(context.Background(), rideLockKey(rideID)).Err()
}

func (d *Dispatcher) handleRideExpansion(ctx context.Context, msg jetstream.Msg) {
	var event RideExpansionEvent
	if err := json.Unmarshal(msg.Data(), &event); err != nil || event.RideID <= 0 {
		d.logger.Error().
			Err(err).
			Str("subject", msg.Subject()).
			Msg("discarding invalid ride expansion event")
		_ = msg.TermWithReason("invalid payload")
		return
	}

	ctx, cancel := context.WithTimeout(ctx, dispatchTimeout)
	defer cancel()

	locked, err := acquireRideLock(ctx, d.rdb, event.RideID)
	if err != nil {
		d.logger.Error().
			Err(err).
			Int64("ride_id", event.RideID).
			Msg("failed to acquire ride lock for expansion")
		_ = msg.NakWithDelay(searchRetryDelay)
		return
	}
	if !locked {
		_ = msg.NakWithDelay(searchLockRetryDelay)
		return
	}
	defer releaseRideLock(d.rdb, event.RideID)

	state, exists, err := loadRideSearchState(ctx, d.rdb, event.RideID)
	if err != nil {
		d.logger.Error().
			Err(err).
			Int64("ride_id", event.RideID).
			Msg("failed to load ride search state")
		_ = msg.NakWithDelay(searchRetryDelay)
		return
	}
	if !exists {
		_ = msg.Ack()
		d.logger.Info().
			Str("stream", natsRideStream).
			Str("subject", msg.Subject()).
			Msg("message consumed successfully")
		return
	}

	now := time.Now().UTC()
	if state.NextExpansionAt.After(now) {
		_ = msg.NakWithDelay(state.NextExpansionAt.Sub(now))
		return
	}

	if state.Round >= searchMaxRounds {
		if err := d.finalizeNoDrivers(ctx, state); err != nil {
			d.logger.Error().
				Err(err).
				Int64("ride_id", state.RideID).
				Msg("failed to finalize ride with no drivers")
			_ = msg.NakWithDelay(searchRetryDelay)
			return
		}
		_ = msg.Ack()
		d.logger.Info().
			Str("stream", natsRideStream).
			Str("subject", msg.Subject()).
			Msg("message consumed successfully")
		return
	}

	nextRings := min(state.Rings+searchRingStep, searchMaxRings)

	notified, err := d.dispatchCandidates(ctx, state, nextRings)
	if err != nil {
		d.logger.Error().
			Err(err).
			Int64("ride_id", state.RideID).
			Msg("failed to expand ride search")
		_ = msg.NakWithDelay(searchRetryDelay)
		return
	}

	state.Rings = nextRings
	state.Round++
	state.NextExpansionAt = now.Add(searchRoundTimeout)
	if err := saveRideSearchState(ctx, d.rdb, state); err != nil {
		d.logger.Error().
			Err(err).
			Int64("ride_id", state.RideID).
			Msg("failed to update ride search state")
		_ = msg.NakWithDelay(searchRetryDelay)
		return
	}

	d.logger.Info().
		Int64("ride_id", state.RideID).
		Int("rings", state.Rings).
		Int("round", state.Round).
		Int("candidates", notified).
		Msg("ride search expanded")

	_ = msg.NakWithDelay(searchRoundTimeout)
}

func (d *Dispatcher) finalizeNoDrivers(ctx context.Context, state rideSearchState) error {
	updated, err := d.store.MarkRideNoDrivers(ctx, state.RideID)
	if err != nil {
		return apperrors.Here(err)
	}

	if err := d.rdb.Del(
		ctx,
		rideSearchKey(state.RideID),
		rideCandidatesKey(state.RideID),
		userActiveRideKey(state.UserID),
	).Err(); err != nil {
		return apperrors.Here(err)
	}

	if updated > 0 {
		d.logger.Info().
			Int64("ride_id", state.RideID).
			Int64("user_id", state.UserID).
			Msg("ride marked as no_drivers")
	}
	return nil
}
