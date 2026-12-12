package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/joho/godotenv"
	"github.com/mohammed-r9/taxi-api/db"
	"github.com/mohammed-r9/taxi-api/internal/apperrors"
)

type env struct {
	Local bool
	IsDev bool
	Port  string

	Postgres db.PostgresConfig
	Redis    db.RedisConfig
	NatsURL  string

	JWTSecret             string
	MasterEncryptionKeyV1 string // base64 32-byte key

	OSRMBaseURL string
}

func loadEnv() (env, error) {
	if err := godotenv.Load(".env"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return env{}, fmt.Errorf("load .env: %w", err)
	}

	r := envReader{}
	e := env{
		Local: r.optional("LOCAL", "") == "true",
		IsDev: r.optional("IS_DEV", "") == "true",
		Port:  r.optional("PORT", "8080"),

		Postgres: db.PostgresConfig{
			User:     r.required("DB_USER"),
			Password: r.required("DB_PASSWORD"),
			Name:     r.required("DB_NAME"),
			Host:     r.required("DB_HOST"),
			Port:     r.required("DB_PORT"),
		},
		Redis: db.RedisConfig{
			Addr:     r.required("REDIS_ADDR"),
			Password: r.optional("REDIS_PASSWORD", ""),
		},
		NatsURL: r.optional("NATS_URL", ""), // empty falls back to nats.DefaultURL

		JWTSecret:             r.required("JWT_SECRET"),
		MasterEncryptionKeyV1: r.required("MASTER_ENCRYPTION_KEY_V1"),

		OSRMBaseURL: r.required("BASE_OSRM_URL"),
	}

	if len(r.missing) > 0 {
		return env{}, fmt.Errorf("%w: %s", apperrors.MissingEnvVar, strings.Join(r.missing, ", "))
	}
	return e, nil
}

// collects every missing required variable so they can all be
// reported at once instead of failing on the first one
type envReader struct {
	missing []string
}

func (r *envReader) required(key string) string {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		r.missing = append(r.missing, key)
	}
	return v
}

func (r *envReader) optional(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
