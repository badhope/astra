package model

import (
	"math"
	"sync"
	"time"

	"github.com/badhope/astra/setting/operation_setting"
)

const (
	healthMinScore        = 0.1
	healthFailureDecay    = 0.5
	healthSuccessRecovery = 0.25
	// ChannelBreakerFailureThreshold 连续上游失败达到该次数后，由调度层把渠道转入熔断冷却。
	ChannelBreakerFailureThreshold = 3
)

type healthScoreEntry struct {
	score               float64
	consecutiveFailures int
}

var (
	channelHealthMu      sync.Mutex
	channelHealthStates  = make(map[int]*healthScoreEntry)
	multiKeyHealthStates = make(map[int]map[int]*healthScoreEntry)
	keyCooldownUntil     = make(map[int]map[int]time.Time)
	keyCooldownNow       = time.Now
)

// RecordChannelFailure 按指数衰减下调渠道健康分，最低保留 healthMinScore 以便仍有低权重机会。
func RecordChannelFailure(channelID int) {
	if channelID <= 0 {
		return
	}
	channelHealthMu.Lock()
	defer channelHealthMu.Unlock()
	entry := channelHealthStates[channelID]
	if entry == nil {
		entry = &healthScoreEntry{score: 1}
		channelHealthStates[channelID] = entry
	}
	entry.score = math.Max(healthMinScore, entry.score*healthFailureDecay)
	entry.consecutiveFailures++
}

// RecordChannelSuccess 成功一次恢复部分健康分并清零连续失败计数；恢复满后清理状态。
func RecordChannelSuccess(channelID int) {
	if channelID <= 0 {
		return
	}
	channelHealthMu.Lock()
	defer channelHealthMu.Unlock()
	entry := channelHealthStates[channelID]
	if entry == nil {
		return
	}
	entry.consecutiveFailures = 0
	entry.score += (1 - entry.score) * healthSuccessRecovery
	if entry.score >= 0.999 {
		delete(channelHealthStates, channelID)
	}
}

// ChannelHealthScore 返回渠道当前健康系数（0.1~1，默认 1）。
func ChannelHealthScore(channelID int) float64 {
	if channelID <= 0 {
		return 1
	}
	channelHealthMu.Lock()
	defer channelHealthMu.Unlock()
	if entry, ok := channelHealthStates[channelID]; ok && entry != nil {
		return entry.score
	}
	return 1
}

// ChannelFailureStreak 返回渠道当前连续失败次数。
func ChannelFailureStreak(channelID int) int {
	if channelID <= 0 {
		return 0
	}
	channelHealthMu.Lock()
	defer channelHealthMu.Unlock()
	if entry, ok := channelHealthStates[channelID]; ok && entry != nil {
		return entry.consecutiveFailures
	}
	return 0
}

// RecordKeyFailure 在多 Key 渠道内下调单把 key 的健康分。
func RecordKeyFailure(channelID, keyIndex int) {
	if channelID <= 0 || keyIndex < 0 {
		return
	}
	channelHealthMu.Lock()
	defer channelHealthMu.Unlock()
	states := multiKeyHealthStates[channelID]
	if states == nil {
		states = make(map[int]*healthScoreEntry)
		multiKeyHealthStates[channelID] = states
	}
	entry := states[keyIndex]
	if entry == nil {
		entry = &healthScoreEntry{score: 1}
		states[keyIndex] = entry
	}
	entry.score = math.Max(healthMinScore, entry.score*healthFailureDecay)
	entry.consecutiveFailures++
}

// RecordKeySuccess 恢复单把 key 的健康分。
func RecordKeySuccess(channelID, keyIndex int) {
	if channelID <= 0 || keyIndex < 0 {
		return
	}
	channelHealthMu.Lock()
	defer channelHealthMu.Unlock()
	// 成功的 key 立即解除跨请求冷却，下一请求可以继续参与轮换。
	if cooled := keyCooldownUntil[channelID]; cooled != nil {
		delete(cooled, keyIndex)
		if len(cooled) == 0 {
			delete(keyCooldownUntil, channelID)
		}
	}
	states := multiKeyHealthStates[channelID]
	if states == nil {
		return
	}
	entry := states[keyIndex]
	if entry == nil {
		return
	}
	entry.consecutiveFailures = 0
	entry.score += (1 - entry.score) * healthSuccessRecovery
	if entry.score >= 0.999 {
		delete(states, keyIndex)
		if len(states) == 0 {
			delete(multiKeyHealthStates, channelID)
		}
	}
}

