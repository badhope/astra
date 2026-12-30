package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/badhope/astra/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseRateLimitReset(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	h := http.Header{}
	h.Set("Retry-After", "45")
	assert.Equal(t, 45*time.Second, ParseRateLimitReset(h, now))

	h = http.Header{}
	h.Set("Retry-After", now.Add(90*time.Second).Format(http.TimeFormat))
	assert.Equal(t, 90*time.Second, ParseRateLimitReset(h, now))

	h = http.Header{}
	h.Set("Anthropic-RateLimit-Requests-Reset", now.Add(2*time.Minute).Format(time.RFC3339))
	assert.Equal(t, 2*time.Minute, ParseRateLimitReset(h, now))

	h = http.Header{}
	h.Set("x-ratelimit-reset-requests", "30")
	assert.Equal(t, 30*time.Second, ParseRateLimitReset(h, now))

	h = http.Header{}
	h.Set("Retry-After", "99999")
	assert.Equal(t, time.Hour, ParseRateLimitReset(h, now))

	assert.Equal(t, time.Duration(0), ParseRateLimitReset(http.Header{}, now))
	h = http.Header{}
	h.Set("Retry-After", "soon")
	assert.Equal(t, time.Duration(0), ParseRateLimitReset(h, now))
}

func TestMarkChannelCooldownHonorsRetryAfterHint(t *testing.T) {
	resetChannelCooldownsForTest()
	t.Cleanup(resetChannelCooldownsForTest)
	MarkChannelCooldownWithHint(801, FailureClassRateLimit, 45*time.Second)
	until, class, ok := ChannelCooldownStatus(801)
	assert.True(t, ok)
	assert.Equal(t, FailureClassRateLimit, class)
	assert.GreaterOrEqual(t, time.Until(until), 44*time.Second, "hint extends cooldown beyond default 30s")
	// hint shorter than configured cooldown never shortens it
	MarkChannelCooldownWithHint(802, FailureClassQuota, 5*time.Second)
	until, _, ok = ChannelCooldownStatus(802)
	assert.True(t, ok)
	assert.GreaterOrEqual(t, time.Until(until), 119*time.Second)
}

func TestKeyCooldownDuration(t *testing.T) {
	operation_setting.ResetChannelCooldownSetting()
	t.Cleanup(operation_setting.ResetChannelCooldownSetting)
	assert.Equal(t, 30*time.Second, KeyCooldownDuration(FailureClassRateLimit))
	assert.Equal(t, 120*time.Second, KeyCooldownDuration(FailureClassCredential))
}

func TestRelayErrorHandlerCapturesRetryAfter(t *testing.T) {
	resp := &http.Response{
		StatusCode: http.StatusTooManyRequests,
		Header:     http.Header{"Retry-After": {"45"}},
		Body:       io.NopCloser(strings.NewReader(`{"error":{"message":"rate limit exceeded"}}`)),
	}
	err := RelayErrorHandler(context.Background(), resp, false)
	require.NotNil(t, err)
	assert.Equal(t, http.StatusTooManyRequests, err.StatusCode)
	assert.Equal(t, 45, err.RetryAfterSeconds)
}
