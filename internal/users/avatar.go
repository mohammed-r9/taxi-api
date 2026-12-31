package users

import (
	"context"
	"errors"
	"net/http"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/mohammed-r9/taxi-api/db"
	"github.com/mohammed-r9/taxi-api/internal/apperrors"
	"github.com/mohammed-r9/taxi-api/internal/auth"
	"github.com/mohammed-r9/taxi-api/internal/network"
	"github.com/rs/zerolog"
)

const (
	avatarKeyPrefix = "avatars/"
	avatarMaxBytes  = 5 << 20
	avatarURLTTL    = 15 * time.Minute
)

var avatarMIMETypes = []string{"image/jpeg", "image/png", "image/webp"}

func (h *Handler) UpdateAvatar(
	ctx context.Context,
	in *UpdateAvatarInput,
	user *auth.UserAccessData,
) (*network.BaseResponse[AvatarResponse], error) {
	if in.File == nil {
		return nil, apperrors.Here(apperrors.MissingFile)
	}

	file, err := in.File.Open()
	if err != nil {
		return nil, apperrors.Here(err)
	}
	defer file.Close()

	key := avatarKeyPrefix + uuid.NewV4().String()
	if _, err := h.Storage.PutObject(ctx, key, file, avatarMIMETypes...); err != nil {
		return nil, apperrors.Here(err)
	}

	previousKey, err := h.Store.UpdateUserAvatar(ctx, db.UpdateUserAvatarParams{
		ID:        user.UserID,
		AvatarKey: &key,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		_ = h.Storage.DeleteObject(ctx, key)
		return nil, apperrors.Here(apperrors.InvalidUserID)
	}
	if err != nil {
		_ = h.Storage.DeleteObject(ctx, key)
		return nil, apperrors.Here(err)
	}

	if previousKey != nil && *previousKey != "" && *previousKey != key {
		if err := h.Storage.DeleteObject(ctx, *previousKey); err != nil {
			zerolog.Ctx(ctx).Warn().
				Err(err).
				Str("key", *previousKey).
				Msg("failed to delete previous avatar")
		}
	}

	signedURL, err := h.Storage.PresignedURL(ctx, key, avatarURLTTL)
	if err != nil {
		return nil, apperrors.Here(err)
	}

	return network.NewSuccessResponse(http.StatusOK, AvatarResponse{
		AvatarURL: signedURL,
	}, "avatar updated"), nil
}

func (h *Handler) RemoveAvatar(
	ctx context.Context,
	_ *struct{},
	user *auth.UserAccessData,
) (*network.BaseResponse[struct{}], error) {
	previousKey, err := h.Store.UpdateUserAvatar(ctx, db.UpdateUserAvatarParams{
		ID:        user.UserID,
		AvatarKey: nil,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.Here(apperrors.InvalidUserID)
	}
	if err != nil {
		return nil, apperrors.Here(err)
	}

	if previousKey != nil && *previousKey != "" {
		if err := h.Storage.DeleteObject(ctx, *previousKey); err != nil {
			zerolog.Ctx(ctx).Warn().
				Err(err).
				Str("key", *previousKey).
				Msg("failed to delete avatar")
		}
	}

	return network.NewSuccessResponse(http.StatusOK, struct{}{}, "avatar removed"), nil
}
