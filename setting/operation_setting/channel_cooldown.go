package operation_setting

import (
	"fmt"
	"strconv"
	"strings"
)

// ChannelCooldownSetting 渠道临时冷却时长配置（秒），四个值：限流 / 临时故障 / 余额配额 / 连续失败熔断。
// 设为 0 表示该类失败不做临时冷却（仍保留健康度扣分与自动禁用等其它机制）。
type ChannelCooldownSetting struct {
	RateLimitSeconds int `json:"rate_limit_seconds"`
	TransientSeconds int `json:"transient_seconds"`
	QuotaSeconds     int `json:"quota_seconds"`
	BreakerSeconds   int `json:"breaker_seconds"`
}

var ChannelCooldown = ChannelCooldownSetting{
	RateLimitSeconds: 30,
	TransientSeconds: 10,
	QuotaSeconds:     120,
	BreakerSeconds:   60,
}

func (c ChannelCooldownSetting) String() string {
	return fmt.Sprintf("%d,%d,%d,%d", c.RateLimitSeconds, c.TransientSeconds, c.QuotaSeconds, c.BreakerSeconds)
}

// ParseChannelCooldownSetting 解析 "限流,临时故障,余额配额,熔断" 四段秒数，每段 0~86400。
func ParseChannelCooldownSetting(value string) (ChannelCooldownSetting, error) {
	parts := strings.Split(strings.TrimSpace(value), ",")
	if len(parts) != 4 {
		return ChannelCooldownSetting{}, fmt.Errorf("渠道冷却配置需要 4 个逗号分隔的秒数（限流,临时故障,配额,熔断）")
	}
	values := make([]int, 4)
	for i, part := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n < 0 || n > 86400 {
			return ChannelCooldownSetting{}, fmt.Errorf("渠道冷却配置第 %d 项必须是 0~86400 的整数秒", i+1)
		}
		values[i] = n
	}
	return ChannelCooldownSetting{
		RateLimitSeconds: values[0],
		TransientSeconds: values[1],
		QuotaSeconds:     values[2],
		BreakerSeconds:   values[3],
	}, nil
}

// UpdateChannelCooldownSetting 更新内存配置；格式非法时返回错误且不修改当前值。
func UpdateChannelCooldownSetting(value string) error {
	parsed, err := ParseChannelCooldownSetting(value)
	if err != nil {
		return err
	}
	ChannelCooldown = parsed
	return nil
}

// ResetChannelCooldownSetting 恢复默认值（测试用）。
func ResetChannelCooldownSetting() {
	ChannelCooldown = ChannelCooldownSetting{RateLimitSeconds: 30, TransientSeconds: 10, QuotaSeconds: 120, BreakerSeconds: 60}
}
