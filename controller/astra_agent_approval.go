package controller

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

// astraAgentPendingApproval 记录 guarded 模式下等待用户批准的单个工具调用。
// 持久化在任务表 pending_approval_json 中，审批通过后由 worker 从断点续跑执行。
type astraAgentPendingApproval struct {
	Kind             string   `json:"kind,omitempty"` // "" / approval 表示工具审批，question 表示 ask_user_question 待回答
	Question         string   `json:"question,omitempty"`
	Options          []string `json:"options,omitempty"`
	Answer           string   `json:"answer,omitempty"`
	Step             int      `json:"step"`
	Thought          string   `json:"thought"`
	Action           string   `json:"action"`
	Input            string   `json:"input"`
	Name             string   `json:"name,omitempty"`
	Content          string   `json:"content,omitempty"`
	PromptTokens     int      `json:"prompt_tokens,omitempty"`
	CompletionTokens int      `json:"completion_tokens,omitempty"`
	CachedTokens     int      `json:"cached_tokens,omitempty"`
	DurationMs       int64    `json:"duration_ms,omitempty"`
	RequestedAt      int64    `json:"requested_at"`
	Decision         string   `json:"decision,omitempty"` // "" pending / approved / denied
}

func astraAgentPendingApprovalFromTask(t *model.AstraAgentTask) *astraAgentPendingApproval {
	if t == nil || strings.TrimSpace(t.PendingApprovalJson) == "" {
		return nil
	}
	var p astraAgentPendingApproval
	if err := json.Unmarshal([]byte(t.PendingApprovalJson), &p); err != nil {
		return nil
	}
	if strings.TrimSpace(p.Action) == "" {
		return nil
	}
	return &p
}

// astraAgentTaskGrantedTools 返回本任务内用户已选择“始终允许”的工具名列表。
func astraAgentTaskGrantedTools(t *model.AstraAgentTask) []string {
	if t == nil || strings.TrimSpace(t.GrantedToolsJson) == "" {
		return []string{}
	}
	var raw []string
	if err := json.Unmarshal([]byte(t.GrantedToolsJson), &raw); err != nil {
		return []string{}
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		key := strings.ToLower(strings.TrimSpace(item))
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	return out
}

func astraAgentTaskToolGranted(t *model.AstraAgentTask, tool string) bool {
	key := strings.ToLower(strings.TrimSpace(tool))
	if key == "" {
		return false
	}
	for _, item := range astraAgentTaskGrantedTools(t) {
		if item == key {
			return true
		}
	}
	return false
}

// astraAgentCommandGrantScope 为 run_command 生成“仅记住这条命令”的授权键。
// run_command 不能像普通工具那样按名称整类放行：否则用户批准一次命令后，后续任意命令都可绕过审批。
func astraAgentCommandGrantScope(inputStr string) string {
	args, raw := astraAgentWorkspaceArgs(inputStr)
	cmd := strings.TrimSpace(astraAgentArgString(args, raw, "command"))
	if cmd == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(cmd))
	return "run_command:" + hex.EncodeToString(sum[:8])
}

// astraAgentTaskToolGrantedForCall 判断本次工具调用是否已被“记住允许”。
// 普通工具按名称放行；run_command 只认命令级授权（兼容历史数据时不承认旧版整类 run_command 授权）。
func astraAgentTaskToolGrantedForCall(t *model.AstraAgentTask, tool, inputStr string) bool {
	tool = strings.ToLower(strings.TrimSpace(tool))
	if tool == "run_command" {
		scope := astraAgentCommandGrantScope(inputStr)
		return scope != "" && astraAgentTaskToolGranted(t, scope)
	}
	return astraAgentTaskToolGranted(t, tool)
}

func astraAgentAppendGrantedTool(t *model.AstraAgentTask, tool string) []string {
	key := strings.ToLower(strings.TrimSpace(tool))
	list := astraAgentTaskGrantedTools(t)
	if key != "" {
		found := false
		for _, item := range list {
			if item == key {
				found = true
				break
			}
		}
		if !found {
			list = append(list, key)
		}
	}
	return list
}

