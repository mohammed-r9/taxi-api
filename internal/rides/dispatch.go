package rides

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/mohammed-r9/taxi-api/broker"
	"github.com/mohammed-r9/taxi-api/internal/apperrors"
	"github.com/mohammed-r9/taxi-api/internal/geo"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/rs/zerolog"
)

type RideDispatchEvent struct {
	RideID      int64        `json:"ride_id"`
	UserID      int64        `json:"user_id"`
	Origin      geo.Location `json:"origin"`
	Destination geo.Location `json:"destination"`
	Fare        float64      `json:"fare"`
	ETA         time.Time    `json:"eta"`
}

func publishRideDispatch(ctx context.Context, logger *zerolog.Logger, client *broker.Client, event RideDispatchEvent) error {
	payload, err := json.Marshal(event)
	if err != nil {
		return apperrors.Here(err)
	}

	_, err = client.PublishJS(ctx, natsRideDispatch, payload,
		// Fail fast if the subject is not bound to the expected stream.
		jetstream.WithExpectStream(natsRideStream),
		// De-duplicate retries for the same ride within the stream's window.
		jetstream.WithMsgID(fmt.Sprintf("ride-dispatch-%d", event.RideID)),
		jetstream.WithRetryAttempts(3),
	)
	if err != nil {
		return apperrors.Here(err)
	}

	logger.Info().
		Str("stream", natsRideStream).
		Str("subject", natsRideDispatch).
		Msg("message published to jetstream")
	return nil
}
