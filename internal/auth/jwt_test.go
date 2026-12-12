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
		UserID: 1, Scope: ScopeAccess,
		Audience:  jwt.ClaimStrings{tokenAudience},
		Issuer:    tokenIssuer,
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Minute)),
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("test-secret"))
	require.NoError(t, err)

	_, err = m.ValidateAccessToken(token)
	require.ErrorIs(t, err, apperrors.ExpiredToken)
}

func TestValidateAccessTokenMapsMalformedToken(t *testing.T) {
	m := newTestManager(t)
	_, err := m.ValidateAccessToken("not-a-jwt")
	require.ErrorIs(t, err, apperrors.InvalidToken)
}

func TestAccessTokenRoundTrip(t *testing.T) {
	m := newTestManager(t)
	token, err := m.GenerateAccessToken(UserAccessData{UserID: 7, RoleID: 2})
	require.NoError(t, err)

	data, err := m.ValidateAccessToken(token)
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
