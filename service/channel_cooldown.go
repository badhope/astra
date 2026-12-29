package service

import (
	"sync"
	"time"

	"github.com/badhope/astra/dto"
)

const (
	channelCooldownRateLimit = 30 * time.Second
	channelCooldownTransient = 10 * time.Second
	channelCooldownQuota     = 2 * time.Minute
)

type channelCooldownState struct {
	until     time.Time
	failure   FailureClass
	triggered time.Time
}

var (
	channelCooldownMu  sync.Mutex
	channelCooldowns   = make(map[int]channelCooldownState)
	channelCooldownNow = time.Now
)

// ChannelCooldownDuration 返回失败类别对应的渠道临时冷却时长；0 表示不做临时冷却。
// 参考 LiteLLM router cooldown 的分级思路：限流短冷却、临时故障更短、余额/配额长冷却；
// 凭证失效等由自动禁用渠道/换 Key 处理，不在这里重复。
func ChannelCooldownDuration(class FailureClass) time.Duration {
	switch class {
	case FailureClassRateLimit:
		return channelCooldownRateLimit
	case FailureClassTransient:
		return channelCooldownTransient
	case FailureClassQuota:
		return channelCooldownQuota
	}
	return 0
}

// MarkChannelCooldown 记录某个单 Key 渠道进入临时冷却。
func MarkChannelCooldown(channelID int, class FailureClass) {
	if channelID <= 0 {
		return
	}
	duration := ChannelCooldownDuration(class)
	if duration <= 0 {
		return
	}
	now := channelCooldownNow()
	channelCooldownMu.Lock()
	defer channelCooldownMu.Unlock()
	if current, ok := channelCooldowns[channelID]; ok && current.until.After(now.Add(duration)) {
		return
	}
	channelCooldowns[channelID] = channelCooldownState{
		until:     now.Add(duration),
		failure:   class,
		triggered: now,
	}
}

// CooledDownChannelIDs 返回当前仍在冷却期内的渠道 ID，并顺手清理已过期记录。
func CooledDownChannelIDs(now time.Time) []int {
	channelCooldownMu.Lock()
	defer channelCooldownMu.Unlock()
	var ids []int
	for id, state := range channelCooldowns {
		if state.until.After(now) {
			ids = append(ids, id)
		} else {
			delete(channelCooldowns, id)
		}
	}
	return ids
}

// ChannelCooldownStatus 供日志/测试读取某渠道当前的冷却状态。
func ChannelCooldownStatus(channelID int) (until time.Time, class FailureClass, ok bool) {
	channelCooldownMu.Lock()
	defer channelCooldownMu.Unlock()
	state, exists := channelCooldowns[channelID]
	if !exists {
		return time.Time{}, "", false
	}
	return state.until, state.failure, true
}

// cooledDownChannelFilters 在原过滤条件后追加“跳过冷却中渠道”的过滤条件；
// 若当前没有渠道在冷却期，返回原过滤条件与 false。
func cooledDownChannelFilters(base []dto.ChannelFilter) ([]dto.ChannelFilter, bool) {
	ids := CooledDownChannelIDs(time.Now())
	if len(ids) == 0 {
		return base, false
	}
	filters := make([]dto.ChannelFilter, 0, len(base)+1)
	filters = append(filters, base...)
	filters = append(filters, dto.ChannelFilter{Kind: dto.FilterExcludedChannels, ExcludedChannelIDs: ids})
	return filters, true
}

func resetChannelCooldownsForTest() {
	channelCooldownMu.Lock()
	defer channelCooldownMu.Unlock()
	channelCooldowns = make(map[int]channelCooldownState)
	channelCooldownNow = time.Now
}
