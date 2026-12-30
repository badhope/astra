package service

import (
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const maxRateLimitResetDelay = time.Hour

// ParseRateLimitReset 从上游 429/5xx 响应头解析上游要求的恢复等待时间。
// 参考 GPT-Load internal/health/ratelimit.go 的头部族识别，按 Astra 需要精简重写：
//   - retry-after：秒数或 HTTP-date
//   - anthropic-ratelimit-*-reset：RFC3339 时间或秒数
//   - x-ratelimit-reset / x-ratelimit-reset-*：相对秒数（值明显是 Unix 时间戳时按时间戳处理）
//
// 返回 (0, false) 表示没有可用信息；结果封顶 1 小时，避免恶意/异常头把渠道冷却锁死。
func ParseRateLimitReset(header http.Header, now time.Time) time.Duration {
	if header == nil {
		return 0
	}
	limit := now.Add(maxRateLimitResetDelay)
	best := time.Time{}
	for name, values := range header {
		lower := strings.ToLower(name)
		isRetryAfter := lower == "retry-after"
		isAnthropicReset := strings.HasPrefix(lower, "anthropic-ratelimit-") && strings.HasSuffix(lower, "-reset")
		isXReset := lower == "x-ratelimit-reset" || strings.HasPrefix(lower, "x-ratelimit-reset-")
		if !isRetryAfter && !isAnthropicReset && !isXReset {
			continue
		}
		for _, raw := range values {
			raw = strings.TrimSpace(raw)
			if raw == "" {
				continue
			}
			var until time.Time
			if seconds, err := strconv.ParseInt(raw, 10, 64); err == nil && seconds > 0 {
				switch {
				case isAnthropicReset && seconds > 1_000_000_000:
					until = time.Unix(seconds, 0)
				case isXReset && seconds > 1_000_000_000:
					until = time.Unix(seconds, 0)
				default:
					if seconds <= math.MaxInt64/int64(time.Second) {
						until = now.Add(time.Duration(seconds) * time.Second)
					}
				}
			} else if isRetryAfter {
				if t, err := http.ParseTime(raw); err == nil {
					until = t
				}
			} else if t, err := time.Parse(time.RFC3339, raw); err == nil {
				until = t
			}
			if until.After(now) && until.After(best) {
				best = until
			}
		}
	}
	if best.IsZero() {
		return 0
	}
	if best.After(limit) {
		return maxRateLimitResetDelay
	}
	return best.Sub(now)
}
