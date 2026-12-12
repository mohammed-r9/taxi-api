package auth

import (
	"errors"
	"fmt"
	"time"
)

const defaultAccessTokenTTL = 15 * time.Minute

type Config struct {
	JWTSecret      string
	AccessTokenTTL time.Duration // defaults to 15 minutes when zero
	// EncryptionKeys maps a TOTP key version to its base64-encoded 32-byte key.
	EncryptionKeys map[int]string
}

// Manager issues and validates tokens and encrypts TOTP secrets using the
// secrets it was configured with.
type Manager struct {
	jwtSecret      []byte
	accessTokenTTL time.Duration
	encryptionKeys map[int][]byte
}

func NewManager(cfg Config) (*Manager, error) {
	if cfg.JWTSecret == "" {
		return nil, errors.New("auth: jwt secret is required")
	}

	ttl := cfg.AccessTokenTTL
	if ttl <= 0 {
		ttl = defaultAccessTokenTTL
	}

	keys := make(map[int][]byte, len(cfg.EncryptionKeys))
	for version, encoded := range cfg.EncryptionKeys {
		key, err := decodeEncryptionKey(encoded)
		if err != nil {
			return nil, fmt.Errorf("auth: encryption key v%d: %w", version, err)
		}
		keys[version] = key
	}
	if _, ok := keys[CurrentTOTPKeyVersion]; !ok {
		return nil, fmt.Errorf("auth: missing encryption key for current version %d", CurrentTOTPKeyVersion)
	}

	return &Manager{
		jwtSecret:      []byte(cfg.JWTSecret),
		accessTokenTTL: ttl,
		encryptionKeys: keys,
	}, nil
}
