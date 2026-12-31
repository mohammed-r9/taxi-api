package repository

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/mohammed-r9/taxi-api/db"
	"github.com/rs/zerolog"
)

const (
	rolePermissionsPrefix = "rbac:v1:role:permissions:"
	rolePermissionsTTL    = 5 * time.Minute

	userProfilePrefix = "users:v1:profile:"
	userProfileTTL    = 5 * time.Minute
)

type CachedQuerier struct {
	db.Querier
	cache *RedisCache
}

var _ db.Querier = (*CachedQuerier)(nil)

func NewCachedQuerier(next db.Querier, cache *RedisCache) *CachedQuerier {
	return &CachedQuerier{Querier: next, cache: cache}
}

func (q *CachedQuerier) GetRolePermissions(ctx context.Context, roleID int64) ([]string, error) {
	return q.readThrough(ctx, rolePermissionsKey(roleID), rolePermissionsTTL, func() ([]string, error) {
		return q.Querier.GetRolePermissions(ctx, roleID)
	})
}

func (q *CachedQuerier) GetUserProfile(ctx context.Context, id int64) (db.GetUserProfileRow, error) {
	return q.readThrough(ctx, userProfileKey(id), userProfileTTL, func() (db.GetUserProfileRow, error) {
		return q.Querier.GetUserProfile(ctx, id)
	})
}

func (q *CachedQuerier) UpdateUserAvatar(ctx context.Context, arg db.UpdateUserAvatarParams) (*string, error) {
	previous, err := q.Querier.UpdateUserAvatar(ctx, arg)
	if err != nil {
		return nil, err
	}
	q.invalidate(ctx, userProfileKey(arg.ID))
	return previous, nil
}

func (q *CachedQuerier) SetUserTOTPSecret(ctx context.Context, arg db.SetUserTOTPSecretParams) error {
	if err := q.Querier.SetUserTOTPSecret(ctx, arg); err != nil {
		return err
	}
	q.invalidate(ctx, userProfileKey(arg.ID))
	return nil
}

func (q *CachedQuerier) EnableUserTOTP(ctx context.Context, id int64) error {
	if err := q.Querier.EnableUserTOTP(ctx, id); err != nil {
		return err
	}
	q.invalidate(ctx, userProfileKey(id))
	return nil
}

// returns a cached value or loads and caches it
func (q *CachedQuerier) readThrough[T any](ctx context.Context, key string, ttl time.Duration, load func() (T, error)) (T, error) {
	cached, err := q.cache.Get[T](ctx, key)
	if err == nil {
		return cached, nil
	}
	if !errors.Is(err, ErrCacheMiss) {
		zerolog.Ctx(ctx).Warn().Err(err).
			Str("key", key).
			Msg("failed to read from cache")
	}

	value, err := load()
	if err != nil {
		return value, err
	}

	if err := q.cache.Set(ctx, key, value, ttl); err != nil {
		zerolog.Ctx(ctx).Warn().Err(err).
			Str("key", key).
			Msg("failed to write to cache")
	}
	return value, nil
}

func (q *CachedQuerier) invalidate(ctx context.Context, key string) {
	if err := q.cache.Invalidate(context.WithoutCancel(ctx), key); err != nil {
		zerolog.Ctx(ctx).Warn().Err(err).Str("key", key).Msg("failed to invalidate cache")
	}
}

func rolePermissionsKey(roleID int64) string {
	return rolePermissionsPrefix + strconv.FormatInt(roleID, 10)
}

func userProfileKey(id int64) string {
	return userProfilePrefix + strconv.FormatInt(id, 10)
}
