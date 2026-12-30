package operation_setting

import "fmt"

// ChannelSelectStrategy 同优先级多渠道选择策略：
//   - "" / "weight"：按渠道权重（默认，保持原有行为）
//   - "latency"：在权重上叠加近期响应延迟因子，越快权重越高
//   - "cost"：叠加渠道 OtherInfo.cost_ratio 成本因子，越低权重越高
//   - "balanced"：同时叠加延迟与成本因子
var ChannelSelectStrategy = ""

func ParseChannelSelectStrategy(value string) error {
	switch value {
	case "", "weight", "latency", "cost", "balanced":
		ChannelSelectStrategy = value
		return nil
	default:
		return fmt.Errorf("无效的渠道选择策略 %q（可选：weight、latency、cost、balanced）", value)
	}
}

func ResetChannelSelectStrategy() {
	ChannelSelectStrategy = ""
}
