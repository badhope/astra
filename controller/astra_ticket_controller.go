package controller

import (
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

var astraTicketCategories = map[string]string{
	"payment": "充值与订单",
	"api":     "API 与模型",
	"account": "账号与登录",
	"bug":     "功能异常",
	"other":   "其他问题",
}

var astraTicketStatuses = map[string]string{
	"open":       "待处理",
	"processing": "处理中",
	"resolved":   "已解决",
	"closed":     "已关闭",
}

func astraTicketDTO(t *model.AstraTicket, messages []*model.AstraTicketMessage) gin.H {
	h := gin.H{
		"id":            t.Id,
		"user_id":       t.UserId,
		"username":      t.Username,
		"subject":       t.Subject,
		"category":      t.Category,
		"category_name": astraTicketCategories[t.Category],
		"status":        t.Status,
		"status_name":   astraTicketStatuses[t.Status],
		"priority":      t.Priority,
		"created_at":    t.CreatedAt,
		"updated_at":    t.UpdatedAt,
		"last_reply_at": t.LastReplyAt,
		"last_reply_by": t.LastReplyBy,
		"closed_at":     t.ClosedAt,
	}
	if messages != nil {
		h["messages"] = messages
	}
	return h
}

func astraCurrentUsername(c *gin.Context) string {
	if name := strings.TrimSpace(c.GetString("username")); name != "" {
		return name
	}
	return "用户"
}

// AstraListTickets 当前用户的工单列表。
func AstraListTickets(c *gin.Context) {
	userId := c.GetInt("id")
	list, err := model.ListAstraTickets(userId, 50)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取工单失败"})
		return
	}
	out := make([]gin.H, 0, len(list))
	for _, t := range list {
		out = append(out, astraTicketDTO(t, nil))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": out})
}

// AstraCreateTicket 创建工单。
func AstraCreateTicket(c *gin.Context) {
	userId := c.GetInt("id")
	var req struct {
		Subject  string `json:"subject"`
		Category string `json:"category"`
		Content  string `json:"content"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求格式错误"})
		return
	}
	req.Subject = strings.TrimSpace(req.Subject)
	req.Content = strings.TrimSpace(req.Content)
	req.Category = strings.TrimSpace(req.Category)
	if _, ok := astraTicketCategories[req.Category]; !ok {
		req.Category = "other"
	}
	if req.Subject == "" || utf8.RuneCountInString(req.Subject) > 120 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "标题不能为空，且不超过 120 字"})
		return
	}
	if req.Content == "" || utf8.RuneCountInString(req.Content) > 5000 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "问题描述不能为空，且不超过 5000 字"})
		return
	}
	openCount, err := model.CountOpenAstraTicketsByUser(userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "创建工单失败"})
		return
	}
	if openCount >= 20 {
		c.JSON(http.StatusTooManyRequests, gin.H{"success": false, "message": "你已有 20 个处理中的工单，请先等待客服回复或关闭旧工单"})
		return
	}
	now := time.Now().Unix()
	t := &model.AstraTicket{
		UserId: userId, Username: astraCurrentUsername(c), Subject: req.Subject,
		Category: req.Category, Status: "open", Priority: "normal",
		CreatedAt: now, UpdatedAt: now, LastReplyAt: now, LastReplyBy: "user",
	}
	msg := &model.AstraTicketMessage{UserId: userId, Author: "user", Content: req.Content, CreatedAt: now}
	if err := model.CreateAstraTicket(t, msg); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "创建工单失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraTicketDTO(t, []*model.AstraTicketMessage{msg})})
}

// AstraGetTicket 查看自己的工单详情。
func AstraGetTicket(c *gin.Context) {
	userId := c.GetInt("id")
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "工单编号错误"})
		return
	}
	t, err := model.GetAstraTicketForUser(id, userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取工单失败"})
		return
	}
	if t == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "工单不存在"})
		return
	}
	msgs, err := model.ListAstraTicketMessages(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取工单失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraTicketDTO(t, msgs)})
}

// AstraReplyTicket 用户回复自己的工单。
func AstraReplyTicket(c *gin.Context) {
	userId := c.GetInt("id")
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "工单编号错误"})
		return
	}
	t, err := model.GetAstraTicketForUser(id, userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取工单失败"})
		return
	}
	if t == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "工单不存在"})
		return
	}
	if t.Status == "closed" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "工单已关闭，请新建工单"})
		return
	}
	var req struct {
		Content string `json:"content"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求格式错误"})
		return
	}
	req.Content = strings.TrimSpace(req.Content)
	if req.Content == "" || utf8.RuneCountInString(req.Content) > 5000 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "回复内容不能为空，且不超过 5000 字"})
		return
	}
	now := time.Now().Unix()
	msg := &model.AstraTicketMessage{TicketId: t.Id, UserId: userId, Author: "user", Content: req.Content, CreatedAt: now}
	nextStatus := t.Status
	if nextStatus == "resolved" {
		nextStatus = "open"
	}
	if err := model.AddAstraTicketReply(t, msg, nextStatus, "user"); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "回复失败"})
		return
	}
	t.Status = nextStatus
	t.UpdatedAt = now
	t.LastReplyAt = now
	t.LastReplyBy = "user"
	msgs, _ := model.ListAstraTicketMessages(t.Id)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraTicketDTO(t, msgs)})
}

