package controller

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

func astraNotificationDTO(n *model.AstraNotification) gin.H {
	if n == nil {
		return gin.H{}
	}
	return gin.H{
		"id":         n.Id,
		"kind":       n.Kind,
		"title":      n.Title,
		"content":    n.Content,
		"link":       n.Link,
		"task_id":    n.TaskId,
		"read_at":    n.ReadAt,
		"created_at": n.CreatedAt,
	}
}

// AstraListNotifications 当前用户站内通知列表（按时间倒序，支持游标分页与只看未读）。
func AstraListNotifications(c *gin.Context) {
	userId := c.GetInt("id")
	if userId <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	limit := 20
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	beforeId := 0
	if raw := strings.TrimSpace(c.Query("before_id")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			beforeId = v
		}
	}
	unreadRaw := strings.ToLower(strings.TrimSpace(c.Query("unread")))
	unreadOnly := unreadRaw == "1" || unreadRaw == "true"
	items, err := model.ListAstraNotifications(userId, beforeId, limit, unreadOnly)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取通知失败"})
		return
	}
	unread, _ := model.CountUnreadAstraNotifications(userId)
	out := make([]gin.H, 0, len(items))
	for _, item := range items {
		out = append(out, astraNotificationDTO(item))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"items":        out,
		"unread_count": unread,
		"has_more":     len(items) == limit,
	}})
}

// AstraNotificationUnreadCount 仅返回未读数，供顶栏徽标轮询。
func AstraNotificationUnreadCount(c *gin.Context) {
	userId := c.GetInt("id")
	if userId <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	unread, err := model.CountUnreadAstraNotifications(userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取未读通知失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"unread_count": unread}})
}

// AstraMarkNotificationRead 将单条通知标记为已读。
func AstraMarkNotificationRead(c *gin.Context) {
	userId := c.GetInt("id")
	id, err := strconv.Atoi(c.Param("id"))
	if userId <= 0 || err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "通知编号错误"})
		return
	}
	changed, err := model.MarkAstraNotificationRead(id, userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "更新通知失败"})
		return
	}
	unread, _ := model.CountUnreadAstraNotifications(userId)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"id": id, "changed": changed, "unread_count": unread,
	}})
}

// AstraMarkAllNotificationsRead 将当前用户全部未读通知标记为已读。
func AstraMarkAllNotificationsRead(c *gin.Context) {
	userId := c.GetInt("id")
	if userId <= 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	updated, err := model.MarkAllAstraNotificationsRead(userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "更新通知失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"updated": updated, "unread_count": 0,
	}})
}

// AstraDeleteNotification 删除本人的一条通知。
func AstraDeleteNotification(c *gin.Context) {
	userId := c.GetInt("id")
	id, err := strconv.Atoi(c.Param("id"))
	if userId <= 0 || err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "通知编号错误"})
		return
	}
	deleted, err := model.DeleteAstraNotification(id, userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "删除通知失败"})
		return
	}
	if !deleted {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "通知不存在"})
		return
	}
	unread, _ := model.CountUnreadAstraNotifications(userId)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"id": id, "deleted": true, "unread_count": unread,
	}})
}

func astraTaskNotificationLink(taskId int) string {
	return fmt.Sprintf("/?view=chat&task=%d", taskId)
}

// astraNotifyTaskEventInApp 为 Agent 任务关键状态创建站内通知；同一用户同一次状态更新幂等。
func astraNotifyTaskEventInApp(userId, taskId int, event string, extra map[string]any) {
	if userId <= 0 || taskId <= 0 {
		return
	}
	t, err := model.GetAstraAgentTaskById(taskId)
	if err != nil || t == nil || t.UserId != userId {
		return
	}
	title := strings.TrimSpace(t.Title)
	if title == "" {
		title = fmt.Sprintf("任务 #%d", taskId)
	}
	title = astraTruncate(title, 60)
	event = strings.ToLower(strings.TrimSpace(event))
	now := t.UpdatedAt
	if now <= 0 {
		now = common.GetTimestamp()
	}
	kind := ""
	notifTitle := ""
	content := ""
	link := astraTaskNotificationLink(taskId)
	switch event {
	case "task.done":
		kind = "task_done"
		notifTitle = "Agent 任务已完成：" + title
		content = astraTruncate(strings.TrimSpace(t.Result), 220)
		if content == "" {
			content = "点击查看任务结果与产物。"
		}
	case "task.failed":
		kind = "task_failed"
		notifTitle = "Agent 任务执行失败：" + title
		reason := strings.TrimSpace(t.Error)
		if reason == "" && extra != nil {
			reason = fmt.Sprint(extra["error"])
		}
		content = astraTruncate(reason, 220)
		if content == "" {
			content = "任务执行失败，点击查看原因。"
		}
	case "task.stopped":
		// 用户手动停止自己发起的任务不必再提醒；只记录非手动终止（如超时/系统回收）。
		if strings.Contains(t.Error, "手动停止") || strings.Contains(t.Error, "通过 MCP 停止") {
			return
		}
		kind = "task_stopped"
		notifTitle = "Agent 任务已停止：" + title
		content = astraTruncate(strings.TrimSpace(t.Error), 220)
		if content == "" {
			content = "任务已停止，点击查看详情。"
		}
	case "task.waiting_approval":
		waitKind := ""
		if extra != nil {
			waitKind = strings.ToLower(strings.TrimSpace(fmt.Sprint(extra["kind"])))
		}
		if waitKind == "question" {
			kind = "task_question"
			notifTitle = "Agent 需要你补充信息：" + title
			content = ""
			if extra != nil {
				content = fmt.Sprint(extra["question"])
			}
			if strings.TrimSpace(content) == "" {
				content = "任务暂停中，请回到对话补充信息。"
			}
		} else {
			kind = "task_approval"
			notifTitle = "Agent 需要你审批：" + title
			action := ""
			thought := ""
			if extra != nil {
				action = strings.TrimSpace(fmt.Sprint(extra["action"]))
				thought = strings.TrimSpace(fmt.Sprint(extra["thought"]))
			}
			content = "任务等待你确认后继续。"
			if action != "" {
				content = "待审批操作：" + action
			}
			if thought != "" {
				content += "；" + thought
			}
		}
		content = astraTruncate(content, 220)
	default:
		return
	}
	created, _ := model.CreateAstraNotification(&model.AstraNotification{
		UserId:    userId,
		Kind:      kind,
		Title:     notifTitle,
		Content:   content,
		Link:      link,
		TaskId:    taskId,
		DedupeKey: fmt.Sprintf("task:%d:%s:%d", taskId, event, now),
		CreatedAt: common.GetTimestamp(),
	})
	if created {
		astraAgentPushNotifyUser(userId, notifTitle, content, link, kind)
	}
}

