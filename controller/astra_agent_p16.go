package controller

import (
	"net/http"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

// P16：管理员队列告警诊断与手动立即评估。

func astraAgentAdminQueueAlertPayload(now int64) gin.H {
	stats, _ := model.GetAstraAgentQueueStats(0)
	states, _ := model.ListAstraAgentAlertStates(30)
	return gin.H{
		"server_time":                now,
		"queue_stats":                stats,
		"alerts":                     astraAgentQueueAlerts(stats),
		"alert_states":               states,
		"queue_alert_seconds":        astraAgentQueueAlertSeconds(),
		"alert_cooldown_seconds":     astraAgentAlertCooldownSeconds(),
		"alert_eval_seconds":         astraAgentAlertEvalSeconds(),
		"notify_channels_configured": len(astraAgentApprovalNotifyChannels()),
	}
}

// AstraAgentAdminEvaluateQueueAlerts 管理员手动触发一次队列告警评估（同步发送通知后返回最新状态）。
func AstraAgentAdminEvaluateQueueAlerts(c *gin.Context) {
	if c.GetInt("role") < common.RoleAdminUser {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "仅管理员可以触发队列告警评估"})
		return
	}
	now := time.Now().Unix()
	astraAgentEvaluateQueueAlerts(now)
	data := astraAgentAdminQueueAlertPayload(now)
	data["evaluated_at"] = now
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}
