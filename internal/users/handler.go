package users

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mohammed-r9/taxi-api/broker"
	"github.com/mohammed-r9/taxi-api/db"
	"github.com/mohammed-r9/taxi-api/internal/apperrors"
	"github.com/mohammed-r9/taxi-api/internal/auth"
	"github.com/mohammed-r9/taxi-api/internal/network"
	"github.com/mohammed-r9/taxi-api/storage"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"
)

type Deps struct {
	Store           db.Querier
	Redis           *redis.Client
	Broker          *broker.Client
	Storage         storage.Store
	BackendBaseURL  string
	FrontendBaseURL string
	Auth            *auth.Manager
	Validator       *network.RequestValidator
	Middleware      *network.Middleware
	Logger          *zerolog.Logger
}

type Handler struct {
	Deps
}

func New(deps Deps) *Handler {
	if deps.Logger == nil {
		nop := zerolog.Nop()
		deps.Logger = &nop
	}
	return &Handler{Deps: deps}
}

func (h *Handler) Register(ctx context.Context, in *RegisterInput) (*network.BaseResponse[AuthResponse], error) {
	passwordHash, err := auth.HashPassword(in.Password)
	if err != nil {
		return nil, apperrors.Here(err)
	}

	user, err := h.Store.CreateUser(ctx, db.CreateUserParams{
		Email:    strings.ToLower(strings.TrimSpace(in.Email)),
		Name:     strings.TrimSpace(in.Name),
		Username: strings.ToLower(strings.TrimSpace(in.Username)),
		Password: passwordHash,
		RoleName: in.UserType,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.Here(apperrors.InvalidRole)
	}
	if db.IsUniqueViolation(err) {
		return nil, apperrors.Here(apperrors.UniqueViolation)
	}
	if err != nil {
		return nil, apperrors.Here(err)
	}

	if err := h.sendVerificationEmail(ctx, user.ID, user.Email); err != nil {
		h.Logger.Error().
			Err(err).
			Int64("user_id", user.ID).
			Msg("failed to send verification email")
	}

	accessToken, err := h.Auth.GenerateAccessToken(auth.UserAccessData{
		UserID: user.ID,
		RoleID: user.RoleID,
	})
	if err != nil {
		return nil, apperrors.Here(err)
	}
	refreshToken, err := h.createRefreshToken(ctx, user.ID)
	if err != nil {
		return nil, apperrors.Here(err)
	}

	return network.NewSuccessResponse(http.StatusCreated, AuthResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		TokenType:    "Bearer",
		User:         userFromCreateRow(user),
	}, "user registered"), nil
}

func (h *Handler) Login(ctx context.Context, in *LoginInput) (*network.BaseResponse[AuthResponse], error) {
	user, err := h.Store.GetUserByEmail(ctx, strings.ToLower(strings.TrimSpace(in.Email)))
	if errors.Is(err, pgx.ErrNoRows) {
		auth.CompareDummyPassword(in.Password)
		return nil, apperrors.Here(apperrors.InvalidCredentials)
	}
	if err != nil {
		return nil, apperrors.Here(err)
	}

	matches, err := auth.ComparePassword(auth.ComparePasswordParams{
		Password:   in.Password,
		StoredHash: user.Password,
	})
	if err != nil {
		return nil, apperrors.Here(err)
	}
	if !matches {
		return nil, apperrors.Here(apperrors.InvalidCredentials)
	}

	response := AuthResponse{
		TokenType: "Bearer",
		User:      userFromEmailRow(user),
	}

	if user.TwoFaEnabled {
		challenge, err := h.createMFAChallenge(user.ID)
		if err != nil {
			return nil, apperrors.Here(err)
		}
		response.MFARequired = true
		response.ChallengeToken = challenge
	} else {
		accessToken, err := h.Auth.GenerateAccessToken(auth.UserAccessData{
			UserID:        user.ID,
			RoleID:        user.RoleID,
			EmailVerified: user.VerifiedAt != nil,
		})
		if err != nil {
			return nil, apperrors.Here(err)
		}
		response.AccessToken = accessToken
		refreshToken, err := h.createRefreshToken(ctx, user.ID)
		if err != nil {
			return nil, apperrors.Here(err)
		}
		response.RefreshToken = refreshToken
	}

	return network.NewSuccessResponse(http.StatusOK, response, "login successful"), nil
}

func (h *Handler) Me(ctx context.Context, _ *struct{}, in *auth.UserAccessData) (*network.BaseResponse[UserResponse], error) {
	if in.UserID == 0 {
		return nil, apperrors.Here(apperrors.InvalidToken)
	}

	user, err := h.Store.GetUserProfile(ctx, in.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.Here(apperrors.InvalidUserID)
	}
	if err != nil {
		return nil, apperrors.Here(err)
	}

	response := userFromProfileRow(user)
	if user.AvatarKey != nil && *user.AvatarKey != "" && h.Storage != nil {
		url, err := h.Storage.PresignedURL(ctx, *user.AvatarKey, avatarURLTTL)
		if err != nil {
			return nil, apperrors.Here(err)
		}
		response.AvatarURL = url
	}

	return network.NewSuccessResponse(http.StatusOK, response, "user retrieved"), nil
}

