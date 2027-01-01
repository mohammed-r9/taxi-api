package users

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mohammed-r9/taxi-api/db"
	"github.com/mohammed-r9/taxi-api/internal/apperrors"
	"github.com/mohammed-r9/taxi-api/internal/auth"
	"github.com/mohammed-r9/taxi-api/internal/network"
)

func (h *Handler) SetupMFA(ctx context.Context, _ *struct{}, in *auth.UserAccessData) (*network.BaseResponse[MFASetupResponse], error) {
	user, err := h.Store.GetUserByID(ctx, in.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.Here(apperrors.InvalidUserID)
	}
	if err != nil {
		return nil, apperrors.Here(err)
	}
	if user.TwoFaEnabled {
		return nil, apperrors.Here(apperrors.MFAAlreadyEnabled)
	}

	key, err := auth.GenerateTOTPSecret(user.Email)
	if err != nil {
		return nil, apperrors.Here(err)
	}

	encryptedSecret, err := h.Auth.EncryptOTPSecret(key.Secret(), auth.CurrentTOTPKeyVersion)
	if err != nil {
		return nil, apperrors.Here(err)
	}

	version := auth.CurrentTOTPKeyVersion
	if err := h.Store.SetUserTOTPSecret(ctx, db.SetUserTOTPSecretParams{
		ID:                     user.ID,
		TwoFaSecret:            &encryptedSecret,
		TwoFaEncryptionVersion: &version,
	}); err != nil {
		return nil, apperrors.Here(err)
	}

	return network.NewSuccessResponse(http.StatusOK, MFASetupResponse{
		Secret:     key.Secret(),
		OTPAuthURL: key.URL(),
	}, "mfa setup initialized"), nil
}

func (h *Handler) EnableMFA(ctx context.Context, in *MFAEnableInput, current *auth.UserAccessData) (*network.BaseResponse[MFAEnableResponse], error) {
	user, err := h.Store.GetUserByID(ctx, current.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.Here(apperrors.InvalidUserID)
	}
	if err != nil {
		return nil, apperrors.Here(err)
	}
	if user.TwoFaEnabled {
		return nil, apperrors.Here(apperrors.MFAAlreadyEnabled)
	}

	secret, err := h.decryptUserSecret(user)
	if err != nil {
		return nil, apperrors.Here(err)
	}
	if !auth.ValidateTOTP(secret, in.Code) {
		return nil, apperrors.Here(apperrors.InvalidMFACode)
	}

	if err := h.Store.EnableUserTOTP(ctx, user.ID); err != nil {
		return nil, apperrors.Here(err)
	}

	return network.NewSuccessResponse(http.StatusOK, MFAEnableResponse{Enabled: true}, "mfa enabled"), nil
}

func (h *Handler) VerifyMFA(ctx context.Context, in *MFAVerifyInput) (*network.BaseResponse[AuthResponse], error) {
	challenge, err := h.Auth.ValidateMFAChallengeToken(in.ChallengeToken)
	if err != nil {
		return nil, apperrors.Here(apperrors.InvalidChallengeToken)
	}

	key := usedMFAChallengeKey(challenge.TokenID)
	if exists, err := h.Redis.Exists(ctx, key).Result(); err != nil {
		return nil, apperrors.Here(err)
	} else if exists != 0 {
		return nil, apperrors.Here(apperrors.InvalidChallengeToken)
	}

	user, err := h.Store.GetUserByID(ctx, challenge.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.Here(apperrors.InvalidChallengeToken)
	}
	if err != nil {
		return nil, apperrors.Here(err)
	}
	if !user.TwoFaEnabled {
		return nil, apperrors.Here(apperrors.MFANotConfigured)
	}

	secret, err := h.decryptUserSecret(user)
	if err != nil {
		return nil, apperrors.Here(err)
	}
	if !auth.ValidateTOTP(secret, in.Code) {
		return nil, apperrors.Here(apperrors.InvalidMFACode)
	}

	used, err := h.Redis.SetNX(ctx, key, "1", auth.MFAChallengeTTL).Result()
	if err != nil {
		return nil, apperrors.Here(err)
	}
	if !used {
		return nil, apperrors.Here(apperrors.InvalidChallengeToken)
	}

	accessToken, err := h.Auth.GenerateAccessToken(auth.UserAccessData{
		UserID:        user.ID,
		RoleID:        user.RoleID,
		EmailVerified: user.VerifiedAt != nil,
	})
	if err != nil {
		return nil, apperrors.Here(err)
	}
	refreshToken, err := h.createRefreshToken(ctx, user.ID)
	if err != nil {
		return nil, apperrors.Here(err)
	}

	return network.NewSuccessResponse(http.StatusOK, AuthResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		TokenType:    "Bearer",
		User:         userFromIDRow(user),
	}, "mfa verified"), nil
}

func (h *Handler) createRefreshToken(ctx context.Context, userID int64) (string, error) {
	token := auth.NewOpaqueToken()
	hash := token.Hash()
	if err := h.Store.CreateSession(ctx, db.CreateSessionParams{
		UserID:       userID,
		RefreshToken: hash[:],
		DeviceName:   "temp device name",
		ExpiresAt:    time.Now().Add(auth.RefreshTokenTTL),
	}); err != nil {
		return "", apperrors.Here(err)
	}
	return token.String(), nil
}

func (h *Handler) createMFAChallenge(userID int64) (string, error) {
	token, _, err := h.Auth.GenerateMFAChallengeToken(userID)
	if err != nil {
		return "", apperrors.Here(err)
	}
	return token, nil
}

func usedMFAChallengeKey(tokenID string) string {
	return "mfa_challenge_used:" + tokenID
}

func (h *Handler) decryptUserSecret(user db.GetUserByIDRow) (string, error) {
	if user.TwoFaSecret == nil || user.TwoFaEncryptionVersion == nil {
		return "", apperrors.Here(apperrors.MFANotConfigured)
	}
	return h.Auth.DecryptOTPSecret(*user.TwoFaSecret, *user.TwoFaEncryptionVersion)
}
