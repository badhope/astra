package controller

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

const (
	xjAgentInboundMaxChannels = 20
	xjAgentInboundMaxBody     = 1 << 20
)

func xjAgentInboundDTO(ch *model.XjAgentInboundChannel) gin.H {
	if ch == nil {
		return nil
	}
	ch.HasSecret = strings.TrimSpace(ch.Secret) != ""
	return gin.H{
		"id": ch.Id, "user_id": ch.UserId, "project_id": ch.ProjectId, "name": ch.Name,
		"platform": ch.Platform, "token": ch.Token, "has_secret": ch.HasSecret,
		"model": ch.Model, "group": ch.Group, "permission_mode": ch.PermissionMode,
		"goal_mode": ch.GoalMode, "enabled": ch.Enabled, "task_count": ch.TaskCount,
		"last_used_at": ch.LastUsedAt, "created_at": ch.CreatedAt, "updated_at": ch.UpdatedAt,
		"endpoint": "/api/xj/agent/inbound/" + ch.Token,
	}
}

func xjAgentInboundPlatform(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "feishu", "lark":
		return "feishu"
	case "wecom", "weixin":
		return "wecom"
	case "dingtalk", "dingding":
		return "dingtalk"
	default:
		return "generic"
	}
}

func xjAgentInboundRandomToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "xjin_" + hex.EncodeToString(b), nil
}

// XjAgentListInboundChannels 列出当前用户的入站通道。
func XjAgentListInboundChannels(c *gin.Context) {
	userId := c.GetInt("id")
	items, err := model.ListXjAgentInboundChannels(userId, 50)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取入站通道失败"})
		return
	}
	out := make([]gin.H, 0, len(items))
	for _, ch := range items {
		out = append(out, xjAgentInboundDTO(ch))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": out})
}

// XjAgentCreateInboundChannel 创建入站通道（如飞书/企微/钉钉机器人回调）。
func XjAgentCreateInboundChannel(c *gin.Context) {
	userId := c.GetInt("id")
	if model.CountXjAgentInboundChannels(userId) >= xjAgentInboundMaxChannels {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": fmt.Sprintf("入站通道数量已达上限（%d 个）", xjAgentInboundMaxChannels)})
		return
	}
	var req struct {
		Name           string `json:"name"`
		ProjectId      int    `json:"project_id"`
		Platform       string `json:"platform"`
		Secret         string `json:"secret"`
		Model          string `json:"model"`
		Group          string `json:"group"`
		PermissionMode string `json:"permission_mode"`
		GoalMode       bool   `json:"goal_mode"`
	}
	if err := xjAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": xjAgentBindErrorMessage(err)})
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || utf8.RuneCountInString(name) > 120 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "通道名称不能为空，且不超过 120 字"})
		return
	}
	if req.ProjectId < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "项目参数无效"})
		return
	}
	if req.ProjectId > 0 {
		p, role := model.GetXjAgentProjectAccess(req.ProjectId, userId)
		if p == nil || model.XjAgentTeamRoleRank(role) < 2 {
			c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "项目不存在或无写入权限"})
			return
		}
	}
	req.Model = strings.TrimSpace(req.Model)
	req.Group = strings.TrimSpace(req.Group)
	if req.Model == "" || req.Group == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请填写触发任务使用的模型与分组"})
		return
	}
	if err := xjAgentValidateUserGroup(userId, req.Group); err != nil {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": err.Error()})
		return
	}
	perm, ok := xjAgentNormalizePermissionMode(req.PermissionMode)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "权限模式无效"})
		return
	}
	token, err := xjAgentInboundRandomToken()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "生成通道令牌失败"})
		return
	}
	now := time.Now().Unix()
	ch := &model.XjAgentInboundChannel{
		UserId: userId, ProjectId: req.ProjectId, Name: name, Platform: xjAgentInboundPlatform(req.Platform),
		Token: token, Secret: strings.TrimSpace(req.Secret), Model: req.Model, Group: req.Group,
		PermissionMode: perm, GoalMode: req.GoalMode, Enabled: true, CreatedAt: now, UpdatedAt: now,
	}
	if err := model.CreateXjAgentInboundChannel(ch); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "创建入站通道失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": xjAgentInboundDTO(ch)})
}

