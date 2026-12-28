package middleware

import (
	"github.com/badhope/astra/common"
	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

func CORS() gin.HandlerFunc {
	config := cors.DefaultConfig()
	config.AllowAllOrigins = true
	// 通配源不能与凭据同时使用：浏览器会拒绝 `*` + credentials 组合，
	// 且会话 Cookie 已通过同源 + SameSite 保护。第三方工具走 Bearer Token，
	// 不需要跨源携带 Cookie。
	config.AllowCredentials = false
	config.AllowMethods = []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"}
	config.AllowHeaders = []string{"*"}
	return cors.New(config)
}

func Version() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-New-Api-Version", common.Version)
		c.Next()
	}
}
