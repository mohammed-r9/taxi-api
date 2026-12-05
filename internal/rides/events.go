package rides

import (
	"context"
	"encoding/json"
	"time"

	"github.com/mohammed-r9/taxi-api/nats"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/rs/zerolog"
)

// ensures the ride stream and starts its consumers.
// Consumers are stopped when the nats client is closed
func RegisterEvents(ctx context.Context, client *nats.Client, logger *zerolog.Logger) error {
	err := client.EnsureStream(ctx, jetstream.StreamConfig{
		Name:        natsRideStream,
		Description: "ride dispatch events",
		Subjects:    []string{natsRideDispatch},
		MaxAge:      24 * time.Hour,
	})
	if err != nil {
		return err
	}

	return client.Consume(ctx, natsRideStream, jetstream.ConsumerConfig{
		Durable:       natsRideConsumer,
		AckPolicy:     jetstream.AckExplicitPolicy,
		FilterSubject: natsRideDispatch,
		AckWait:       30 * time.Second,
		MaxDeliver:    5,
		MaxAckPending: 64,
		BackOff:       []time.Duration{time.Second, 5 * time.Second, 30 * time.Second},
	}, func(msg jetstream.Msg) {
		handleRideDispatch(logger, msg)
	})
}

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
