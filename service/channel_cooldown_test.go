package service

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/badhope/astra/dto"
	"github.com/badhope/astra/model"
	"github.com/badhope/astra/relaykit/types"
	"github.com/badhope/astra/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChannelCooldownDurationByClass(t *testing.T) {
	assert.Equal(t, channelCooldownRateLimit, ChannelCooldownDuration(FailureClassRateLimit))
	assert.Equal(t, channelCooldownTransient, ChannelCooldownDuration(FailureClassTransient))
	assert.Equal(t, channelCooldownQuota, ChannelCooldownDuration(FailureClassQuota))
	assert.Zero(t, ChannelCooldownDuration(FailureClassCredential))
	assert.Zero(t, ChannelCooldownDuration(FailureClassCallerFault))
	assert.Zero(t, ChannelCooldownDuration(FailureClassModelAccess))
}

func TestChannelCooldownExpiresAndFilters(t *testing.T) {
	resetChannelCooldownsForTest()
	t.Cleanup(resetChannelCooldownsForTest)
	now := time.Date(2026, 12, 30, 2, 0, 0, 0, time.UTC)
	channelCooldownNow = func() time.Time { return now }

	MarkChannelCooldown(7, FailureClassRateLimit)
	MarkChannelCooldown(8, FailureClassCallerFault) // 不冷却
	MarkChannelCooldown(9, FailureClassTransient)

	ids := CooledDownChannelIDs(now)
	assert.ElementsMatch(t, []int{7, 9}, ids)
	filters, applied := cooledDownChannelFilters(nil)
	require.True(t, applied)
	require.Len(t, filters, 1)
	assert.Equal(t, dto.FilterExcludedChannels, filters[0].Kind)
	assert.ElementsMatch(t, []int{7, 9}, filters[0].ExcludedChannelIDs)

	// 临时故障 10 秒后过期，限流 30 秒后过期。
	later := now.Add(11 * time.Second)
	assert.Equal(t, []int{7}, CooledDownChannelIDs(later))
	until, class, ok := ChannelCooldownStatus(7)
	assert.True(t, ok)
	assert.Equal(t, FailureClassRateLimit, class)
	assert.Equal(t, now.Add(channelCooldownRateLimit), until)

	expired := now.Add(31 * time.Second)
	assert.Empty(t, CooledDownChannelIDs(expired))
	_, _, ok = ChannelCooldownStatus(7)
	assert.False(t, ok, "expired entry is cleaned up")
}

func TestProcessChannelErrorMarksCooldownOnlyForSingleKeyChannels(t *testing.T) {
	resetChannelCooldownsForTest()
	t.Cleanup(resetChannelCooldownsForTest)
	err := openAIErr(http.StatusTooManyRequests, "rate_limit_error", "Rate limit reached for requests", "")
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	ProcessChannelError(c, types.ChannelError{ChannelId: 7, ChannelName: "single"}, err, nil)
	assert.ElementsMatch(t, []int{7}, CooledDownChannelIDs(time.Now()))

	multiCtx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ProcessChannelError(multiCtx, types.ChannelError{ChannelId: 8, ChannelName: "multi", IsMultiKey: true, UsingKey: "k1"}, err, nil)
	assert.NotContains(t, CooledDownChannelIDs(time.Now()), 8, "multi-key channel cools the failed key per-request instead of the whole channel")
	assert.Equal(t, map[int]bool{0: true}, FailedKeyIndexes(multiCtx, 8))
}

func TestNoteChannelFailureStreakOpensBreakerAndSuccessResets(t *testing.T) {
	resetChannelCooldownsForTest()
	model.ResetChannelHealthForTest()
	t.Cleanup(func() {
		resetChannelCooldownsForTest()
		model.ResetChannelHealthForTest()
	})
	now := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	channelCooldownNow = func() time.Time { return now }

	NoteChannelFailureStreak(15, FailureClassTransient)
	NoteChannelFailureStreak(15, FailureClassTransient)
	_, _, ok := ChannelCooldownStatus(15)
	assert.False(t, ok, "below threshold does not open breaker")

	NoteChannelFailureStreak(15, FailureClassTransient)
	until, class, ok := ChannelCooldownStatus(15)
	require.True(t, ok)
	assert.Equal(t, FailureClassTransient, class)
	assert.Equal(t, now.Add(channelBreakerCooldown), until, "third consecutive failure opens 60s breaker")

	model.RecordChannelFailure(15)
	NoteChannelSuccessStreak(15)
	model.RecordChannelSuccess(15)
	assert.Equal(t, 0, model.ChannelFailureStreak(15))
	// 清理已到期熔断记录后，连续失败计数已清零，再失败两次不应熔断。
	CooledDownChannelIDs(now.Add(channelBreakerCooldown + time.Second))
	NoteChannelFailureStreak(15, FailureClassTransient)
	NoteChannelFailureStreak(15, FailureClassTransient)
	_, _, ok = ChannelCooldownStatus(15)
	assert.False(t, ok)
}

func TestChannelCooldownConfigTakesEffectAndSnapshot(t *testing.T) {
	resetChannelCooldownsForTest()
	t.Cleanup(resetChannelCooldownsForTest)
	operation_setting.ResetChannelCooldownSetting()
	t.Cleanup(operation_setting.ResetChannelCooldownSetting)
	require.NoError(t, operation_setting.UpdateChannelCooldownSetting("7,3,11,9"))

	assert.Equal(t, 7*time.Second, ChannelCooldownDuration(FailureClassRateLimit))
	assert.Equal(t, 3*time.Second, ChannelCooldownDuration(FailureClassTransient))
	assert.Equal(t, 11*time.Second, ChannelCooldownDuration(FailureClassQuota))

	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	channelCooldownNow = func() time.Time { return now }
	MarkChannelCooldown(20, FailureClassRateLimit)
	items, cfg := ChannelCooldownSnapshot()
	require.Len(t, items, 1)
	assert.Equal(t, 20, items[0].ChannelID)
	assert.Equal(t, FailureClassRateLimit, items[0].FailureClass)
	assert.Equal(t, int64(7), items[0].RemainingSeconds)
	assert.Equal(t, 7, cfg.RateLimitSeconds)
	assert.Equal(t, 9, cfg.BreakerSeconds)
}
