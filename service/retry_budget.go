package service

import (
	"strconv"
	"strings"

	"github.com/badhope/astra/common"
	"github.com/gin-gonic/gin"
)

// HeaderMaxRetries 允许调用方为单个请求收紧重试次数（参考 Portkey 的请求级 retry.attempts）。
// 只能把预算调小到 0..common.RetryTimes，不能突破全局上限；非法值按默认预算处理。
const HeaderMaxRetries = "X-Astra-Max-Retries"

func RequestMaxRetries(c *gin.Context) int {
	defaultBudget := common.RetryTimes
	if defaultBudget < 0 {
		defaultBudget = 0
	}
	if c == nil {
		return defaultBudget
	}
	raw := strings.TrimSpace(c.GetHeader(HeaderMaxRetries))
	if raw == "" {
		return defaultBudget
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return defaultBudget
	}
	if n < 0 {
		return 0
	}
	if n > defaultBudget {
		return defaultBudget
	}
	return n
}
