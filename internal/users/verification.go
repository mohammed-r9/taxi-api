package users

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/mohammed-r9/taxi-api/broker"
	"github.com/mohammed-r9/taxi-api/internal/apperrors"
	"github.com/mohammed-r9/taxi-api/internal/auth"
	"github.com/mohammed-r9/taxi-api/mailer"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"
)

const (
	verificationTokenPrefix     = "users:verification:"
	verificationUserTokenPrefix = "users:verification:user:"
	verificationTokenTTL        = 24 * time.Hour

	VerificationMsgSubject = "users.email_verification"

	natsUserStream             = "USERS"
	natsVerificationConsumer   = "user-verification"
	verificationMaxDeliver     = 5
	verificationSendTimeout    = 30 * time.Second
	verificationPublishRetries = 3
)

var verificationRetryBackoff = []time.Duration{
	5 * time.Second,
	15 * time.Second,
	30 * time.Second,
}

func verificationRetryDelay(delivered uint64) time.Duration {
	index := 0
	if delivered > 0 {
		index = min(int(delivered-1), len(verificationRetryBackoff)-1)
	}
	return verificationRetryBackoff[index]
}

type EmailVerificationMsg struct {
	UserID int64  `json:"user_id"`
	Email  string `json:"email"`
	Token  string `json:"token"`
}

func verificationTokenKey(token string) string {
	return verificationTokenPrefix + token
}

func verificationUserTokenKey(userID int64) string {
	return fmt.Sprintf("%s%d", verificationUserTokenPrefix, userID)
}

func publishVerificationEmail(ctx context.Context, logger *zerolog.Logger, client *broker.Client, baseURL string, event EmailVerificationMsg) error {
	payload, err := json.Marshal(event)
	if err != nil {
		return apperrors.Here(err)
	}

	if os.Getenv("LOCAL") == "true" && os.Getenv("IS_DEV") == "true" {
		verifyURL := strings.TrimRight(baseURL, "/") + "/users/verify?t=" + url.QueryEscape(event.Token)
		logger.Info().Str("url", verifyURL).Msg("verification email link")
	}

	_, err = client.PublishJS(ctx, VerificationMsgSubject, payload,
		jetstream.WithExpectStream(natsUserStream),
		jetstream.WithMsgID(fmt.Sprintf("user-verification-%s", event.Token)),
		jetstream.WithRetryAttempts(verificationPublishRetries),
	)
	if err != nil {
		return apperrors.Here(err)
	}

	logger.Info().
		Str("stream", natsUserStream).
		Str("subject", VerificationMsgSubject).
		Msg("message published to jetstream")
	return nil
}

func (h *Handler) sendVerificationEmail(ctx context.Context, userID int64, email string) error {
	token := auth.NewOpaqueToken()
	hash := token.Hash()
	tokenHash := string(hash[:])
	userKey := verificationUserTokenKey(userID)
	previousHash, err := h.Redis.GetDel(ctx, userKey).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return apperrors.Here(err)
	}

	pipe := h.Redis.Pipeline()
	if previousHash != "" {
		pipe.Del(ctx, verificationTokenKey(previousHash))
	}
	pipe.Set(ctx, verificationTokenKey(tokenHash), userID, verificationTokenTTL)
	pipe.Set(ctx, userKey, tokenHash, verificationTokenTTL)
	if _, err := pipe.Exec(ctx); err != nil {
		return apperrors.Here(err)
	}

	return publishVerificationEmail(ctx, h.Logger, h.Broker, h.BaseURL, EmailVerificationMsg{
		UserID: userID,
		Email:  email,
		Token:  token.String(),
	})
}

func RegisterEvents(
	ctx context.Context,
	client *broker.Client,
	m mailer.Mailer,
	baseURL string,
	logger *zerolog.Logger,
) error {
	if err := client.EnsureStream(ctx, jetstream.StreamConfig{
		Name:        natsUserStream,
		Description: "user account events",
		Subjects:    []string{VerificationMsgSubject},
		MaxAge:      verificationTokenTTL,
	}); err != nil {
		return err
	}

	return client.Consume(ctx, natsUserStream, jetstream.ConsumerConfig{
		Durable:       natsVerificationConsumer,
		AckPolicy:     jetstream.AckExplicitPolicy,
		FilterSubject: VerificationMsgSubject,
		AckWait:       30 * time.Second,
		MaxDeliver:    verificationMaxDeliver,
		MaxAckPending: 64,
		BackOff:       verificationRetryBackoff,
	}, func(msg jetstream.Msg) {
		handleVerificationEmail(ctx, m, baseURL, logger, msg)
	})
}

func handleVerificationEmail(
	ctx context.Context,
	m mailer.Mailer,
	baseURL string,
	logger *zerolog.Logger,
	msg jetstream.Msg,
) {
	var event EmailVerificationMsg
	if err := json.Unmarshal(msg.Data(), &event); err != nil {
		logger.Error().
			Err(err).
			Str("subject", msg.Subject()).
			Msg("discarding invalid verification event")
		_ = msg.TermWithReason("invalid payload")
		return
	}
	if event.Email == "" || event.Token == "" {
		logger.Error().
			Int64("user_id", event.UserID).
			Msg("discarding incomplete verification event")
		_ = msg.TermWithReason("incomplete payload")
		return
	}

	sendCtx, cancel := context.WithTimeout(ctx, verificationSendTimeout)
	defer cancel()

	if err := mailer.SendVerification(sendCtx, m, baseURL, event.Email, "", event.Token); err != nil {
		logger.Error().
			Err(err).
			Int64("user_id", event.UserID).
			Str("email", event.Email).
			Msg("failed to send verification email")
		var delivered uint64 = 1
		if meta, err := msg.Metadata(); err == nil {
			delivered = meta.NumDelivered
		}
		_ = msg.NakWithDelay(verificationRetryDelay(delivered))
		return
	}

	_ = msg.Ack()
	logger.Info().
		Str("stream", natsUserStream).
		Str("subject", msg.Subject()).
		Msg("message consumed successfully")
}