// MarkKeyCooldown 让多 Key 渠道中刚失败的 key 在后续请求里临时跳过 duration，
// 到期后自动重新参与轮换（被动探活恢复），避免每次请求都先撞到同一把坏 key。
func MarkKeyCooldown(channelID, keyIndex int, duration time.Duration) {
	if channelID <= 0 || keyIndex < 0 || duration <= 0 {
		return
	}
	channelHealthMu.Lock()
	defer channelHealthMu.Unlock()
	cooled := keyCooldownUntil[channelID]
	if cooled == nil {
		cooled = make(map[int]time.Time)
		keyCooldownUntil[channelID] = cooled
	}
	until := keyCooldownNow().Add(duration)
	if existing, ok := cooled[keyIndex]; !ok || until.After(existing) {
		cooled[keyIndex] = until
	}
}

// KeyCoolingDown 返回某把 key 是否仍在冷却期，并顺手清理过期记录。
func KeyCoolingDown(channelID, keyIndex int) bool {
	if channelID <= 0 || keyIndex < 0 {
		return false
	}
	channelHealthMu.Lock()
	defer channelHealthMu.Unlock()
	cooled := keyCooldownUntil[channelID]
	if cooled == nil {
		return false
	}
	until, ok := cooled[keyIndex]
	if !ok {
		return false
	}
	if !until.After(keyCooldownNow()) {
		delete(cooled, keyIndex)
		if len(cooled) == 0 {
			delete(keyCooldownUntil, channelID)
		}
		return false
	}
	return true
}

// filterCoolingDownKeys 从候选中剔除冷却中的 key；若全部在冷却则返回原候选（允许被动探测恢复）。
func filterCoolingDownKeys(channelID int, candidates []int) []int {
	if len(candidates) == 0 {
		return candidates
	}
	ready := make([]int, 0, len(candidates))
	for _, idx := range candidates {
		if !KeyCoolingDown(channelID, idx) {
			ready = append(ready, idx)
		}
	}
	if len(ready) == 0 {
		return candidates
	}
	return ready
}

// KeyHealthScore 返回多 Key 渠道内某把 key 的健康系数（默认 1）。
func KeyHealthScore(channelID, keyIndex int) float64 {
	if channelID <= 0 || keyIndex < 0 {
		return 1
	}
	channelHealthMu.Lock()
	defer channelHealthMu.Unlock()
	if states := multiKeyHealthStates[channelID]; states != nil {
		if entry := states[keyIndex]; entry != nil {
			return entry.score
		}
	}
	return 1
}

// effectiveChannelWeightValue 把健康系数乘到渠道权重上；权重 <=0 时保持原语义（0 表示走平滑默认值或未配置）。
func effectiveChannelWeightValue(channel *Channel) int {
	if channel == nil {
		return 0
	}
	weight := channel.GetWeight()
	if weight <= 0 {
		return weight
	}
	score := ChannelHealthScore(channel.Id)
	if score >= 1 {
		return weight
	}
	effective := int(math.Round(float64(weight) * score))
	if effective < 1 {
		effective = 1
	}
	return effective
}

// channelSelectionWeight 在健康分权重之上叠加同优先级选择策略（默认 weight 不做任何叠加）。
func channelSelectionWeight(channel *Channel) int {
	weight := effectiveChannelWeightValue(channel)
	if weight <= 0 || channel == nil {
		return weight
	}
	factor := 1.0
	// latency/balanced 优先使用最近真实请求窗口的 p95；没有样本时才回退到渠道测试响应时间。
	latencyMS := ChannelLatencyP95(channel.Id)
	if latencyMS <= 0 {
		latencyMS = channel.ResponseTime
	}
	switch operation_setting.ChannelSelectStrategy {
	case "latency":
		factor *= latencySelectionFactor(latencyMS)
	case "cost":
		factor *= costSelectionFactor(channel)
	case "balanced":
		factor *= latencySelectionFactor(latencyMS) * costSelectionFactor(channel)
	}
	if factor == 1.0 {
		return weight
	}
	if factor < 0.05 {
		factor = 0.05
	}
	if factor > 5 {
		factor = 5
	}
	effective := int(math.Round(float64(weight) * factor))
	if effective < 1 {
		effective = 1
	}
	return effective
}

// latencySelectionFactor 把响应延迟映射到 (0,1] 的权重因子：越快越接近 1；未测速(<=0)按中性 0.5。
func latencySelectionFactor(responseTimeMS int) float64 {
	if responseTimeMS <= 0 {
		return 0.5
	}
	return 1.0 / (1.0 + float64(responseTimeMS)/1000.0)
}

