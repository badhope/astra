package setting

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestModelRequestRateLimitSnapshotCopiesGroups(t *testing.T) {
	oldGroup := ModelRequestRateLimitGroup
	oldEnabled, oldDuration, oldCount, oldSuccess := ModelRequestRateLimitEnabled, ModelRequestRateLimitDurationMinutes, ModelRequestRateLimitCount, ModelRequestRateLimitSuccessCount
	t.Cleanup(func() {
		ModelRequestRateLimitMutex.Lock()
		ModelRequestRateLimitGroup = oldGroup
		ModelRequestRateLimitMutex.Unlock()
		ModelRequestRateLimitEnabled = oldEnabled
		ModelRequestRateLimitDurationMinutes = oldDuration
		ModelRequestRateLimitCount = oldCount
		ModelRequestRateLimitSuccessCount = oldSuccess
	})
	require.NoError(t, UpdateModelRequestRateLimitGroupByJSONString(`{"vip":[100,80]}`))
	ModelRequestRateLimitEnabled = true
	ModelRequestRateLimitDurationMinutes = 5
	ModelRequestRateLimitCount = 50
	ModelRequestRateLimitSuccessCount = 40

	snapshot := GetModelRequestRateLimitSnapshot()
	require.True(t, snapshot.Enabled)
	require.Equal(t, 5, snapshot.DurationMinutes)
	require.Equal(t, 50, snapshot.RequestCount)
	require.Equal(t, 40, snapshot.SuccessCount)
	require.Equal(t, [2]int{100, 80}, snapshot.Groups["vip"])

	snapshot.Groups["vip"] = [2]int{1, 1}
	snapshot.Groups["other"] = [2]int{2, 2}
	current := GetModelRequestRateLimitSnapshot()
	require.Equal(t, [2]int{100, 80}, current.Groups["vip"])
	require.NotContains(t, current.Groups, "other")
}

func TestUpdateModelRequestRateLimitGroupKeepsOldOnInvalidJSON(t *testing.T) {
	oldGroup := ModelRequestRateLimitGroup
	t.Cleanup(func() {
		ModelRequestRateLimitMutex.Lock()
		ModelRequestRateLimitGroup = oldGroup
		ModelRequestRateLimitMutex.Unlock()
	})
	require.NoError(t, UpdateModelRequestRateLimitGroupByJSONString(`{"default":[10,9]}`))
	require.Error(t, UpdateModelRequestRateLimitGroupByJSONString(`not-json`))
	require.Equal(t, [2]int{10, 9}, GetModelRequestRateLimitSnapshot().Groups["default"])
}
