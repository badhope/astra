package middleware

import (
	"github.com/badhope/astra/service"
	"github.com/gin-gonic/gin"
)

// TokenTPMRateLimit 是 Higress/Envoy AI Gateway token 限流设计的轻量落地：
// 每个 API Token 60 秒 token 窗口，超限返回 429，并返回 x-ratelimit-* 响应头。
func TokenTPMRateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		service.TokenTPMWrap(c)
	}
}
