package rides

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"time"

	"github.com/mohammed-r9/taxi-api/db"
	"github.com/mohammed-r9/taxi-api/internal/apperrors"
	"github.com/mohammed-r9/taxi-api/internal/drivers"
	"github.com/mohammed-r9/taxi-api/internal/geo"
	"github.com/mohammed-r9/taxi-api/nats"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"
	"github.com/uber/h3-go/v4"
)

const (
	dispatchSearchRings = 2
	dispatchMaxDrivers  = 10
	dispatchTimeout     = 10 * time.Second
)

type Dispatcher struct {
	client *nats.Client
	rdb    *redis.Client
	logger *zerolog.Logger
}

func NewDispatcher(client *nats.Client, rdb *redis.Client, logger *zerolog.Logger) *Dispatcher {
	return &Dispatcher{client: client, rdb: rdb, logger: logger}
}

type dispatchCandidate struct {
	driverID string
	distance float64
}

// ensures the ride stream and starts its consumers.
// Consumers are stopped when the nats client is closed
func RegisterEvents(
	ctx context.Context,
	client *nats.Client,
	rdb *redis.Client,
	_ db.Querier,
	logger *zerolog.Logger,
) error {
	err := client.EnsureStream(ctx, jetstream.StreamConfig{
		Name:        natsRideStream,
		Description: "ride dispatch events",
		Subjects:    []string{natsRideDispatch},
		MaxAge:      24 * time.Hour,
	})
	if err != nil {
		return err
	}

	dispatcher := NewDispatcher(client, rdb, logger)

	return client.Consume(ctx, natsRideStream, jetstream.ConsumerConfig{
		Durable:       natsRideConsumer,
		AckPolicy:     jetstream.AckExplicitPolicy,
		FilterSubject: natsRideDispatch,
		AckWait:       30 * time.Second,
		MaxDeliver:    5,
		MaxAckPending: 64,
		BackOff:       []time.Duration{time.Second, 5 * time.Second, 30 * time.Second},
	}, func(msg jetstream.Msg) {
		dispatcher.handleRideDispatch(ctx, msg)
	})
}

func (d *Dispatcher) handleRideDispatch(ctx context.Context, msg jetstream.Msg) {
	var event RideDispatchEvent
	if err := json.Unmarshal(msg.Data(), &event); err != nil {
		d.logger.Error().
			Err(err).
			Str("subject", msg.Subject()).
			Msg("discarding invalid ride dispatch event")
		_ = msg.TermWithReason("invalid payload")
		return
	}
	if !event.Origin.Valid() {
		d.logger.Error().
			Int64("ride_id", event.RideID).
			Msg("discarding ride dispatch event with invalid origin")
		_ = msg.TermWithReason("invalid origin")
		return
	}

	ctx, cancel := context.WithTimeout(ctx, dispatchTimeout)
	defer cancel()

	driverIDs, err := d.dispatchRide(ctx, event)
	if err != nil {
		d.logger.Error().
			Err(err).
			Int64("ride_id", event.RideID).
			Int64("user_id", event.UserID).
			Msg("failed to dispatch ride")
		_ = msg.Nak()
		return
	}

	if err := d.notifyCandidates(ctx, event, driverIDs); err != nil {
		d.logger.Error().
			Err(err).
			Int64("ride_id", event.RideID).
			Msg("failed to notify ride candidates")
		_ = msg.Nak()
		return
	}

	d.logger.Info().
		Int64("ride_id", event.RideID).
		Int64("user_id", event.UserID).
		Int("candidates", len(driverIDs)).
		Msg("ride candidates notified")

	_ = msg.Ack()
}