// costSelectionFactor 读取渠道 OtherInfo.cost_ratio（缺省 1）：成本越低权重越高。
func costSelectionFactor(channel *Channel) float64 {
	if channel == nil {
		return 1
	}
	if channel.CostRatio != nil {
		if ratio := *channel.CostRatio; ratio > 0 && !math.IsNaN(ratio) && !math.IsInf(ratio, 0) {
			return 1.0 / ratio
		}
		return 1
	}
	info := channel.GetOtherInfo()
	raw, ok := info["cost_ratio"]
	if !ok {
		return 1
	}
	ratio := 0.0
	switch value := raw.(type) {
	case float64:
		ratio = value
	case int:
		ratio = float64(value)
	case int64:
		ratio = float64(value)
	}
	if ratio <= 0 {
		return 1
	}
	return 1.0 / ratio
}

// effectiveAbilityWeight 用于无内存缓存的 DB 选路路径：ability 权重 + 10 为基数，再乘健康系数。
func effectiveAbilityWeight(channelID, abilityWeight int) int {
	base := abilityWeight + 10
	score := ChannelHealthScore(channelID)
	if score >= 1 {
		return base
	}
	effective := int(math.Round(float64(base) * score))
	if effective < 1 {
		effective = 1
	}
	return effective
}

// effectiveKeyWeights 合并显式配置权重与 key 健康系数，返回每个 key 下标的有效权重。
func (channel *Channel) effectiveKeyWeights() map[int]int {
	if channel == nil {
		return nil
	}
	count := len(channel.GetKeys())
	if channel.ChannelInfo.MultiKeySize > count {
		count = channel.ChannelInfo.MultiKeySize
	}
	if count <= 0 {
		return nil
	}
	weights := make(map[int]int, count)
	for i := 0; i < count; i++ {
		base := channel.ChannelInfo.MultiKeyWeights[i]
		if base <= 0 {
			base = 1
		}
		score := KeyHealthScore(channel.Id, i)
		effective := int(math.Round(float64(base) * score))
		if effective < 1 {
			effective = 1
		}
		weights[i] = effective
	}
	return weights
}

// ResetChannelHealthForTest 清空渠道/key 健康状态（供测试使用）。
func ResetChannelHealthForTest() {
	channelHealthMu.Lock()
	defer channelHealthMu.Unlock()
	channelHealthStates = make(map[int]*healthScoreEntry)
	multiKeyHealthStates = make(map[int]map[int]*healthScoreEntry)
	keyCooldownUntil = make(map[int]map[int]time.Time)
	keyCooldownNow = time.Now
}

// ChannelHealthInfo 是渠道健康状态的可观测快照。
type ChannelHealthInfo struct {
	ChannelID           int     `json:"channel_id"`
	HealthScore         float64 `json:"health_score"`
	ConsecutiveFailures int     `json:"consecutive_failures"`
}

// KeyHealthInfo 是多 Key 渠道内单个 key 的健康状态快照。
type KeyHealthInfo struct {
	ChannelID           int     `json:"channel_id"`
	KeyIndex            int     `json:"key_index"`
	HealthScore         float64 `json:"health_score"`
	ConsecutiveFailures int     `json:"consecutive_failures"`
}

// ChannelHealthSnapshot 返回当前所有健康分低于满分的渠道快照。
func ChannelHealthSnapshot() []ChannelHealthInfo {
	channelHealthMu.Lock()
	defer channelHealthMu.Unlock()
	items := make([]ChannelHealthInfo, 0, len(channelHealthStates))
	for id, entry := range channelHealthStates {
		if entry == nil {
			continue
		}
		items = append(items, ChannelHealthInfo{ChannelID: id, HealthScore: entry.score, ConsecutiveFailures: entry.consecutiveFailures})
	}
	return items
}

// KeyHealthSnapshot 返回当前所有健康分低于满分的 multi-key 快照。
func KeyHealthSnapshot() []KeyHealthInfo {
	channelHealthMu.Lock()
	defer channelHealthMu.Unlock()
	var items []KeyHealthInfo
	for channelID, states := range multiKeyHealthStates {
		for idx, entry := range states {
			if entry == nil {
				continue
			}
			items = append(items, KeyHealthInfo{ChannelID: channelID, KeyIndex: idx, HealthScore: entry.score, ConsecutiveFailures: entry.consecutiveFailures})
		}
	}
	return items
}
