package limiter

import (
	"context"
	"fmt"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/go-redis/redis_rate/v9"
)

// RedisLimiter is a thin wrapper around redis_rate's GCRA limiter. The
// underlying implementation owns the atomic Redis script and key expiry, so we
// do not maintain a custom Lua token bucket here.
type RedisLimiter struct {
	limiter *redis_rate.Limiter
}

// New builds a Redis-backed limiter for the given client.
func New(_ context.Context, client *redis.Client) *RedisLimiter {
	return &RedisLimiter{limiter: redis_rate.NewLimiter(client)}
}

// Allow reports whether n events are allowed for key under limit.
func (rl *RedisLimiter) Allow(ctx context.Context, key string, limit redis_rate.Limit, n int) (bool, error) {
	if n <= 0 {
		n = 1
	}
	res, err := rl.limiter.AllowN(ctx, key, limit, n)
	if err != nil {
		return false, fmt.Errorf("rate limit failed: %w", err)
	}
	return res.Allowed > 0, nil
}

// PeriodSeconds converts a positive second count to a time.Duration, saturating
// instead of overflowing for out-of-range settings.
func PeriodSeconds(seconds int64) time.Duration {
	if seconds <= 0 {
		return time.Second
	}
	if seconds > int64(1<<63-1)/int64(time.Second) {
		return time.Duration(1<<63 - 1)
	}
	return time.Duration(seconds) * time.Second
}
