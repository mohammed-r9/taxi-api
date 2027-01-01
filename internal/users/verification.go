package users

import (
	"context"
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

	VerificationMsgSubject   = "users.email_verification"
	natsVerificationConsumer = "user-verification"
)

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

func publishVerificationEmail(
	ctx context.Context,
	logger *zerolog.Logger,
	client *broker.Client,
	baseURL string,
	event EmailVerificationMsg,
) error {
	if os.Getenv("LOCAL") == "true" && os.Getenv("IS_DEV") == "true" {
		verifyURL := strings.TrimRight(baseURL, "/") + "/users/verify?t=" + url.QueryEscape(event.Token)
		logger.Info().Str("url", verifyURL).Msg("verification email link")
	}

	return publishEmailEvent(
		ctx,
		logger,
		client,
		VerificationMsgSubject,
		"user-verification-"+event.Token,
		event,
	)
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

	return publishVerificationEmail(ctx, h.Logger, h.Broker, h.BackendBaseURL, EmailVerificationMsg{
		UserID: userID,
		Email:  email,
		Token:  token.String(),
	})
}

func RegisterEvents(
	ctx context.Context,
	client *broker.Client,
	m mailer.Mailer,
	backendBaseURL string,
	frontendBaseURL string,
	logger *zerolog.Logger,
) error {
	if err := client.EnsureStream(ctx, jetstream.StreamConfig{
		Name:        natsUserStream,
		Description: "user account events",
		Subjects:    []string{VerificationMsgSubject, PasswordResetMsgSubject},
		MaxAge:      verificationTokenTTL,
	}); err != nil {
		return err
	}

	if err := registerEmailConsumer(
		ctx,
		client,
		natsVerificationConsumer,
		VerificationMsgSubject,
		logger,
		func(ctx context.Context, event EmailVerificationMsg) error {
			if event.Email == "" || event.Token == "" {
				return fmt.Errorf("%w: incomplete verification payload", errInvalidEmailEvent)
			}
			return mailer.SendVerification(ctx, m, backendBaseURL, event.Email, "", event.Token)
		},
	); err != nil {
		return err
	}

	return registerEmailConsumer(
		ctx,
		client,
		natsPasswordResetConsumer,
		PasswordResetMsgSubject,
		logger,
		func(ctx context.Context, event PasswordResetMsg) error {
			if event.Email == "" || event.Token == "" {
				return fmt.Errorf("%w: incomplete password reset payload", errInvalidEmailEvent)
			}
			return mailer.SendPasswordReset(ctx, m, frontendBaseURL, event.Email, "", event.Token)
		},
	)
}