// XjAgentUpdateInboundChannel 更新通道配置（模型/分组/项目/启用状态/密钥）。
func XjAgentUpdateInboundChannel(c *gin.Context) {
	userId := c.GetInt("id")
	var id int
	if _, err := fmt.Sscanf(c.Param("id"), "%d", &id); err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "通道 ID 无效"})
		return
	}
	ch, err := model.GetXjAgentInboundChannelById(id)
	if err != nil || ch.UserId != userId {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "入站通道不存在"})
		return
	}
	var req struct {
		Name           *string `json:"name"`
		ProjectId      *int    `json:"project_id"`
		Platform       *string `json:"platform"`
		Secret         *string `json:"secret"`
		Model          *string `json:"model"`
		Group          *string `json:"group"`
		PermissionMode *string `json:"permission_mode"`
		GoalMode       *bool   `json:"goal_mode"`
		Enabled        *bool   `json:"enabled"`
	}
	if err := xjAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": xjAgentBindErrorMessage(err)})
		return
	}
	fields := map[string]any{"updated_at": time.Now().Unix()}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" || utf8.RuneCountInString(name) > 120 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "通道名称不能为空，且不超过 120 字"})
			return
		}
		fields["name"] = name
	}
	if req.ProjectId != nil {
		if *req.ProjectId < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "项目参数无效"})
			return
		}
		if *req.ProjectId > 0 {
			p, role := model.GetXjAgentProjectAccess(*req.ProjectId, userId)
			if p == nil || model.XjAgentTeamRoleRank(role) < 2 {
				c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "项目不存在或无写入权限"})
				return
			}
		}
		fields["project_id"] = *req.ProjectId
	}
	if req.Platform != nil {
		fields["platform"] = xjAgentInboundPlatform(*req.Platform)
	}
	if req.Secret != nil {
		fields["secret"] = strings.TrimSpace(*req.Secret)
	}
	if req.Model != nil {
		fields["model"] = strings.TrimSpace(*req.Model)
	}
	if req.Group != nil {
		group := strings.TrimSpace(*req.Group)
		if err := xjAgentValidateUserGroup(userId, group); err != nil {
			c.JSON(http.StatusForbidden, gin.H{"success": false, "message": err.Error()})
			return
		}
		fields["group"] = group
	}
	if req.PermissionMode != nil {
		perm, ok := xjAgentNormalizePermissionMode(*req.PermissionMode)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "权限模式无效"})
			return
		}
		fields["permission_mode"] = perm
	}
	if req.GoalMode != nil {
		fields["goal_mode"] = *req.GoalMode
	}
	if req.Enabled != nil {
		fields["enabled"] = *req.Enabled
	}
	if err := model.UpdateXjAgentInboundChannel(id, userId, fields); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "更新入站通道失败"})
		return
	}
	updated, _ := model.GetXjAgentInboundChannelById(id)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": xjAgentInboundDTO(updated)})
}

// XjAgentRotateInboundToken 轮换公共回调 token，旧 URL 立即失效。
func XjAgentRotateInboundToken(c *gin.Context) {
	userId := c.GetInt("id")
	var id int
	if _, err := fmt.Sscanf(c.Param("id"), "%d", &id); err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "通道 ID 无效"})
		return
	}
	ch, err := model.GetXjAgentInboundChannelById(id)
	if err != nil || ch.UserId != userId {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "入站通道不存在"})
		return
	}
	token, err := xjAgentInboundRandomToken()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "生成通道令牌失败"})
		return
	}
	if err := model.UpdateXjAgentInboundChannel(id, userId, map[string]any{"token": token, "updated_at": time.Now().Unix()}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "轮换令牌失败"})
		return
	}
	updated, _ := model.GetXjAgentInboundChannelById(id)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": xjAgentInboundDTO(updated)})
}

