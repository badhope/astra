package controller

import (
	"net/http"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// P16：管理员队列告警诊断与手动立即评估。

func xjAgentAdminQueueAlertPayload(now int64) gin.H {
	stats, _ := model.GetXjAgentQueueStats(0)
	states, _ := model.ListXjAgentAlertStates(30)
	return gin.H{
		"server_time":                now,
		"queue_stats":                stats,
		"alerts":                     xjAgentQueueAlerts(stats),
		"alert_states":               states,
		"queue_alert_seconds":        xjAgentQueueAlertSeconds(),
		"alert_cooldown_seconds":     xjAgentAlertCooldownSeconds(),
		"alert_eval_seconds":         xjAgentAlertEvalSeconds(),
		"notify_channels_configured": len(xjAgentApprovalNotifyChannels()),
	}
}

// XjAgentAdminEvaluateQueueAlerts 管理员手动触发一次队列告警评估（同步发送通知后返回最新状态）。
func XjAgentAdminEvaluateQueueAlerts(c *gin.Context) {
	if c.GetInt("role") < common.RoleAdminUser {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "仅管理员可以触发队列告警评估"})
		return
	}
	now := time.Now().Unix()
	xjAgentEvaluateQueueAlerts(now)
	data := xjAgentAdminQueueAlertPayload(now)
	data["evaluated_at"] = now
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}
