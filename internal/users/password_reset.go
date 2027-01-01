package users

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mohammed-r9/taxi-api/broker"
	"github.com/mohammed-r9/taxi-api/db"
	"github.com/mohammed-r9/taxi-api/internal/apperrors"
	"github.com/mohammed-r9/taxi-api/internal/auth"
	"github.com/mohammed-r9/taxi-api/internal/network"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"
)

const (
	passwordResetTokenPrefix     = "users:password_reset:"
	passwordResetUserTokenPrefix = "users:password_reset:user:"
	passwordResetTokenTTL        = time.Hour

	PasswordResetMsgSubject   = "users.password_reset"
	natsPasswordResetConsumer = "user-password-reset"
)

type PasswordResetMsg struct {
	UserID int64  `json:"user_id"`
	Email  string `json:"email"`
	Token  string `json:"token"`
}

func passwordResetTokenKey(token string) string {
	return passwordResetTokenPrefix + token
}

func passwordResetUserTokenKey(userID int64) string {
	return fmt.Sprintf("%s%d", passwordResetUserTokenPrefix, userID)
}

func publishPasswordResetEmail(
	ctx context.Context,
	logger *zerolog.Logger,
	client *broker.Client,
	baseURL string,
	event PasswordResetMsg,
) error {
	if os.Getenv("LOCAL") == "true" && os.Getenv("IS_DEV") == "true" {
		resetURL := strings.TrimRight(baseURL, "/") + "/password-reset?t=" + url.QueryEscape(event.Token)
		logger.Info().Str("url", resetURL).Msg("password reset email link")
	}

	return publishEmailEvent(
		ctx,
		logger,
		client,
		PasswordResetMsgSubject,
		"password-reset-"+event.Token,
		event,
	)
}

func (h *Handler) sendPasswordResetEmail(ctx context.Context, userID int64, email string) error {
	token := auth.NewOpaqueToken()
	hash := token.Hash()
	tokenHash := string(hash[:])
	userKey := passwordResetUserTokenKey(userID)

	previousHash, err := h.Redis.GetDel(ctx, userKey).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return apperrors.Here(err)
	}

	pipe := h.Redis.Pipeline()
	if previousHash != "" {
		pipe.Del(ctx, passwordResetTokenKey(previousHash))
	}
	pipe.Set(ctx, passwordResetTokenKey(tokenHash), userID, passwordResetTokenTTL)
	pipe.Set(ctx, userKey, tokenHash, passwordResetTokenTTL)
	if _, err := pipe.Exec(ctx); err != nil {
		return apperrors.Here(err)
	}

	return publishPasswordResetEmail(ctx, h.Logger, h.Broker, h.FrontendBaseURL, PasswordResetMsg{
		UserID: userID,
		Email:  email,
		Token:  token.String(),
	})
}

func (h *Handler) RequestPasswordReset(
	ctx context.Context,
	in *PasswordResetRequestInput,
) (*network.BaseResponse[struct{}], error) {
	account, err := h.Store.GetUserByEmail(ctx, strings.ToLower(strings.TrimSpace(in.Email)))
	if err == nil {
		if err := h.sendPasswordResetEmail(ctx, account.ID, account.Email); err != nil {
			h.Logger.Error().
				Err(err).
				Int64("user_id", account.ID).
				Msg("failed to send password reset email")
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.Here(err)
	}

	return network.NewSuccessResponse(
		http.StatusOK,
		struct{}{},
		"if the email exists, a password reset email has been sent",
	), nil
}

func (h *Handler) ResetPassword(
	ctx context.Context,
	in *PasswordResetInput,
) (*network.BaseResponse[struct{}], error) {
	token, err := auth.ParseOpaqueToken(in.Token)
	if err != nil {
		return nil, apperrors.Here(err)
	}

	hash := token.Hash()
	tokenHash := string(hash[:])
	userIDStr, err := h.Redis.GetDel(ctx, passwordResetTokenKey(tokenHash)).Result()
	switch {
	case errors.Is(err, redis.Nil):
		return nil, apperrors.Here(apperrors.InvalidToken)
	case err != nil:
		return nil, apperrors.Here(err)
	}

	userID, err := strconv.ParseInt(userIDStr, 10, 64)
	if err != nil {
		return nil, apperrors.Here(apperrors.InvalidToken)
	}

	passwordHash, err := auth.HashPassword(in.Password)
	if err != nil {
		return nil, apperrors.Here(err)
	}

	updated, err := h.Store.UpdateUserPassword(ctx, db.UpdateUserPasswordParams{
		ID:       userID,
		Password: passwordHash,
	})
	if err != nil {
		return nil, apperrors.Here(err)
	}
	if updated == 0 {
		return nil, apperrors.Here(apperrors.InvalidUserID)
	}

	if err := h.Store.RevokeUserSessions(ctx, userID); err != nil {
		h.Logger.Warn().
			Err(err).
			Int64("user_id", userID).
			Msg("failed to revoke user sessions after password reset")
	}
	if err := h.Redis.Del(ctx, passwordResetUserTokenKey(userID)).Err(); err != nil {
		h.Logger.Warn().
			Err(err).
			Int64("user_id", userID).
			Msg("failed to clear current password reset token")
	}

	return network.NewSuccessResponse(http.StatusOK, struct{}{}, "password reset successful"), nil
}
