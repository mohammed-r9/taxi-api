package users

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/mohammed-r9/taxi-api/broker"
	"github.com/mohammed-r9/taxi-api/internal/apperrors"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/rs/zerolog"
)

const (
	natsUserStream      = "USERS"
	emailAckWait        = 30 * time.Second
	emailMaxDeliver     = 5
	emailMaxAckPending  = 64
	emailSendTimeout    = 30 * time.Second
	emailPublishRetries = 3
)

var (
	emailRetryBackoff    = []time.Duration{5 * time.Second, 15 * time.Second, 30 * time.Second}
	errInvalidEmailEvent = errors.New("invalid email event")
)

func emailRetryDelay(delivered uint64) time.Duration {
	index := 0
	if delivered > 0 {
		index = min(int(delivered-1), len(emailRetryBackoff)-1)
	}
	return emailRetryBackoff[index]
}

func publishEmailEvent(
	ctx context.Context,
	logger *zerolog.Logger,
	client *broker.Client,
	subject string,
	msgID string,
	event any,
) error {
	payload, err := json.Marshal(event)
	if err != nil {
		return apperrors.Here(err)
	}

	_, err = client.PublishJS(ctx, subject, payload,
		jetstream.WithExpectStream(natsUserStream),
		jetstream.WithMsgID(msgID),
		jetstream.WithRetryAttempts(emailPublishRetries),
	)
	if err != nil {
		return apperrors.Here(err)
	}

	logger.Info().
		Str("stream", natsUserStream).
		Str("subject", subject).
		Msg("message published to jetstream")
	return nil
}

func registerEmailConsumer[T any](
	ctx context.Context,
	client *broker.Client,
	durable string,
	subject string,
	logger *zerolog.Logger,
	handle func(context.Context, T) error,
) error {
	return client.Consume(ctx, natsUserStream, jetstream.ConsumerConfig{
		Durable:       durable,
		AckPolicy:     jetstream.AckExplicitPolicy,
		FilterSubject: subject,
		AckWait:       emailAckWait,
		MaxDeliver:    emailMaxDeliver,
		MaxAckPending: emailMaxAckPending,
		BackOff:       emailRetryBackoff,
	}, func(msg jetstream.Msg) {
		handleEmailMessage(ctx, logger, msg, handle)
	})
}

func handleEmailMessage[T any](
	ctx context.Context,
	logger *zerolog.Logger,
	msg jetstream.Msg,
	handle func(context.Context, T) error,
) {
	var event T
	if err := json.Unmarshal(msg.Data(), &event); err != nil {
		logger.Error().
			Err(err).
			Str("subject", msg.Subject()).
			Msg("discarding invalid email event")
		_ = msg.TermWithReason("invalid payload")
		return
	}

	sendCtx, cancel := context.WithTimeout(ctx, emailSendTimeout)
	defer cancel()

	if err := handle(sendCtx, event); err != nil {
		if errors.Is(err, errInvalidEmailEvent) {
			logger.Error().
				Err(err).
				Str("subject", msg.Subject()).
				Msg("discarding invalid email event")
			_ = msg.TermWithReason(err.Error())
			return
		}

		logger.Error().
			Err(err).
			Str("subject", msg.Subject()).
			Msg("failed to send email")
		var delivered uint64 = 1
		if meta, err := msg.Metadata(); err == nil {
			delivered = meta.NumDelivered
		}
		_ = msg.NakWithDelay(emailRetryDelay(delivered))
		return
	}

	_ = msg.Ack()
	logger.Info().
		Str("stream", natsUserStream).
		Str("subject", msg.Subject()).
		Msg("message consumed successfully")
}
