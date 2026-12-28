package setting

import (
	"fmt"
	"math"
	"sync"

	"github.com/badhope/astra/common"
)

// maxRateLimitDurationSeconds is the largest window the count cap is computed
// against (24h). Token-bucket capacity is count*duration; this keeps that
// product inside int64 when the window is at most a day.
const maxRateLimitDurationSeconds = 24 * 60 * 60

// maxModelRequestRateLimitCount is math.MaxInt64 / maxRateLimitDurationSeconds.
// It is the largest count that cannot overflow int64(count)*duration for a
// window of at most 24 hours.
const maxModelRequestRateLimitCount int64 = math.MaxInt64 / maxRateLimitDurationSeconds

var ModelRequestRateLimitEnabled = false
var ModelRequestRateLimitDurationMinutes = 1
var ModelRequestRateLimitCount = 0
var ModelRequestRateLimitSuccessCount = 1000
var ModelRequestRateLimitGroup = map[string][2]int{}

// 免费模型每日额度（按调用次数计，只对定价为 0 的免费模型生效）
var FreeModelDailyLimitEnabled = true
var FreeModelUserDailyLimit = 200
var FreeModelUserTotalDailyLimit = 100
var FreeModelSiteDailyLimit = 2000
var ModelRequestRateLimitMutex sync.RWMutex

func ModelRequestRateLimitGroup2JSONString() string {
	ModelRequestRateLimitMutex.RLock()
	defer ModelRequestRateLimitMutex.RUnlock()

	jsonBytes, err := common.Marshal(ModelRequestRateLimitGroup)
	if err != nil {
		common.SysLog(common.LogText("error marshalling model ratio: %s", err.Error()))
	}
	return string(jsonBytes)
}

func UpdateModelRequestRateLimitGroupByJSONString(jsonStr string) error {
	var next map[string][2]int
	if err := common.Unmarshal([]byte(jsonStr), &next); err != nil {
		return err
	}
	ModelRequestRateLimitMutex.Lock()
	defer ModelRequestRateLimitMutex.Unlock()
	ModelRequestRateLimitGroup = next
	return nil
}

// ModelRequestRateLimitSnapshot is the public, read-only view of the site
// request rate-limit settings exposed on the pricing endpoint.
type ModelRequestRateLimitSnapshot struct {
	Enabled         bool              `json:"enabled"`
	DurationMinutes int               `json:"duration_minutes"`
	RequestCount    int               `json:"request_count"`
	SuccessCount    int               `json:"success_count"`
	Groups          map[string][2]int `json:"groups"`
}

// GetModelRequestRateLimitSnapshot returns a copy of the active rate-limit
// configuration so callers never share the mutable group map.
func GetModelRequestRateLimitSnapshot() ModelRequestRateLimitSnapshot {
	ModelRequestRateLimitMutex.RLock()
	defer ModelRequestRateLimitMutex.RUnlock()
	groups := make(map[string][2]int, len(ModelRequestRateLimitGroup))
	for group, limits := range ModelRequestRateLimitGroup {
		groups[group] = limits
	}
	return ModelRequestRateLimitSnapshot{
		Enabled:         ModelRequestRateLimitEnabled,
		DurationMinutes: ModelRequestRateLimitDurationMinutes,
		RequestCount:    ModelRequestRateLimitCount,
		SuccessCount:    ModelRequestRateLimitSuccessCount,
		Groups:          groups,
	}
}

func GetGroupRateLimit(group string) (totalCount, successCount int, found bool) {
	ModelRequestRateLimitMutex.RLock()
	defer ModelRequestRateLimitMutex.RUnlock()

	if ModelRequestRateLimitGroup == nil {
		return 0, 0, false
	}

	limits, found := ModelRequestRateLimitGroup[group]
	if !found {
		return 0, 0, false
	}
	return limits[0], limits[1], true
}

func CheckModelRequestRateLimitGroup(jsonStr string) error {
	checkModelRequestRateLimitGroup := make(map[string][2]int)
	err := common.Unmarshal([]byte(jsonStr), &checkModelRequestRateLimitGroup)
	if err != nil {
		return err
	}
	for group, limits := range checkModelRequestRateLimitGroup {
		if limits[0] < 0 || limits[1] < 1 {
			return fmt.Errorf("group %s has negative rate limit values: [%d, %d]", group, limits[0], limits[1])
		}
		if int64(limits[0]) > maxModelRequestRateLimitCount || int64(limits[1]) > maxModelRequestRateLimitCount {
			return fmt.Errorf("group %s [%d, %d] exceeds max rate limit %d", group, limits[0], limits[1], maxModelRequestRateLimitCount)
		}
	}

	return nil
}