func (h *Handler) RefreshToken(ctx context.Context, i *RefreshInput) (*network.BaseResponse[RefreshResponse], error) {
	token, err := auth.ParseOpaqueToken(i.Token)
	if err != nil {
		return nil, apperrors.Here(err)
	}
	hash := token.Hash()
	session, err := h.Store.GetUserSession(ctx, hash[:])
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperrors.Here(apperrors.InvalidToken)
		}
		return nil, apperrors.Here(err)
	}

	if time.Now().After(session.ExpiresAt) {
		return nil, apperrors.Here(apperrors.ExpiredToken)
	}

	account, err := h.Store.GetUserByID(ctx, session.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.Here(apperrors.InvalidToken)
	}
	if err != nil {
		return nil, apperrors.Here(err)
	}

	accessToken, err := h.Auth.GenerateAccessToken(auth.UserAccessData{
		UserID:        session.UserID,
		RoleID:        session.RoleID,
		EmailVerified: account.VerifiedAt != nil,
	})
	if err != nil {
		return nil, apperrors.Here(err)
	}

	return network.NewSuccessResponse(http.StatusOK, RefreshResponse{Token: accessToken}, "token refreshed successfully"), nil
}

func (h *Handler) VerifyUserEmail(ctx context.Context, i *VerifyEmailInput) (*network.BaseResponse[struct{}], error) {
	token, err := auth.ParseOpaqueToken(i.Token)
	if err != nil {
		return nil, apperrors.Here(err)
	}

	hash := token.Hash()
	tokenHash := string(hash[:])
	key := verificationTokenKey(tokenHash)
	userIDStr, err := h.Redis.GetDel(ctx, key).Result()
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

	updated, err := h.Store.VerifyUserEmail(ctx, userID)
	if err != nil {
		return nil, apperrors.Here(err)
	}
	if updated == 0 {
		return nil, apperrors.Here(apperrors.InvalidUserID)
	}

	if err := h.Redis.Del(ctx, verificationUserTokenKey(userID)).Err(); err != nil {
		h.Logger.Warn().
			Err(err).
			Int64("user_id", userID).
			Msg("failed to clear current verification token")
	}

	// maybe redirect the user to a frontend route??

	return network.NewSuccessResponse(http.StatusOK, struct{}{}, "email verified"), nil
}

func (h *Handler) ResendVerificationEmail(
	ctx context.Context,
	_ *struct{},
	user *auth.UserAccessData,
) (*network.BaseResponse[struct{}], error) {
	if user.UserID == 0 {
		return nil, apperrors.Here(apperrors.InvalidToken)
	}
	if user.EmailVerified {
		return nil, apperrors.Here(apperrors.EmailAlreadyVerified)
	}

	account, err := h.Store.GetUserByID(ctx, user.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.Here(apperrors.InvalidUserID)
	}
	if err != nil {
		return nil, apperrors.Here(err)
	}
	if account.VerifiedAt != nil {
		return nil, apperrors.Here(apperrors.EmailAlreadyVerified)
	}

	if err := h.sendVerificationEmail(ctx, account.ID, account.Email); err != nil {
		return nil, apperrors.Here(err)
	}

	return network.NewSuccessResponse(http.StatusOK, struct{}{}, "verification email sent"), nil
}

func userFromCreateRow(row db.CreateUserRow) UserResponse {
	return UserResponse{
		ID:           row.ID,
		Email:        row.Email,
		Name:         row.Name,
		Username:     row.Username,
		RoleID:       row.RoleID,
		TwoFAEnabled: row.TwoFaEnabled,
		VerifiedAt:   row.VerifiedAt,
		CreatedAt:    row.CreatedAt,
	}
}

func userFromEmailRow(row db.GetUserByEmailRow) UserResponse {
	return UserResponse{
		ID:           row.ID,
		Email:        row.Email,
		Name:         row.Name,
		Username:     row.Username,
		RoleID:       row.RoleID,
		TwoFAEnabled: row.TwoFaEnabled,
		VerifiedAt:   row.VerifiedAt,
		CreatedAt:    row.CreatedAt,
	}
}

func userFromIDRow(row db.GetUserByIDRow) UserResponse {
	return UserResponse{
		ID:           row.ID,
		Email:        row.Email,
		Name:         row.Name,
		Username:     row.Username,
		RoleID:       row.RoleID,
		TwoFAEnabled: row.TwoFaEnabled,
		VerifiedAt:   row.VerifiedAt,
		CreatedAt:    row.CreatedAt,
	}
}

func userFromProfileRow(row db.GetUserProfileRow) UserResponse {
	return UserResponse{
		ID:           row.ID,
		Email:        row.Email,
		Name:         row.Name,
		Username:     row.Username,
		RoleID:       row.RoleID,
		TwoFAEnabled: row.TwoFaEnabled,
		VerifiedAt:   row.VerifiedAt,
		CreatedAt:    row.CreatedAt,
	}
}
