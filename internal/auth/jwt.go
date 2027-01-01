package auth

import (
	"errors"
	"fmt"
	"strconv"
	"time"
	"uuid"

	"github.com/golang-jwt/jwt/v5"
	"github.com/mohammed-r9/taxi-api/internal/apperrors"
)

const (
	tokenIssuer   = "taxi"
	tokenAudience = "taxi"

	ScopeAccess       = "access"
	ScopeMFAChallenge = "mfa_challenge"
)

type UserAccessData struct {
	UserID        int64  `json:"-"`
	RoleID        int64  `json:"role_id"`
	Scope         string `json:"scope"`
	EmailVerified bool   `json:"email_verified"`
}

type userAccessClaims struct {
	UserAccessData
	jwt.RegisteredClaims
}

type MFAChallengeData struct {
	UserID  int64
	TokenID string
}

type mfaChallengeClaims struct {
	Scope string `json:"scope"`
	jwt.RegisteredClaims
}

func (m *Manager) GenerateAccessToken(user UserAccessData) (string, error) {
	now := time.Now()

	claims := userAccessClaims{
		UserAccessData: UserAccessData{
			RoleID:        user.RoleID,
			Scope:         ScopeAccess,
			EmailVerified: user.EmailVerified,
		},
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   strconv.FormatInt(user.UserID, 10),
			Audience:  jwt.ClaimStrings{tokenAudience},
			Issuer:    tokenIssuer,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(m.accessTokenTTL)),
		},
	}

	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(m.jwtSecret)
}

func (m *Manager) ValidateAccessToken(tokenString string, requireVerification bool) (UserAccessData, error) {
	claims := &userAccessClaims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, m.keyFunc, jwt.WithAudience(tokenAudience))
	if err != nil {
		publicErr := error(apperrors.InvalidToken)
		if errors.Is(err, jwt.ErrTokenExpired) {
			publicErr = apperrors.ExpiredToken
		}
		return UserAccessData{}, fmt.Errorf("%w: parse access token: %w", publicErr, err)
	}
	if !token.Valid {
		return UserAccessData{}, apperrors.InvalidToken
	}
	if claims.Scope != ScopeAccess {
		return UserAccessData{}, apperrors.InvalidToken
	}
	userID, err := strconv.ParseInt(claims.Subject, 10, 64)
	if err != nil || userID <= 0 {
		return UserAccessData{}, apperrors.InvalidUserID
	}
	if claims.RoleID == 0 {
		return UserAccessData{}, apperrors.InvalidUserID
	}
	if claims.Issuer != tokenIssuer {
		return UserAccessData{}, apperrors.InvalidToken
	}

	if requireVerification && !claims.EmailVerified {
		return UserAccessData{}, apperrors.UserEmailNotVerified
	}

	return UserAccessData{
		UserID:        userID,
		RoleID:        claims.RoleID,
		Scope:         claims.Scope,
		EmailVerified: claims.EmailVerified,
	}, nil
}

func (m *Manager) GenerateMFAChallengeToken(userID int64) (string, string, error) {
	tokenID := uuid.NewV4().String()
	now := time.Now()
	claims := mfaChallengeClaims{
		Scope: ScopeMFAChallenge,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   strconv.FormatInt(userID, 10),
			ID:        tokenID,
			Audience:  jwt.ClaimStrings{tokenAudience},
			Issuer:    tokenIssuer,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(MFAChallengeTTL)),
		},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(m.jwtSecret)
	return token, tokenID, err
}

func (m *Manager) ValidateMFAChallengeToken(tokenString string) (MFAChallengeData, error) {
	claims := &mfaChallengeClaims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, m.keyFunc, jwt.WithAudience(tokenAudience))
	if err != nil || !token.Valid || claims.Scope != ScopeMFAChallenge || claims.Subject == "" || claims.ID == "" || claims.Issuer != tokenIssuer {
		return MFAChallengeData{}, apperrors.InvalidChallengeToken
	}
	userID, err := strconv.ParseInt(claims.Subject, 10, 64)
	if err != nil || userID <= 0 {
		return MFAChallengeData{}, apperrors.InvalidChallengeToken
	}
	return MFAChallengeData{UserID: userID, TokenID: claims.ID}, nil
}