func astraNotifyTicketReplyInApp(t *model.AstraTicket, content string) {
	if t == nil || t.UserId <= 0 {
		return
	}
	now := common.GetTimestamp()
	subject := astraTruncate(strings.TrimSpace(t.Subject), 60)
	if subject == "" {
		subject = fmt.Sprintf("工单 #%d", t.Id)
	}
	notifTitle := "工单有新回复：" + subject
	notifContent := astraTruncate(strings.TrimSpace(content), 220)
	created, _ := model.CreateAstraNotification(&model.AstraNotification{
		UserId:    t.UserId,
		Kind:      "ticket_reply",
		Title:     notifTitle,
		Content:   notifContent,
		Link:      "/support",
		DedupeKey: fmt.Sprintf("ticket:%d:reply:%d", t.Id, now),
		CreatedAt: now,
	})
	if created {
		astraAgentPushNotifyUser(t.UserId, notifTitle, notifContent, "/support", "ticket_reply")
	}
}

func astraNotifyTeamJoinedInApp(team *model.AstraAgentTeam, target *model.User, role string) {
	if team == nil || target == nil || target.Id <= 0 {
		return
	}
	now := common.GetTimestamp()
	roleLabel := map[string]string{
		model.AstraTeamRoleOwner:  "所有者",
		model.AstraTeamRoleAdmin:  "管理员",
		model.AstraTeamRoleMember: "成员",
		model.AstraTeamRoleViewer: "只读",
	}[role]
	if roleLabel == "" {
		roleLabel = role
	}
	teamName := astraTruncate(strings.TrimSpace(team.Name), 60)
	if teamName == "" {
		teamName = fmt.Sprintf("团队 #%d", team.Id)
	}
	notifTitle := "你已加入团队：" + teamName
	notifContent := "团队角色：" + roleLabel + "。团队空间可共享项目、CI 令牌和团队额度。"
	created, _ := model.CreateAstraNotification(&model.AstraNotification{
		UserId:    target.Id,
		Kind:      "team_joined",
		Title:     notifTitle,
		Content:   notifContent,
		Link:      "/?view=chat",
		DedupeKey: fmt.Sprintf("team:%d:member:%d:%d", team.Id, target.Id, now),
		CreatedAt: now,
	})
	if created {
		astraAgentPushNotifyUser(target.Id, notifTitle, notifContent, "/?view=chat", "team_joined")
	}
}

// astraNotifyQueueAlertInApp 将队列告警/恢复同步到所有启用管理员的站内通知中心。
func astraNotifyQueueAlertInApp(it astraAgentAlertItem, resolved bool, stats *model.AstraAgentQueueStats, now int64) {
	if now <= 0 {
		now = common.GetTimestamp()
	}
	ids, err := model.ListAstraNotificationAdminUserIds()
	if err != nil || len(ids) == 0 {
		return
	}
	title := "队列告警：" + it.Severity
	content := it.Message
	kind := "queue_alert"
	dedupe := fmt.Sprintf("alert:%s:active:%d", it.Key, now)
	if resolved {
		kind = "queue_resolved"
		title = "队列告警已恢复：" + it.Key
		content = "原活跃告警：" + it.Message
		dedupe = fmt.Sprintf("alert:%s:resolved:%d", it.Key, now)
	} else if st, _ := model.GetAstraAgentAlertState(it.Key); st != nil && st.Since > 0 {
		dedupe = fmt.Sprintf("alert:%s:active:%d", it.Key, st.Since)
	}
	if stats != nil {
		content += fmt.Sprintf("（队列活跃 %d，排队 %d，运行中 %d，Worker 在线 %d/%d）",
			stats.ActiveTotal, stats.Queued, stats.Running, stats.WorkersOnline, stats.WorkersTotal)
	}
	content = astraTruncate(content, 220)
	for _, uid := range ids {
		created, _ := model.CreateAstraNotification(&model.AstraNotification{
			UserId:    uid,
			Kind:      kind,
			Title:     title,
			Content:   content,
			Link:      "/admin?tab=agentops",
			DedupeKey: dedupe,
			CreatedAt: now,
		})
		if created {
			astraAgentPushNotifyUser(uid, title, content, "/admin?tab=agentops", kind)
		}
	}
}
