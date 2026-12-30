package operation_setting

import (
	"fmt"
	"strconv"
	"strings"
)

// TokenTPMWindowLimit：每个 API Token 在 60 秒窗口内的 token 上限（0=关闭，默认关闭不改变现状）。
// 对标 Higress / Envoy AI Gateway 的 token 配额预占 + 结算设计，Astra 采用轻量日志聚合实现。
var TokenTPMWindowLimit int64 = 0

func ParseTokenTPMWindowLimit(value string) error {
	value = strings.TrimSpace(value)
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil || n < 0 || n > 10_000_000_000 {
		return fmt.Errorf("TokenTPMWindowLimit 必须是 0~10000000000 的整数（0 表示关闭）")
	}
	TokenTPMWindowLimit = n
	return nil
}

func ResetTokenTPMWindowLimit() { TokenTPMWindowLimit = 0 }