// AstraAdminListTickets 管理员工单列表。
func AstraAdminListTickets(c *gin.Context) {
	status := strings.TrimSpace(c.Query("status"))
	if status != "" {
		if _, ok := astraTicketStatuses[status]; !ok {
			status = ""
		}
	}
	list, err := model.ListAstraAdminTickets(status, 150)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取工单失败"})
		return
	}
	out := make([]gin.H, 0, len(list))
	for _, t := range list {
		out = append(out, astraTicketDTO(t, nil))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": out})
}

func astraAdminTicketLookup(c *gin.Context) (*model.AstraTicket, bool) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "工单编号错误"})
		return nil, false
	}
	t, err := model.GetAstraTicket(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取工单失败"})
		return nil, false
	}
	if t == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "工单不存在"})
		return nil, false
	}
	return t, true
}

// AstraAdminGetTicket 管理员查看任意工单。
func AstraAdminGetTicket(c *gin.Context) {
	t, ok := astraAdminTicketLookup(c)
	if !ok {
		return
	}
	msgs, err := model.ListAstraTicketMessages(t.Id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取工单失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraTicketDTO(t, msgs)})
}

// AstraAdminReplyTicket 管理员回复工单。
func AstraAdminReplyTicket(c *gin.Context) {
	t, ok := astraAdminTicketLookup(c)
	if !ok {
		return
	}
	if t.Status == "closed" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "工单已关闭，请先重新打开"})
		return
	}
	var req struct {
		Content string `json:"content"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求格式错误"})
		return
	}
	req.Content = strings.TrimSpace(req.Content)
	if req.Content == "" || utf8.RuneCountInString(req.Content) > 5000 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "回复内容不能为空，且不超过 5000 字"})
		return
	}
	now := time.Now().Unix()
	msg := &model.AstraTicketMessage{TicketId: t.Id, UserId: c.GetInt("id"), Author: "admin", Content: req.Content, CreatedAt: now}
	nextStatus := "processing"
	if t.Status == "closed" {
		nextStatus = "closed"
	}
	if err := model.AddAstraTicketReply(t, msg, nextStatus, astraCurrentUsername(c)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "回复失败"})
		return
	}
	t.Status = nextStatus
	t.UpdatedAt = now
	t.LastReplyAt = now
	t.LastReplyBy = astraCurrentUsername(c)
	astraNotifyTicketReplyInApp(t, req.Content)
	msgs, _ := model.ListAstraTicketMessages(t.Id)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraTicketDTO(t, msgs)})
}

// AstraAdminUpdateTicket 管理员更新工单状态。
func AstraAdminUpdateTicket(c *gin.Context) {
	t, ok := astraAdminTicketLookup(c)
	if !ok {
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求格式错误"})
		return
	}
	req.Status = strings.TrimSpace(req.Status)
	if _, ok := astraTicketStatuses[req.Status]; !ok {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "工单状态无效"})
		return
	}
	now := time.Now().Unix()
	if err := model.UpdateAstraTicketStatus(t.Id, req.Status, now); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "更新状态失败"})
		return
	}
	t.Status = req.Status
	t.UpdatedAt = now
	if req.Status == "closed" {
		t.ClosedAt = now
	} else if req.Status == "open" || req.Status == "processing" {
		t.ClosedAt = 0
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraTicketDTO(t, nil)})
}
