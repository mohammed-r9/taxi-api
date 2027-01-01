package auth

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/mohammed-r9/taxi-api/internal/apperrors"
	"github.com/stretchr/testify/require"
)

func TestValidateAccessTokenMapsExpiredToken(t *testing.T) {
	m := newTestManager(t)
	claims := userAccessClaims{
		RoleID: 1, Scope: ScopeAccess,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "1",
			Audience:  jwt.ClaimStrings{tokenAudience},
			Issuer:    tokenIssuer,
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Minute)),
		},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("test-secret"))
	require.NoError(t, err)

	_, err = m.ValidateAccessToken(token, false)
	require.ErrorIs(t, err, apperrors.ExpiredToken)
}

func TestValidateAccessTokenMapsMalformedToken(t *testing.T) {
	m := newTestManager(t)
	_, err := m.ValidateAccessToken("not-a-jwt", false)
	require.ErrorIs(t, err, apperrors.InvalidToken)
}

func TestAccessTokenRoundTrip(t *testing.T) {
	m := newTestManager(t)
	token, err := m.GenerateAccessToken(UserAccessData{UserID: 7, RoleID: 2})
	require.NoError(t, err)

	data, err := m.ValidateAccessToken(token, false)
	require.NoError(t, err)
	require.Equal(t, int64(7), data.UserID)
	require.Equal(t, int64(2), data.RoleID)
}

func newTestManager(t *testing.T) *Manager {
	t.Helper()
	m, err := NewManager(Config{
		JWTSecret:      "test-secret",
		EncryptionKeys: map[int]string{CurrentTOTPKeyVersion: base64.StdEncoding.EncodeToString(make([]byte, 32))},
	})
	require.NoError(t, err)
	return m
}

func TestAccessTokenPayloadClaims(t *testing.T) {
	m := newTestManager(t)
	token, err := m.GenerateAccessToken(UserAccessData{UserID: 7, RoleID: 2})
	require.NoError(t, err)

	parsed, _, err := jwt.NewParser().ParseUnverified(token, jwt.MapClaims{})
	require.NoError(t, err)

	claims := parsed.Claims.(jwt.MapClaims)
	require.Equal(t, "7", claims["sub"])
	require.NotContains(t, claims, "user_id")
	require.Equal(t, float64(2), claims["role_id"])
}

func TestMFAChallengeTokenPayloadClaims(t *testing.T) {
	m := newTestManager(t)
	token, tokenID, err := m.GenerateMFAChallengeToken(9)
	require.NoError(t, err)

	parsed, _, err := jwt.NewParser().ParseUnverified(token, jwt.MapClaims{})
	require.NoError(t, err)

	claims := parsed.Claims.(jwt.MapClaims)
	require.Equal(t, "9", claims["sub"])
	require.Equal(t, tokenID, claims["jti"])
	require.NotContains(t, claims, "user_id")
	require.NotContains(t, claims, "token_id")
}
