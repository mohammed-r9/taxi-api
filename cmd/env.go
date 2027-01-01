package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/joho/godotenv"
	"github.com/mohammed-r9/taxi-api/db"
	"github.com/mohammed-r9/taxi-api/internal/apperrors"
	"github.com/mohammed-r9/taxi-api/storage"
)

type env struct {
	Local bool
	IsDev bool
	Port  string

	Postgres db.PostgresConfig
	Redis    db.RedisConfig
	S3       storage.Config
	NatsURL  string

	JWTSecret             string
	MasterEncryptionKeyV1 string // base64 32-byte key

	OSRMBaseURL     string
	BackendBaseURL  string
	FrontendBaseURL string

	ResendAPIKey string
	MailFrom     string
	MailFromName string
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
		S3: storage.Config{
			Endpoint:       r.optional("S3_ENDPOINT", ""),
			PublicEndpoint: r.optional("S3_PUBLIC_ENDPOINT", ""),
			Region:         r.optional("S3_REGION", "us-east-1"),
			AccessKey:      r.required("S3_ACCESS_KEY"),
			SecretKey:      r.required("S3_SECRET_KEY"),
			Bucket:         r.required("S3_BUCKET"),
			UsePathStyle:   r.optional("S3_USE_PATH_STYLE", "true") == "true",
		},
		NatsURL: r.optional("NATS_URL", ""), // empty falls back to the NATS default URL

		JWTSecret:             r.required("JWT_SECRET"),
		MasterEncryptionKeyV1: r.required("MASTER_ENCRYPTION_KEY_V1"),

		OSRMBaseURL:     r.required("BASE_OSRM_URL"),
		BackendBaseURL:  r.required("BASE_BACKEND_URL"),
		FrontendBaseURL: r.required("BASE_FRONTEND_URL"),

		ResendAPIKey: r.required("RESEND_API_KEY"),
		MailFrom:     r.required("MAIL_FROM"),
		MailFromName: r.optional("MAIL_FROM_NAME", ""),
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
