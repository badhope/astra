package controller

import (
	"net/http"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

// AstraAgentAdminQueueWorkers 管理员诊断接口：查看 Worker 在线状态、负载与当前队列治理告警。
func AstraAgentAdminQueueWorkers(c *gin.Context) {
	if c.GetInt("role") < common.RoleAdminUser {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "仅管理员可以查看 Worker 诊断信息"})
		return
	}
	now := time.Now().Unix()
	workers, err := model.ListAstraAgentWorkerInfos(now)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取 Worker 列表失败"})
		return
	}
	stats, _ := model.GetAstraAgentQueueStats(0)
	states, _ := model.ListAstraAgentAlertStates(30)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"server_time":                 now,
		"workers":                     workers,
		"workers_total":               stats.WorkersTotal,
		"workers_online":              stats.WorkersOnline,
		"workers_stale":               stats.WorkersStale,
		"worker_online_seconds":       model.AstraAgentWorkerOnlineSeconds,
		"oldest_queued_alert_seconds": astraAgentQueueAlertSeconds(),
		"alerts":                      astraAgentQueueAlerts(stats),
		"queue_stats":                 stats,
		"alert_states":                states,
		"alert_cooldown_seconds":      astraAgentAlertCooldownSeconds(),
		"alert_eval_seconds":          astraAgentAlertEvalSeconds(),
		"notify_channels_configured":  len(astraAgentApprovalNotifyChannels()),
	}})
}
