package auth

import (
	"fmt"

	"github.com/golang-jwt/jwt/v5"
)

func (m *Manager) keyFunc(token *jwt.Token) (any, error) {
	if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
		return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
	}
	return m.jwtSecret, nil
}
