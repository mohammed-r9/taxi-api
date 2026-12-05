package rides

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/mohammed-r9/taxi-api/internal/apperrors"
	"github.com/mohammed-r9/taxi-api/nats"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/rs/zerolog"
)

type RideDispatchEvent struct {
	RideID      int64     `json:"ride_id"`
	UserID      int64     `json:"user_id"`
	Origin      Location  `json:"origin"`
	Destination Location  `json:"destination"`
	Fare        float64   `json:"fare"`
	ETA         time.Time `json:"eta"`
}

func EnsureRideStream(ctx context.Context, js jetstream.JetStream) error {
	_, err := js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:        natsRideStream,
		Description: "ride dispatch events",
		Subjects:    []string{natsRideDispatch},
		MaxAge:      24 * time.Hour,
	})
	if err != nil {
		return fmt.Errorf("ensure %s stream: %w", natsRideStream, err)
	}
	return nil
}

func publishRideDispatch(ctx context.Context, client *nats.Client, event RideDispatchEvent) error {
	payload, err := json.Marshal(event)
	if err != nil {
		return apperrors.Here(err)
	}

	_, err = client.JS.Publish(ctx, natsRideDispatch, payload,
		// Fail fast if the subject is not bound to the expected stream
		jetstream.WithExpectStream(natsRideStream),
		// De-duplicate retries for the same ride within the stream's window
		jetstream.WithMsgID(fmt.Sprintf("ride-dispatch-%d", event.RideID)),
		jetstream.WithRetryAttempts(3),
	)
	if err != nil {
		return apperrors.Here(err)
	}
	return nil
}

func StartRideDispatchConsumer(
	ctx context.Context,
	js jetstream.JetStream,
	logger *zerolog.Logger,
) (jetstream.ConsumeContext, error) {
	consumer, err := js.CreateOrUpdateConsumer(ctx, natsRideStream, jetstream.ConsumerConfig{
		Durable:       natsRideConsumer,
		AckPolicy:     jetstream.AckExplicitPolicy,
		FilterSubject: natsRideDispatch,
		AckWait:       30 * time.Second,
		MaxDeliver:    5,
		MaxAckPending: 64,
		BackOff:       []time.Duration{time.Second, 5 * time.Second, 30 * time.Second},
	})
	if err != nil {
		return nil, fmt.Errorf("create %s consumer: %w", natsRideConsumer, err)
	}

	return consumer.Consume(func(msg jetstream.Msg) {
		handleRideDispatch(logger, msg)
	})
}

// temp for now
func handleRideDispatch(logger *zerolog.Logger, msg jetstream.Msg) {
	var event RideDispatchEvent
	if err := json.Unmarshal(msg.Data(), &event); err != nil {
		logger.Error().
			Err(err).
			Str("subject", msg.Subject()).
			Msg("discarding invalid ride dispatch event")
		_ = msg.TermWithReason("invalid payload")
		return
	}

	logger.Info().
		Int64("ride_id", event.RideID).
		Int64("user_id", event.UserID).
		Msg("ride dispatch event received")

	_ = msg.Ack()
}