func astraAgentPendingApprovalDTO(p *astraAgentPendingApproval) map[string]any {
	if p == nil {
		return nil
	}
	kind := strings.TrimSpace(p.Kind)
	if kind == "" {
		kind = "approval"
	}
	dto := map[string]any{
		"kind":         kind,
		"step":         p.Step,
		"thought":      p.Thought,
		"action":       p.Action,
		"input":        astraTruncate(p.Input, 4000),
		"name":         p.Name,
		"requested_at": p.RequestedAt,
	}
	if kind == "question" {
		dto["question"] = p.Question
		dto["options"] = p.Options
	}
	return dto
}

// AstraAgentApproval 对 waiting_approval 任务给出批准/拒绝决定；批准或拒绝都会重新入队，
// worker 续跑后按决定执行工具或把拒绝原因反馈给模型。
func AstraAgentApproval(c *gin.Context) {
	userId := c.GetInt("id")
	if userId == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "任务编号无效"})
		return
	}
	var req struct {
		Decision string `json:"decision"`
		// Remember / Scope=task 表示批准并在本任务后续自动放行同类工具，不再逐次询问。
		Remember bool   `json:"remember"`
		Scope    string `json:"scope"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求格式错误"})
		return
	}
	decision := strings.ToLower(strings.TrimSpace(req.Decision))
	switch decision {
	case "approve", "approved", "allow", "yes":
		decision = "approved"
	case "deny", "denied", "reject", "no":
		decision = "denied"
	default:
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "decision 只能是 approve 或 deny"})
		return
	}
	t, err := model.GetAstraAgentTask(id, userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取任务失败"})
		return
	}
	if t == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	if !astraAgentCanWriteTask(t, userId) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只读成员不能审批任务"})
		return
	}
	if t.Status != "waiting_approval" {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务当前不在等待审批状态"})
		return
	}
	p := astraAgentPendingApprovalFromTask(t)
	if p == nil {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务没有待审批的调用"})
		return
	}
	p.Decision = decision
	raw, _ := json.Marshal(p)
	now := common.GetTimestamp()
	fields := map[string]any{
		"status":                "queued",
		"pending_approval_json": string(raw),
		"error":                 "",
		"worker_id":             "",
		"lease_until":           0,
		"last_progress_at":      now,
		"updated_at":            now,
	}
	scope := strings.ToLower(strings.TrimSpace(req.Scope))
	if decision == "approved" && (req.Remember || scope == "task" || scope == "always") {
		grantKey := p.Action
		if strings.ToLower(strings.TrimSpace(p.Action)) == "run_command" {
			grantKey = astraAgentCommandGrantScope(p.Input)
		}
		if grantKey != "" {
			granted := astraAgentAppendGrantedTool(t, grantKey)
			if gb, e := json.Marshal(granted); e == nil {
				fields["granted_tools_json"] = string(gb)
			}
		}
	}
	ok, err := model.UpdateAstraAgentTaskIfStatusAny(id, []string{"waiting_approval"}, fields)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存审批结果失败，请稍后重试"})
		return
	}
	if !ok {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务状态已变化，请刷新后重试"})
		return
	}
	astraAgentEventPublish(id)
	astraAgentAuditTaskAction(c, t, "task.approval", decision+" "+p.Action)
	fresh, _ := model.GetAstraAgentTask(id, userId)
	if fresh != nil {
		t = fresh
	} else {
		t.Status = "queued"
		t.PendingApprovalJson = string(raw)
		t.UpdatedAt = now
	}
	msg := map[string]string{"approved": "已批准，任务继续执行", "denied": "已拒绝，模型将调整方案"}[decision]
	if decision == "approved" && req.Remember {
		if strings.ToLower(strings.TrimSpace(p.Action)) == "run_command" {
			msg = "已批准；本任务后续相同命令不再逐次询问，其他命令仍需审批"
		} else {
			msg = "已批准，本任务后续使用 " + p.Action + " 将不再逐次询问"
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": msg, "data": astraTaskDTO(t, true)})
}

type astraAgentNotifyChannel struct {
	Type   string `json:"type"`
	URL    string `json:"url"`
	Secret string `json:"secret,omitempty"`
}

func astraAgentApprovalNotifyChannels() []astraAgentNotifyChannel {
	out := make([]astraAgentNotifyChannel, 0, 8)
	index := map[string]int{}
	add := func(ch astraAgentNotifyChannel) {
		ch.Type = strings.ToLower(strings.TrimSpace(ch.Type))
		ch.URL = strings.TrimSpace(ch.URL)
		if ch.Type == "" {
			ch.Type = "webhook"
		}
		if ch.URL == "" || ch.Type == "" {
			return
		}
		if ch.Type == "email" {
			normalized, ok := astraAgentNormalizeEmailList(ch.URL)
			if !ok {
				return
			}
			ch.URL = normalized
		} else {
			u, err := url.Parse(ch.URL)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return
			}
		}
		key := ch.Type + "|" + ch.URL
		if i, exists := index[key]; exists {
			if strings.TrimSpace(ch.Secret) != "" {
				out[i].Secret = ch.Secret
			}
			return
		}
		index[key] = len(out)
		out = append(out, ch)
	}
	if raw := strings.TrimSpace(common.AgentEnv("ASTRA_AGENT_NOTIFY_CHANNELS")); raw != "" {
		var channels []astraAgentNotifyChannel
		if json.Unmarshal([]byte(raw), &channels) == nil {
			for _, ch := range channels {
				if ch.Type == "" {
					ch.Type = "webhook"
				}
				add(ch)
			}
		} else {
			common.SysError("astra agent notify channels config is not valid JSON")
		}
	}
	legacy := strings.TrimSpace(common.AgentEnv("ASTRA_AGENT_APPROVAL_WEBHOOK"))
	if legacy != "" {
		for _, item := range strings.FieldsFunc(legacy, func(r rune) bool {
			return r == ',' || r == '\n' || r == ';' || r == ' '
		}) {
			add(astraAgentNotifyChannel{Type: "webhook", URL: item, Secret: strings.TrimSpace(common.AgentEnv("ASTRA_AGENT_APPROVAL_WEBHOOK_SECRET"))})
		}
	}
	if rows, err := model.ListAstraAgentNotifyChannels(); err == nil {
		for _, row := range rows {
			if row == nil || !row.Enabled {
				continue
			}
			add(astraAgentNotifyChannel{Type: row.Type, URL: row.URL, Secret: row.Secret})
		}
	}
	return out
}

func astraAgentApprovalNotifyText(task *model.AstraAgentTask, pa *astraAgentPendingApproval, link string) string {
	title := strings.TrimSpace(task.Title)
	if title == "" {
		title = fmt.Sprintf("任务 #%d", task.Id)
	}
	action := ""
	input := ""
	if pa != nil {
		action = strings.TrimSpace(pa.Action)
		if action == "" {
			action = strings.TrimSpace(pa.Name)
		}
		input = astraTruncate(strings.TrimSpace(pa.Input), 300)
	}
	var b strings.Builder
	b.WriteString("**Agent 等待审批**\n")
	b.WriteString("任务：" + title + "\n")
	if task.Model != "" {
		b.WriteString("模型：" + task.Model + "\n")
	}
	if action != "" {
		b.WriteString("操作：" + action + "\n")
	}
	if input != "" {
		b.WriteString("参数：" + input + "\n")
	}
	if link != "" {
		b.WriteString("处理：" + link)
	}
	return b.String()
}

func astraAgentFeishuSign(timestamp, secret string) string {
	key := timestamp + "\n" + secret
	mac := hmac.New(sha256.New, []byte(key))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func astraAgentDingTalkSign(timestamp, secret string) string {
	key := secret
	stringToSign := timestamp + "\n" + secret
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(stringToSign))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func astraAgentBuildNotifyRequest(ch astraAgentNotifyChannel, payload map[string]any, task *model.AstraAgentTask, pa *astraAgentPendingApproval, link string) ([]byte, string, error) {
	text := astraAgentApprovalNotifyText(task, pa, link)
	title := "Agent 等待审批"
	if task != nil && strings.TrimSpace(task.Title) != "" {
		title = "Agent 等待审批 · " + astraTruncate(strings.TrimSpace(task.Title), 60)
	}
	switch ch.Type {
	case "feishu", "lark":
		card := map[string]any{
			"msg_type": "interactive",
			"card": map[string]any{
				"config": map[string]any{"wide_screen_mode": true},
				"header": map[string]any{
					"template": "orange",
					"title":    map[string]any{"tag": "plain_text", "content": title},
				},
				"elements": []any{
					map[string]any{
						"tag":  "div",
						"text": map[string]any{"tag": "lark_md", "content": text},
					},
					map[string]any{
						"tag": "action",
						"actions": []any{
							map[string]any{
								"tag":  "button",
								"type": "primary",
								"text": map[string]any{"tag": "plain_text", "content": "打开任务"},
								"url":  link,
							},
						},
					},
				},
			},
		}
		if ch.Secret != "" {
			ts := strconv.FormatInt(time.Now().Unix(), 10)
			card["timestamp"] = ts
			card["sign"] = astraAgentFeishuSign(ts, ch.Secret)
		}
		raw, err := json.Marshal(card)
		return raw, ch.URL, err
	case "wecom", "wechat_work", "qywx":
		body := map[string]any{
			"msgtype":  "markdown",
			"markdown": map[string]any{"content": text},
		}
		raw, err := json.Marshal(body)
		return raw, ch.URL, err
	case "dingtalk", "ding":
		targetURL := ch.URL
		if ch.Secret != "" {
			ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
			sign := astraAgentDingTalkSign(ts, ch.Secret)
			u, err := url.Parse(targetURL)
			if err != nil {
				return nil, "", err
			}
			q := u.Query()
			q.Set("timestamp", ts)
			q.Set("sign", sign)
			u.RawQuery = q.Encode()
			targetURL = u.String()
		}
		body := map[string]any{
			"msgtype":  "markdown",
			"markdown": map[string]any{"title": title, "text": text},
		}
		raw, err := json.Marshal(body)
		return raw, targetURL, err
	default:
		raw, err := json.Marshal(payload)
		return raw, ch.URL, err
	}
}

func astraAgentSendNotifyChannel(ctx context.Context, ch astraAgentNotifyChannel, payload map[string]any, task *model.AstraAgentTask, pa *astraAgentPendingApproval, link string) error {
	if ch.Type == "email" {
		subject := "Agent 等待审批"
		if task != nil && strings.TrimSpace(task.Title) != "" {
			subject = "Agent 等待审批 · " + astraAgentTruncateRunes(strings.TrimSpace(task.Title), 60)
		}
		return astraAgentSendEmailChannel(ctx, ch.URL, subject, astraAgentApprovalNotifyText(task, pa, link))
	}
	body, targetURL, err := astraAgentBuildNotifyRequest(ch, payload, task, pa, link)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "astra-agent-approval/0.0.190")
	if ch.Type == "webhook" && strings.TrimSpace(ch.Secret) != "" {
		req.Header.Set("X-Astra-Webhook-Secret", ch.Secret)
	}
	resp, err := (&http.Client{Timeout: 8 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("通知通道 HTTP %d", resp.StatusCode)
	}
	return nil
}

// astraAgentNotifyApprovalWebhook 在 guarded 模式挂起审批时通知所有已配置通道。
func astraAgentNotifyApprovalWebhook(taskId, userId int, task *model.AstraAgentTask, pa *astraAgentPendingApproval) {
	if task == nil {
		return
	}
	channels := astraAgentApprovalNotifyChannels()
	if len(channels) == 0 {
		return
	}
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("ASTRA_PUBLIC_BASE_URL")), "/")
	if base == "" {
		base = "https://astra.badhope.top"
	}
	link := base + "/agent"
	payload := map[string]any{
		"type":             "agent_waiting_approval",
		"task_id":          taskId,
		"user_id":          userId,
		"title":            task.Title,
		"model":            task.Model,
		"group":            task.Group,
		"status":           "waiting_approval",
		"pending_approval": astraAgentPendingApprovalDTO(pa),
		"link":             link,
		"at":               time.Now().Unix(),
	}
	var wg sync.WaitGroup
	for _, ch := range channels {
		ch := ch
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			if err := astraAgentSendNotifyChannel(ctx, ch, payload, task, pa, link); err != nil {
				common.SysError("astra agent approval notify " + ch.Type + " error: " + err.Error())
			}
		}()
	}
	wg.Wait()
}
