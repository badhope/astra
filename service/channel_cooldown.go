package service

import (
	"sync"
	"time"

	"github.com/badhope/astra/dto"
	"github.com/badhope/astra/model"
	"github.com/badhope/astra/setting/operation_setting"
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

const channelBreakerCooldown = 60 * time.Second

var (
	channelCooldownMu     sync.Mutex
	channelCooldowns      = make(map[int]channelCooldownState)
	channelFailureStreaks = make(map[int]int)
	channelCooldownNow    = time.Now
)

// ChannelCooldownDuration 返回失败类别对应的渠道临时冷却时长；0 表示不做临时冷却。
// 参考 LiteLLM router cooldown 的分级思路：限流短冷却、临时故障更短、余额/配额长冷却；
// 凭证失效等由自动禁用渠道/换 Key 处理，不在这里重复。
func ChannelCooldownDuration(class FailureClass) time.Duration {
	switch class {
	case FailureClassRateLimit:
		return time.Duration(operation_setting.ChannelCooldown.RateLimitSeconds) * time.Second
	case FailureClassTransient:
		return time.Duration(operation_setting.ChannelCooldown.TransientSeconds) * time.Second
	case FailureClassQuota:
		return time.Duration(operation_setting.ChannelCooldown.QuotaSeconds) * time.Second
	}
	return 0
}

// KeyCooldownDuration 返回多 Key 渠道单把 key 的跨请求冷却时长：
// 限流/临时故障/配额沿用渠道冷却配置；凭证/模型权限等永久性单 key 故障按配额与熔断的
// 较长者冷却，到期后下一次请求自动重新尝试（被动探活恢复）。
func KeyCooldownDuration(class FailureClass) time.Duration {
	duration := ChannelCooldownDuration(class)
	if class.IsPermanentPerKey() {
		quota := time.Duration(operation_setting.ChannelCooldown.QuotaSeconds) * time.Second
		breaker := time.Duration(operation_setting.ChannelCooldown.BreakerSeconds) * time.Second
		if breaker > duration {
			duration = breaker
		}
		if quota > duration {
			duration = quota
		}
	}
	return duration
}

// MarkChannelCooldown 记录某个单 Key 渠道进入临时冷却。
func MarkChannelCooldown(channelID int, class FailureClass) {
	MarkChannelCooldownWithHint(channelID, class, 0)
}

// MarkChannelCooldownWithHint 在配置的基础冷却时长与上游 Retry-After 提示之间取较长者。
// hint 为 0 或短于基础时长时保持原有配置行为；调用方负责把 hint 封顶（见 ParseRateLimitReset）。
func MarkChannelCooldownWithHint(channelID int, class FailureClass, hint time.Duration) {
	duration := ChannelCooldownDuration(class)
	if hint > duration {
		duration = hint
	}
	if channelID <= 0 || duration <= 0 {
		return
	}
	markChannelCooldownFor(channelID, class, duration)
}

func markChannelCooldownFor(channelID int, class FailureClass, duration time.Duration) {
	if channelID <= 0 || duration <= 0 {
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

// NoteChannelFailureStreak 记录单 Key 渠道连续可重试失败次数；达到阈值后进入更长熔断冷却，
// 冷却到期后自动半开放行（由普通冷却到期逻辑完成，不需要人工干预）。
func NoteChannelFailureStreak(channelID int, class FailureClass) {
	if channelID <= 0 || !class.Retryable() {
		return
	}
	channelCooldownMu.Lock()
	channelFailureStreaks[channelID]++
	streak := channelFailureStreaks[channelID]
	channelCooldownMu.Unlock()
	if streak < model.ChannelBreakerFailureThreshold {
		return
	}
	duration := ChannelCooldownDuration(class)
	breaker := time.Duration(operation_setting.ChannelCooldown.BreakerSeconds) * time.Second
	if breaker > 0 && duration < breaker {
		duration = breaker
	}
	if duration <= 0 {
		return
	}
	markChannelCooldownFor(channelID, class, duration)
}

// NoteChannelSuccessStreak 成功请求后清零连续失败计数。
func NoteChannelSuccessStreak(channelID int) {
	if channelID <= 0 {
		return
	}
	channelCooldownMu.Lock()
	delete(channelFailureStreaks, channelID)
	channelCooldownMu.Unlock()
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
	ids := CooledDownChannelIDs(channelCooldownNow())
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
	channelFailureStreaks = make(map[int]int)
	channelCooldownNow = time.Now
}

// CooldownInfo 是单个渠道冷却状态的可观测快照。
type CooldownInfo struct {
	ChannelID        int          `json:"channel_id"`
	FailureClass     FailureClass `json:"failure_class"`
	Until            int64        `json:"until"`
	RemainingSeconds int64        `json:"remaining_seconds"`
	FailureStreak    int          `json:"failure_streak"`
}

// ChannelCooldownSnapshot 返回当前全部仍在冷却期内的渠道与配置（供管理接口/运维排查）。
func ChannelCooldownSnapshot() ([]CooldownInfo, operation_setting.ChannelCooldownSetting) {
	now := channelCooldownNow()
	cfg := operation_setting.ChannelCooldown
	channelCooldownMu.Lock()
	defer channelCooldownMu.Unlock()
	var items []CooldownInfo
	for id, state := range channelCooldowns {
		remaining := state.until.Sub(now)
		if remaining <= 0 {
			delete(channelCooldowns, id)
			continue
		}
		items = append(items, CooldownInfo{
			ChannelID:        id,
			FailureClass:     state.failure,
			Until:            state.until.Unix(),
			RemainingSeconds: int64(remaining.Seconds()),
			FailureStreak:    channelFailureStreaks[id],
		})
	}
	return items, cfg
}
