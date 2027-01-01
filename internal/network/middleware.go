package network

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/mohammed-r9/taxi-api/db"
	"github.com/mohammed-r9/taxi-api/internal/apperrors"
	"github.com/mohammed-r9/taxi-api/internal/auth"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"
)

type Policy struct {
	Attempts int64
	Window   time.Duration
}

type Middleware struct {
	store db.Querier
	rdb   *redis.Client
	auth  *auth.Manager
	dev   bool // include error details in responses
}

func NewMiddleware(store db.Querier, rdb *redis.Client, authManager *auth.Manager, dev bool) *Middleware {
	return &Middleware{store: store, rdb: rdb, auth: authManager, dev: dev}
}

func (m *Middleware) Auth(requireEmailVerified bool, permissions ...string) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			header := c.Request().Header.Get("Authorization")
			if header == "" {
				return apperrors.Here(apperrors.MissingAuthorizationHeader)
			}

			token := strings.TrimPrefix(header, "Bearer ")
			if token == "" {
				return apperrors.Here(apperrors.InvalidToken)
			}

			user, err := m.auth.ValidateAccessToken(token, requireEmailVerified)
			if err != nil {
				return apperrors.Here(err)
			}

			ctx := WithUserAccess(c.Request().Context(), user)
			c.SetRequest(c.Request().WithContext(ctx))
			SetUserID(c, strconv.FormatInt(user.UserID, 10))

			if len(permissions) > 0 {
				granted, err := m.rolePermissions(c.Request().Context(), user.RoleID)
				if err != nil {
					return apperrors.Here(err)
				}
				if !hasPermission(granted, permissions) {
					return apperrors.Here(apperrors.MissingRequiredPermissions)
				}
			}

			return next(c)
		}
	}
}

// rejects requests larger than maxBytes and caps the body reader
func BodyLimit(maxBytes int64) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			req := c.Request()
			if req.ContentLength > maxBytes {
				return apperrors.Here(apperrors.FileTooLarge)
			}
			req.Body = http.MaxBytesReader(c.Response(), req.Body, maxBytes)
			return next(c)
		}
	}
}

// RateLimit limits requests using the policy and key returned by keyFunc.
func (m *Middleware) RateLimit(policy Policy, keyFunc RateLimitKeyFunc) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			ctx := c.Request().Context()

			key, err := keyFunc(c)
			if err != nil {
				zerolog.Ctx(ctx).Error().
					Err(err).
					Str("key", key).
					Msg("failed to build rate-limit key")

				return WriteError(
					c,
					m.dev,
					http.StatusInternalServerError,
					"RATE_LIMIT_ERROR",
					"failed to check rate limit",
					err,
				)
			}

			storedCount, err := m.rdb.Incr(ctx, key).Result()
			if err != nil {
				zerolog.Ctx(ctx).Error().
					Err(err).
					Str("key", key).
					Msg("failed to increment rate-limit counter")

				return WriteError(
					c,
					m.dev,
					http.StatusInternalServerError,
					"RATE_LIMIT_ERROR",
					"failed to check rate limit",
					err,
				)
			}

			if storedCount == 1 {
				if err := m.rdb.Expire(ctx, key, policy.Window).Err(); err != nil {
					zerolog.Ctx(ctx).Error().
						Err(err).
						Str("key", key).
						Msg("failed to set rate-limit expiration")

					return WriteError(
						c,
						m.dev,
						http.StatusInternalServerError,
						"RATE_LIMIT_ERROR",
						"failed to check rate limit",
						err,
					)
				}
			}

			if storedCount > policy.Attempts {
				return WriteError(
					c,
					m.dev,
					http.StatusTooManyRequests,
					"RATE_LIMIT_EXCEEDED",
					"too many requests",
				)
			}

			return next(c)
		}
	}
}

func (m *Middleware) rolePermissions(ctx context.Context, roleID int64) ([]string, error) {
	if m.store == nil {
		return nil, errors.New("rbac: permission store is not configured")
	}

	permissions, err := m.store.GetRolePermissions(ctx, roleID)
	if err != nil {
		return nil, fmt.Errorf("get role permissions: %w", err)
	}

	return permissions, nil
}
