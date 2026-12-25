package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/mohammed-r9/taxi-api/internal/apperrors"
	"github.com/redis/go-redis/v9"
)

var ErrCacheMiss = errors.New("cache miss")

type RedisCache struct {
	client *redis.Client
}

func NewRedisCache(r *redis.Client) *RedisCache {
	return &RedisCache{
		client: r,
	}
}

func (r *RedisCache) Get[T any](ctx context.Context, key string) (T, error) {
	res, err := r.client.Get(ctx, key).Result()
	if err != nil {
		var zero T

		if errors.Is(err, redis.Nil) {
			return zero, ErrCacheMiss
		}

		return zero, apperrors.Here(err)
	}

	var model T
	if err := json.Unmarshal([]byte(res), &model); err != nil {
		return model, apperrors.Here(err)
	}

	return model, nil
}

func (r *RedisCache) Set[T any](ctx context.Context, key string, value T, ttl time.Duration) error {
	data, err := json.Marshal(value)
	if err != nil {
		return apperrors.Here(err)
	}

	return apperrors.Here(r.client.Set(ctx, key, data, ttl).Err())
}

func (r *RedisCache) Invalidate(ctx context.Context, key string) error {
	return apperrors.Here(r.client.Del(ctx, key).Err())
}

func (r *RedisCache) InvalidateMany(ctx context.Context, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}

	return apperrors.Here(r.client.Del(ctx, keys...).Err())
}