// XjAgentDeleteInboundChannel 删除入站通道。
func XjAgentDeleteInboundChannel(c *gin.Context) {
	userId := c.GetInt("id")
	var id int
	if _, err := fmt.Sscanf(c.Param("id"), "%d", &id); err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "通道 ID 无效"})
		return
	}
	ch, err := model.GetXjAgentInboundChannelById(id)
	if err != nil || ch.UserId != userId {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "入站通道不存在"})
		return
	}
	if err := model.DeleteXjAgentInboundChannel(id, userId); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "删除入站通道失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

var xjAgentInboundXMLContent = regexp.MustCompile(`(?s)<Content>(?:<!\[CDATA\[)?(.*?)(?:\]\]>)?</Content>`)
var xjAgentInboundXMLMsgType = regexp.MustCompile(`(?s)<MsgType>(?:<!\[CDATA\[)?(\w+)`)

type xjAgentInboundMessage struct {
	Text      string
	EventId   string
	Sender    string
	Challenge string
	IsVerify  bool
}

// xjAgentInboundParse 从各平台回调体提取文本，并处理飞书 URL 校验。返回 error 时直接 400。
func xjAgentInboundParse(platform string, body []byte, secret string, c *gin.Context) (*xjAgentInboundMessage, error) {
	trimmed := strings.TrimSpace(string(body))
	msg := &xjAgentInboundMessage{}
	if strings.HasPrefix(trimmed, "<") {
		if platform != "wecom" {
			return nil, errors.New("仅企业微信支持 XML 回调")
		}
		if !xjAgentInboundXMLMsgType.MatchString(trimmed) || !strings.Contains(trimmed, "text") {
			return nil, errors.New("仅支持文本消息")
		}
		m := xjAgentInboundXMLContent.FindStringSubmatch(trimmed)
		if len(m) < 2 {
			return nil, errors.New("消息内容为空")
		}
		msg.Text = strings.TrimSpace(m[1])
		if strings.Contains(trimmed, "<MsgId>") {
			msg.EventId = "wecom:" + xjAgentInboundRegexValue(trimmed, "MsgId")
		}
		return msg, nil
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		if platform == "generic" {
			msg.Text = trimmed
			return msg, nil
		}
		return nil, errors.New("回调体不是合法 JSON")
	}
	if platform == "feishu" {
		if t, _ := payload["type"].(string); t == "url_verification" {
			challenge, _ := payload["challenge"].(string)
			if secret != "" {
				got, _ := payload["token"].(string)
				if got == "" || !hmac.Equal([]byte(got), []byte(secret)) {
					return nil, errors.New("飞书 verification token 校验失败")
				}
			}
			msg.Challenge = challenge
			msg.IsVerify = true
			return msg, nil
		}
		if header := xjAgentAnyMap(payload["header"]); header != nil {
			if secret != "" {
				got, _ := header["token"].(string)
				if got != "" && !hmac.Equal([]byte(got), []byte(secret)) {
					return nil, errors.New("飞书验证令牌不匹配")
				}
			}
			if id, _ := header["event_id"].(string); id != "" {
				msg.EventId = "feishu:" + id
			}
		}
		ev := xjAgentAnyMap(payload["event"])
		if ev == nil {
			ev = payload
		}
		if id, _ := ev["event_id"].(string); id != "" && msg.EventId == "" {
			msg.EventId = "feishu:" + id
		}
		if token, _ := payload["token"].(string); token != "" && secret != "" && !hmac.Equal([]byte(token), []byte(secret)) {
			return nil, errors.New("飞书验证令牌不匹配")
		}
		if sender := xjAgentAnyMap(ev["sender"]); sender != nil {
			if sid := xjAgentAnyMap(sender["sender_id"]); sid != nil {
				msg.Sender, _ = sid["open_id"].(string)
			}
		}
		m := xjAgentAnyMap(ev["message"])
		if m == nil {
			m = xjAgentAnyMap(ev["event"])
			if m != nil {
				m = xjAgentAnyMap(m["message"])
			}
		}
		if m == nil {
			return nil, errors.New("飞书事件缺少 message")
		}
		if mt, _ := m["message_type"].(string); mt != "" && mt != "text" {
			return nil, errors.New("仅支持文本消息")
		}
		content, _ := m["content"].(string)
		var inner map[string]any
		if json.Unmarshal([]byte(content), &inner) == nil {
			msg.Text, _ = inner["text"].(string)
		} else {
			msg.Text = content
		}
	} else {
		if secret != "" && platform == "dingtalk" {
			ts := c.GetHeader("timestamp")
			sign := c.GetHeader("sign")
			mac := hmac.New(sha256.New, []byte(secret))
			mac.Write([]byte(ts + "\n" + secret))
			want := base64.StdEncoding.EncodeToString(mac.Sum(nil))
			if ts == "" || sign == "" || !hmac.Equal([]byte(sign), []byte(want)) {
				return nil, errors.New("钉钉签名校验失败")
			}
		}
		msg.Text = xjAgentInboundExtractText(payload)
		if id := xjAgentInboundFirstString(payload, "event_id", "msgId", "message_id"); id != "" {
			msg.EventId = platform + ":" + id
		}
		if sender := xjAgentInboundFirstString(payload, "sender", "userid", "user_id"); sender != "" {
			msg.Sender = sender
		}
	}
	msg.Text = strings.TrimSpace(msg.Text)
	return msg, nil
}

