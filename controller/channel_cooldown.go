package controller

import (
	"net/http"

	"github.com/badhope/astra/model"
	"github.com/badhope/astra/service"
	"github.com/gin-gonic/gin"
)

// GetChannelCooldownStatus 返回渠道冷却与健康度实时快照（仅 Root 管理接口）。
func GetChannelCooldownStatus(c *gin.Context) {
	cooldowns, config := service.ChannelCooldownSnapshot()
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"config":         config,
			"cooldowns":      cooldowns,
			"channel_health": model.ChannelHealthSnapshot(),
			"key_health":     model.KeyHealthSnapshot(),
		},
	})
}