// finds the closest available drivers and stores them as ride candidates
func (d *Dispatcher) dispatchRide(ctx context.Context, event RideDispatchEvent) ([]int64, error) {
	candidates, err := d.nearbyDrivers(ctx, event.Origin)
	if err != nil {
		return nil, err
	}

	driverIDs := make([]int64, 0, len(candidates))
	members := make([]any, 0, len(candidates))
	for _, candidate := range candidates {
		driverID, err := strconv.ParseInt(candidate.driverID, 10, 64)
		if err != nil {
			continue
		}
		driverIDs = append(driverIDs, driverID)
		members = append(members, candidate.driverID)
	}
	if len(driverIDs) == 0 {
		return nil, apperrors.Here(apperrors.NoDriversAvailable)
	}

	key := rideCandidatesKey(event.RideID)
	if err := d.rdb.SAdd(ctx, key, members...).Err(); err != nil {
		return nil, apperrors.Here(err)
	}
	if err := d.rdb.Expire(ctx, key, rideCandidatesExpiry).Err(); err != nil {
		return nil, apperrors.Here(err)
	}

	return driverIDs, nil
}

func (d *Dispatcher) notifyCandidates(_ context.Context, event RideDispatchEvent, driverIDs []int64) error {
	payload, err := json.Marshal(drivers.RideCandidatesEvent{
		RideID:      event.RideID,
		UserID:      event.UserID,
		Origin:      event.Origin,
		Destination: event.Destination,
		Fare:        event.Fare,
		ETA:         event.ETA,
		ExpiresAt:   time.Now().UTC().Add(rideCandidatesExpiry),
		DriverIDs:   driverIDs,
	})
	if err != nil {
		return apperrors.Here(err)
	}

	if err := d.client.Conn.Publish(drivers.RideCandidatesSubject, payload); err != nil {
		return apperrors.Here(err)
	}
	return nil
}

func (d *Dispatcher) nearbyDrivers(ctx context.Context, origin geo.Location) ([]dispatchCandidate, error) {
	originCell, err := geo.H3Cell(origin)
	if err != nil {
		return nil, apperrors.Here(err)
	}

	rings, err := h3.GridDiskDistances(originCell, dispatchSearchRings)
	if err != nil {
		return nil, apperrors.Here(err)
	}

	onRideList, err := d.rdb.HKeys(ctx, drivers.DriverOnRideKey).Result()
	if err != nil {
		return nil, apperrors.Here(err)
	}
	onRide := make(map[string]struct{}, len(onRideList))
	for _, driverID := range onRideList {
		onRide[driverID] = struct{}{}
	}

	type cellQuery struct {
		cell h3.Cell
		key  string
		cmd  *redis.StringSliceCmd
	}
	pipe := d.rdb.Pipeline()
	queries := make([]cellQuery, 0)
	for _, ring := range rings {
		for _, cell := range ring {
			key := drivers.DriverCellKey(cell)
			queries = append(queries, cellQuery{
				cell: cell,
				key:  key,
				cmd:  pipe.SMembers(ctx, key),
			})
		}
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return nil, apperrors.Here(err)
	}

	originLatLng := h3.NewLatLng(origin.Latitude, origin.Longitude)
	candidates := make([]dispatchCandidate, 0)
	for _, q := range queries {
		members, err := q.cmd.Result()
		if err != nil {
			return nil, apperrors.Here(err)
		}
		if len(members) == 0 {
			continue
		}

		center, err := h3.CellToLatLng(q.cell)
		if err != nil {
			return nil, apperrors.Here(err)
		}
		distance := h3.GreatCircleDistanceM(originLatLng, center)
		for _, member := range members {
			if _, ok := onRide[member]; ok {
				continue
			}
			candidates = append(candidates, dispatchCandidate{
				driverID: member,
				distance: distance,
			})
		}
	}

	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].distance < candidates[j].distance
	})

	seen := make(map[string]struct{}, len(candidates))
	nearest := candidates[:0]
	for _, candidate := range candidates {
		if _, ok := seen[candidate.driverID]; ok {
			continue
		}
		seen[candidate.driverID] = struct{}{}
		nearest = append(nearest, candidate)
		if len(nearest) == dispatchMaxDrivers {
			break
		}
	}
	return nearest, nil
}