func xjAgentInboundRegexValue(xml, tag string) string {
	re := regexp.MustCompile(`(?s)<` + tag + `>(?:<!\[CDATA\[)?(.*?)(?:\]\]>)?</` + tag + `>`)
	if m := re.FindStringSubmatch(xml); len(m) >= 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

func xjAgentInboundFirstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
		if nested := xjAgentAnyMap(m[k]); nested != nil {
			if v, ok := nested["open_id"].(string); ok && v != "" {
				return v
			}
			if v, ok := nested["userid"].(string); ok && v != "" {
				return v
			}
		}
	}
	return ""
}

func xjAgentInboundExtractText(payload map[string]any) string {
	if v, ok := payload["text"].(string); ok && strings.TrimSpace(v) != "" {
		return v
	}
	for _, k := range []string{"content", "message", "prompt", "query"} {
		if v, ok := payload[k].(string); ok && strings.TrimSpace(v) != "" {
			return v
		}
	}
	for _, k := range []string{"text", "content", "message"} {
		if m := xjAgentAnyMap(payload[k]); m != nil {
			if v, ok := m["content"].(string); ok && strings.TrimSpace(v) != "" {
				return v
			}
			if v, ok := m["text"].(string); ok && strings.TrimSpace(v) != "" {
				return v
			}
		}
	}
	return ""
}

