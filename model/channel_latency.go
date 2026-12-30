package model

import (
	"sort"
	"sync"
)

const channelLatencyWindow = 64

var (
	channelLatencyMu sync.Mutex
	channelLatency   = make(map[int][]int)
)

// RecordChannelLatency 记录渠道最近一次真实请求耗时（毫秒），供 latency/balanced 选路计算 p95。
func RecordChannelLatency(channelID, ms int) {
	if channelID <= 0 || ms < 0 {
		return
	}
	channelLatencyMu.Lock()
	defer channelLatencyMu.Unlock()
	samples := channelLatency[channelID]
	if len(samples) >= channelLatencyWindow {
		copy(samples, samples[1:])
		samples = samples[:len(samples)-1]
	}
	samples = append(samples, ms)
	channelLatency[channelID] = samples
}

// ChannelLatencyP95 返回渠道最近窗口内的 p95 耗时（毫秒）；样本不足返回 0 由调用方回退。
func ChannelLatencyP95(channelID int) int {
	if channelID <= 0 {
		return 0
	}
	channelLatencyMu.Lock()
	defer channelLatencyMu.Unlock()
	samples := channelLatency[channelID]
	if len(samples) == 0 {
		return 0
	}
	sorted := append([]int(nil), samples...)
	sort.Ints(sorted)
	idx := (len(sorted)*95+99)/100 - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

// ResetChannelLatencyForTest 清空延迟窗口（测试隔离）。
func ResetChannelLatencyForTest() {
	channelLatencyMu.Lock()
	channelLatency = make(map[int][]int)
	channelLatencyMu.Unlock()
}
