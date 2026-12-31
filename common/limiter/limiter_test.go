package limiter

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"
	"github.com/go-redis/redis_rate/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRedisLimiterAllowAndReject(t *testing.T) {
	ctx := context.Background()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	require.NoError(t, client.Ping(ctx).Err())
	t.Cleanup(func() { _ = client.Close() })

	rl := New(ctx, client)
	limit := redis_rate.Limit{Rate: 2, Burst: 2, Period: PeriodSeconds(60)}

	ok, err := rl.Allow(ctx, "rateLimit:test", limit, 1)
	require.NoError(t, err)
	assert.True(t, ok)

	ok, err = rl.Allow(ctx, "rateLimit:test", limit, 1)
	require.NoError(t, err)
	assert.True(t, ok)

	ok, err = rl.Allow(ctx, "rateLimit:test", limit, 1)
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestPeriodSecondsSaturates(t *testing.T) {
	assert.Equal(t, int64(time.Second), int64(PeriodSeconds(0)))
	assert.Equal(t, int64(60*1e9), int64(PeriodSeconds(60)))
	assert.Positive(t, int64(PeriodSeconds(1<<62)))
}