// xjAgentCreateInboundTask 用入站通道配置创建队列任务并签发任务令牌。
func xjAgentCreateInboundTask(ch *model.XjAgentInboundChannel, text string) (*model.XjAgentTask, error) {
	userId := ch.UserId
	if err := xjAgentValidateUserGroup(userId, ch.Group); err != nil {
		return nil, err
	}
	var project *model.XjAgentProject
	if ch.ProjectId > 0 {
		p, role := model.GetXjAgentProjectAccess(ch.ProjectId, userId)
		if p == nil || model.XjAgentTeamRoleRank(role) < 2 {
			return nil, errors.New("绑定项目不存在或无写入权限")
		}
		if !xjAgentProjectWorkspaceAlive(p) {
			return nil, errors.New("绑定项目工作区不存在")
		}
		if msg := xjAgentTeamQuotaBlocked(p); msg != "" {
			return nil, errors.New(msg)
		}
		project = p
	}
	est, err := xjAgentEstimateInfo(text, ch.Model, ch.Group)
	if err != nil {
		return nil, err
	}
	isFree := est.Free
	if isFree {
		if msg, blocked := xjAgentFreeModelBlocked(ch.Model); blocked {
			return nil, errors.New(msg)
		}
	}
	maxCost := 2.0
	maxCostQuota := int64(0)
	if !isFree {
		if maxCost < 0.5 || maxCost > xjAgentMaxCostCNY {
			maxCost = xjAgentDefaultMaxCostCNY
		}
		maxCostQuota = int64(maxCost * xjAgentQuotaPerCNY)
		q, _ := model.GetUserQuota(userId, true)
		estQuota := int64(est.EstCostCNY * xjAgentQuotaPerCNY)
		if q <= 0 || int64(q) < estQuota {
			return nil, errors.New("账户余额不足，请先充值或换用免费模型")
		}
	}
	now := common.GetTimestamp()
	route := xjAgentResolveRoute(ch.Model, ch.Group, text, est.EstSteps, isFree, false)
	priority := 1
	maxSteps := xjAgentPaidMaxSteps
	if isFree {
		priority = 0
		maxSteps = xjAgentFreeMaxSteps
	}
	title := strings.TrimSpace(text)
	if utf8.RuneCountInString(title) > 40 {
		title = string([]rune(title)[:40]) + "…"
	}
	task := &model.XjAgentTask{
		UserId: userId, Title: title, Prompt: text, Model: ch.Model, Group: ch.Group,
		RouteJson: xjAgentRouteJSON(route), ProjectId: ch.ProjectId, PermissionMode: ch.PermissionMode,
		Status: "queued", StepsJson: "[]", AttachmentsJson: "[]", Priority: priority,
		QueueWeight: xjAgentQueueWeightInteractive, MaxSteps: maxSteps, MaxCostQuota: maxCostQuota,
		Confirmed: true, GoalMode: ch.GoalMode, Goal: "", AcceptanceCriteria: "",
		GoalStatus: map[bool]string{true: "pending", false: ""}[ch.GoalMode],
		CreatedAt:  now, UpdatedAt: now, LastProgressAt: now,
	}
	if ch.GoalMode {
		task.Goal = text
	}
	q, _ := model.GetUserQuota(userId, true)
	task.QuotaBefore, task.QuotaAfter = int64(q), int64(q)
	if err := model.CreateXjAgentTask(task); err != nil {
		return nil, err
	}
	if _, err := xjAgentCreateTaskToken(task); err != nil {
		_ = model.UpdateXjAgentTask(task.Id, map[string]any{"status": "failed", "error": "创建任务令牌失败", "finished_at": now, "updated_at": now})
		return nil, errors.New("创建任务令牌失败")
	}
	if project != nil {
		_ = model.UpdateXjAgentProjectById(project.Id, map[string]any{"last_task_at": now, "updated_at": now})
	}
	model.PublishXjAgentTaskEvent(task.Id)
	return task, nil
}

// XjAgentInboundWebhook 公共入站回调：校验 token / 可选签名与事件去重后创建 Agent 任务。
func XjAgentInboundWebhook(c *gin.Context) {
	token := strings.TrimSpace(c.Param("token"))
	if token == "" || !strings.HasPrefix(token, "xjin_") {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "通道不存在"})
		return
	}
	ch, err := model.GetXjAgentInboundChannelByToken(token)
	if err != nil || ch == nil || !ch.Enabled {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "通道不存在或已停用"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, xjAgentInboundMaxBody+1))
	if err != nil || len(body) > xjAgentInboundMaxBody {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"success": false, "message": "回调体过大"})
		return
	}
	msg, err := xjAgentInboundParse(ch.Platform, body, ch.Secret, c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	if msg.IsVerify {
		c.JSON(http.StatusOK, gin.H{"challenge": msg.Challenge})
		return
	}
	text := strings.TrimSpace(msg.Text)
	if text == "" || utf8.RuneCountInString(text) > 4000 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "消息内容不能为空，且不超过 4000 字"})
		return
	}
	now := time.Now().Unix()
	if msg.EventId != "" && !model.ClaimXjAgentInboundEvent(ch.Id, msg.EventId, now) {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"duplicate": true}})
		return
	}
	task, err := xjAgentCreateInboundTask(ch, text)
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": err.Error()})
		return
	}
	if msg.EventId != "" {
		model.SetXjAgentInboundEventTask(msg.EventId, task.Id)
	}
	model.TouchXjAgentInboundChannel(ch.Id, now)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"task_id": task.Id, "status": task.Status}})
}
