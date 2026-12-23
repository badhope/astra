package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

type xjAgentMCPIdentity struct {
	UserId       int
	ProjectId    int
	CI           bool
	Credential   string // ci / session / pat
	Scopes       []string
	Model        string
	Group        string
	Mode         string
	MaxCostQuota int64
}

// xjAgentMCPToolScope 返回 MCP 工具所需的最小个人访问令牌权限。
// CI 令牌和登录会话令牌由项目绑定/会话本身授权；带权限的个人访问令牌必须显式勾选对应 Agent 权限。
func xjAgentMCPToolScope(name string) string {
	switch name {
	case "xj_get_task", "xj_list_tasks", "xj_list_projects":
		return "agent:read"
	case "xj_run_task", "xj_stop_task":
		return "agent:write"
	default:
		return ""
	}
}

func (id *xjAgentMCPIdentity) xjMCPAllowsTool(name string) bool {
	if id == nil {
		return false
	}
	if id.CI || id.Credential == "session" {
		return xjAgentMCPToolScope(name) != ""
	}
	required := xjAgentMCPToolScope(name)
	if required == "" {
		return false
	}
	for _, scope := range id.Scopes {
		if scope == required {
			return true
		}
	}
	return false
}

func xjAgentMCPAuth(c *gin.Context) (*xjAgentMCPIdentity, string) {
	raw := xjAgentExtractToken(c)
	if raw == "" {
		return nil, "缺少 Authorization: Bearer 令牌"
	}
	if strings.HasPrefix(raw, xjAgentCITokenPrefix) {
		row, user, msg := xjAgentLookupCIToken(raw)
		if msg != "" {
			return nil, msg
		}
		now := common.GetTimestamp()
		if now-row.LastUsedAt >= 60 {
			model.TouchXjAgentCIToken(row.Id, now)
		}
		return &xjAgentMCPIdentity{
			UserId: user.Id, ProjectId: row.ProjectId, CI: true, Credential: "ci",
			Model: row.Model, Group: row.Group, Mode: row.PermissionMode, MaxCostQuota: row.MaxCostQuota,
		}, ""
	}
	identity, internal, err := service.ParseDashboardAccessToken(raw)
	if internal {
		if err != nil {
			return nil, "登录令牌无效或已过期"
		}
		_, user, verr := service.ValidateLoginSession(identity)
		if verr != nil || user == nil {
			return nil, "登录会话无效或已过期，请重新登录"
		}
		return &xjAgentMCPIdentity{UserId: user.Id, Credential: "session"}, ""
	}
	// 新版带权限的个人访问令牌（nap_ 开头）：按勾选的 Agent 查看/执行权限逐工具校验。
	if strings.HasPrefix(raw, model.AccessTokenPrefix) {
		now := common.GetTimestamp()
		token, terr := model.FindUserAccessTokenByHash(model.AccessTokenFingerprint(raw))
		if terr != nil || token == nil {
			return nil, "个人访问令牌无效或已过期"
		}
		if token.Expired(now) {
			return nil, "个人访问令牌已过期，请重新创建"
		}
		user, uerr := model.GetUserById(token.UserId, true)
		if uerr != nil || user == nil || user.Status != 1 {
			return nil, "令牌所属账号不存在或已被停用"
		}
		if now-token.LastUsedAt >= 60 {
			_ = model.TouchUserAccessToken(token.Id, c.ClientIP(), now)
		}
		return &xjAgentMCPIdentity{UserId: user.Id, Credential: "pat", Scopes: token.GetScopes()}, ""
	}
	// 旧版个人访问令牌没有可选权限范围，不再允许用于 MCP；请改用带 Agent 权限的新版个人访问令牌或项目 CI 令牌。
	return nil, "令牌无效：请使用 CI 令牌（xjci_ 开头）、带 Agent 权限的个人访问令牌或登录令牌；旧版个人访问令牌已停用"
}

type xjAgentMCPRequest struct {
	Jsonrpc string          `json:"jsonrpc"`
	Id      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type xjAgentMCPError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type xjAgentMCPResponse struct {
	Jsonrpc string           `json:"jsonrpc"`
	Id      json.RawMessage  `json:"id,omitempty"`
	Result  any              `json:"result,omitempty"`
	Error   *xjAgentMCPError `json:"error,omitempty"`
}

func xjAgentMCPToolDefs() []gin.H {
	return xjAgentMCPToolDefsFor(nil)
}

func xjAgentMCPToolDefsFor(id *xjAgentMCPIdentity) []gin.H {
	modeEnum := []string{"plan", "edit", "build", "guarded", "yolo"}
	all := []gin.H{
		{
			"name":        "xj_run_task",
			"description": "在Astra Agent 的项目工作区里创建一个编程任务并等待结果。默认等待最多 45 秒，超时会返回 task_id，可再用 xj_get_task 轮询。如果使用 CI 令牌，创建任务时绑定项目、模型、权限模式和金额上限均以令牌设置为准。",
			"inputSchema": gin.H{
				"type": "object",
				"properties": gin.H{
					"prompt":          gin.H{"type": "string", "description": "任务描述（中文即可，最多 4000 字）"},
					"project_id":      gin.H{"type": "integer", "description": "项目工作区 ID；使用 CI 令牌时固定为令牌绑定项目"},
					"branch":          gin.H{"type": "string", "description": "可选：在项目的独立分支工作树中执行（不同分支可并行，同分支串行；不传则使用默认分支）"},
					"permission_mode": gin.H{"type": "string", "enum": modeEnum, "description": "权限模式；CI 令牌以令牌设置为准"},
					"max_cost":        gin.H{"type": "number", "description": "单任务金额上限（人民币元，0.5-20）"},
					"wait_seconds":    gin.H{"type": "integer", "description": "等待任务完成的最长秒数，默认 45，最大 180；0 表示立即返回 task_id"},
					"model":           gin.H{"type": "string", "description": "模型名；使用 CI 令牌时以令牌设置为准"},
					"group":           gin.H{"type": "string", "description": "分组名；使用 CI 令牌时以令牌设置为准"},
					"title":           gin.H{"type": "string", "description": "任务标题（可选）"},
				},
				"required": []string{"prompt"},
			},
		},
		{
			"name":        "xj_get_task",
			"description": "查询Astra Agent 任务的状态、结果与最近步骤。",
			"inputSchema": gin.H{
				"type":       "object",
				"properties": gin.H{"task_id": gin.H{"type": "integer", "description": "任务 ID"}},
				"required":   []string{"task_id"},
			},
		},
		{
			"name":        "xj_list_tasks",
			"description": "列出当前用户（CI 令牌则为绑定项目）最近的Astra Agent 任务。",
			"inputSchema": gin.H{
				"type":       "object",
				"properties": gin.H{"limit": gin.H{"type": "integer", "description": "返回数量，默认 10，最大 30"}},
			},
		},
		{
			"name":        "xj_list_projects",
			"description": "列出可用的项目工作区；使用 CI 令牌时只返回令牌绑定的项目。",
			"inputSchema": gin.H{"type": "object", "properties": gin.H{}},
		},
		{
			"name":        "xj_stop_task",
			"description": "停止一个正在排队或运行的Astra Agent 任务。",
			"inputSchema": gin.H{
				"type":       "object",
				"properties": gin.H{"task_id": gin.H{"type": "integer", "description": "任务 ID"}},
				"required":   []string{"task_id"},
			},
		},
	}
	if id == nil {
		return all
	}
	out := make([]gin.H, 0, len(all))
	for _, tool := range all {
		name, _ := tool["name"].(string)
		if id.xjMCPAllowsTool(name) {
			out = append(out, tool)
		}
	}
	return out
}

func xjAgentMCPArgString(args map[string]any, key string) string {
	if v, ok := args[key]; ok {
		if s, ok := v.(string); ok {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func xjAgentMCPArgInt(args map[string]any, key string) (int, bool) {
	v, ok := args[key]
	if !ok || v == nil {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return int(n), true
	case int:
		return n, true
	case string:
		i, err := strconv.Atoi(strings.TrimSpace(n))
		if err == nil {
			return i, true
		}
	}
	return 0, false
}

func xjAgentMCPArgFloat(args map[string]any, key string) (float64, bool) {
	v, ok := args[key]
	if !ok || v == nil {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		if err == nil {
			return f, true
		}
	}
	return 0, false
}

func xjAgentMCPTextResult(text string, isError bool) gin.H {
	return gin.H{
		"content": []gin.H{{"type": "text", "text": text}},
		"isError": isError,
	}
}

func xjAgentMCPTaskSummary(t *model.XjAgentTask, withSteps bool) gin.H {
	if t == nil {
		return nil
	}
	h := gin.H{
		"task_id":         t.Id,
		"id":              t.Id,
		"title":           t.Title,
		"status":          t.Status,
		"result":          t.Result,
		"error":           t.Error,
		"project_id":      t.ProjectId,
		"model":           t.Model,
		"group":           t.Group,
		"permission_mode": xjAgentTaskPermissionMode(t),
		"step_count":      t.StepCount,
		"cost_cny":        math.Round(float64(t.CostQuota)/xjAgentQuotaPerCNY*10000) / 10000,
		"created_at":      t.CreatedAt,
		"started_at":      t.StartedAt,
		"finished_at":     t.FinishedAt,
	}
	if t.ProjectId > 0 {
		if p, _ := model.GetXjAgentProjectById(t.ProjectId); p != nil {
			h["project_name"] = p.Name
		}
	}
	if t.Status == "waiting_approval" {
		h["note"] = "任务正在等待用户在Astra Agent 网页端审批或回答问题，请前往网页处理。"
	}
	if withSteps {
		steps := []xjAgentStep{}
		if t.StepsJson != "" {
			_ = json.Unmarshal([]byte(t.StepsJson), &steps)
		}
		if len(steps) > 20 {
			steps = steps[len(steps)-20:]
		}
		out := make([]gin.H, 0, len(steps))
		for _, s := range steps {
			out = append(out, gin.H{
				"index":       s.Index,
				"action":      s.Action,
				"thought":     xjAgentTruncateRunes(s.Thought, 300),
				"input":       xjAgentTruncateRunes(s.Input, 300),
				"output":      xjAgentTruncateRunes(s.Output, 600),
				"duration_ms": s.DurationMs,
				"at":          s.At,
			})
		}
		h["steps"] = out
	}
	return h
}

func xjAgentMCPTaskVisible(id *xjAgentMCPIdentity, t *model.XjAgentTask) bool {
	if id == nil || t == nil {
		return false
	}
	if id.CI {
		if t.UserId != id.UserId {
			return false
		}
		if id.ProjectId > 0 && t.ProjectId != id.ProjectId {
			return false
		}
		return true
	}
	// 非 CI 登录令牌：GetXjAgentTask 已按个人或团队访问权限过滤。
	return true
}

func xjAgentMCPStopTask(id *xjAgentMCPIdentity, taskId int) (*model.XjAgentTask, error) {
	t, err := model.GetXjAgentTask(taskId, id.UserId)
	if err != nil || t == nil || !xjAgentMCPTaskVisible(id, t) {
		return nil, errors.New("任务不存在或无权访问")
	}
	if !xjAgentCanWriteTask(t, id.UserId) {
		return nil, errors.New("只读成员不能停止任务")
	}
	if t.Status != "queued" && t.Status != "running" && t.Status != "waiting_approval" {
		return t, nil
	}
	xjAgentCancelLocal(taskId)
	xjAgentCancelBackgroundSubtasks(taskId)
	cost := t.CostQuota
	if t.TokenId > 0 {
		used := int64(0)
		if tok, e := model.GetTokenById(t.TokenId); e == nil && tok != nil {
			used = int64(tok.UsedQuota)
		}
		if logged := model.SumConsumeQuotaByTokenId(t.TokenId); logged > used {
			used = logged
		}
		if used > cost {
			cost = used
		}
	}
	now := common.GetTimestamp()
	ok, uerr := model.UpdateXjAgentTaskIfActiveAny(taskId, map[string]any{
		"status": "stopped", "error": "已通过 MCP 停止", "cost_quota": cost,
		"finished_at": now, "updated_at": now, "worker_id": "", "lease_until": 0, "pending_approval_json": "",
	})
	if uerr != nil {
		return nil, errors.New("停止任务失败，请稍后重试")
	}
	if ok {
		if t.TokenId > 0 {
			if tok, e := model.GetTokenById(t.TokenId); e == nil && tok != nil {
				_ = tok.Delete()
			}
		}
		t.Status = "stopped"
		t.Error = "已通过 MCP 停止"
		t.CostQuota = cost
		t.FinishedAt = now
		t.PendingApprovalJson = ""
		xjAgentEventPublish(taskId)
		xjTraceEvent(taskId, "task_stopped", map[string]any{"by": "mcp", "step_count": t.StepCount}, 0)
		if p, _ := model.GetXjAgentProjectById(t.ProjectId); p != nil && p.TeamId > 0 {
			username, _ := xjAgentUserDisplayName(id.UserId)
			_ = model.CreateXjAgentTeamAudit(&model.XjAgentTeamAudit{
				TeamId: p.TeamId, UserId: id.UserId, Username: username,
				Action: "task.stop", ResourceType: "task", ResourceId: t.Id, Detail: "通过 MCP 停止任务", CreatedAt: common.GetTimestamp(),
			})
		}
		go xjAgentDispatchUserWebhooks(id.UserId, taskId, "task.stopped", nil)
	} else if fresh, e := model.GetXjAgentTask(taskId, id.UserId); e == nil && fresh != nil {
		t = fresh
	}
	return t, nil
}

func xjAgentRemoteMCPCallTool(id *xjAgentMCPIdentity, name string, args map[string]any) (gin.H, *xjAgentMCPError) {
	if args == nil {
		args = map[string]any{}
	}
	switch name {
	case "xj_run_task":
		prompt := xjAgentMCPArgString(args, "prompt")
		if prompt == "" {
			return xjAgentMCPTextResult("prompt 不能为空", true), nil
		}
		if len([]rune(prompt)) > 4000 {
			return xjAgentMCPTextResult("prompt 不能超过 4000 字", true), nil
		}
		projectId := id.ProjectId
		if argPid, ok := xjAgentMCPArgInt(args, "project_id"); ok && argPid > 0 {
			if id.CI && id.ProjectId > 0 && argPid != id.ProjectId {
				return xjAgentMCPTextResult(fmt.Sprintf("该 CI 令牌仅绑定项目 #%d，不能操作其他项目", id.ProjectId), true), nil
			}
			if !id.CI {
				projectId = argPid
			}
		}
		mode := id.Mode
		if !id.CI {
			mode = xjAgentMCPArgString(args, "permission_mode")
			if mode == "" {
				mode = "build"
			}
		}
		normMode, modeOK := xjAgentNormalizePermissionMode(mode)
		if !modeOK {
			return xjAgentMCPTextResult("permission_mode 无效，可选 plan / edit / build / guarded / yolo", true), nil
		}
		modelName := id.Model
		group := id.Group
		if !id.CI {
			modelName = xjAgentMCPArgString(args, "model")
			group = xjAgentMCPArgString(args, "group")
		}
		capQuota := id.MaxCostQuota
		if reqCost, ok := xjAgentMCPArgFloat(args, "max_cost"); ok && reqCost > 0 {
			if reqCost < 0.5 || reqCost > xjAgentMaxCostCNY {
				return xjAgentMCPTextResult("max_cost 需在 0.5 到 20 元之间", true), nil
			}
			reqQuota := int64(math.Ceil(reqCost * xjAgentQuotaPerCNY))
			if capQuota > 0 && reqQuota > capQuota {
				return xjAgentMCPTextResult(fmt.Sprintf("max_cost 超过令牌允许上限 ¥%.2f", float64(capQuota)/xjAgentQuotaPerCNY), true), nil
			}
			capQuota = reqQuota
		}
		title := xjAgentMCPArgString(args, "title")
		if title == "" {
			title = "MCP: " + prompt
		}
		branch := xjAgentMCPArgString(args, "branch")
		task, err := xjAgentCreateAutomationTask(xjAgentAutoTaskSpec{
			UserId: id.UserId, ProjectId: projectId, Branch: branch, Title: title, Prompt: prompt,
			Model: modelName, Group: group, PermissionMode: normMode, MaxCostQuotaCap: capQuota,
			QueueWeight: xjAgentQueueWeightMCP,
		})
		if err != nil {
			return xjAgentMCPTextResult(err.Error(), true), nil
		}
		waitSeconds, hasWait := xjAgentMCPArgInt(args, "wait_seconds")
		if !hasWait {
			waitSeconds = 45
		}
		if waitSeconds < 0 {
			waitSeconds = 0
		}
		if waitSeconds > 180 {
			waitSeconds = 180
		}
		deadline := time.Now().Add(time.Duration(waitSeconds) * time.Second)
		cur := task
		for waitSeconds > 0 && time.Now().Before(deadline) {
			if cur.Status == "done" || cur.Status == "failed" || cur.Status == "stopped" || cur.Status == "waiting_approval" {
				break
			}
			time.Sleep(time.Second)
			if fresh, e := model.GetXjAgentTask(task.Id, id.UserId); e == nil && fresh != nil {
				cur = fresh
			}
		}
		summary := xjAgentMCPTaskSummary(cur, true)
		built, _ := json.MarshalIndent(summary, "", "  ")
		return xjAgentMCPTextResult(string(built), false), nil
	case "xj_get_task":
		taskId, ok := xjAgentMCPArgInt(args, "task_id")
		if !ok || taskId <= 0 {
			return xjAgentMCPTextResult("task_id 必须是正整数", true), nil
		}
		t, err := model.GetXjAgentTask(taskId, id.UserId)
		if err != nil || t == nil || !xjAgentMCPTaskVisible(id, t) {
			return xjAgentMCPTextResult("任务不存在或无权访问", true), nil
		}
		built, _ := json.MarshalIndent(xjAgentMCPTaskSummary(t, true), "", "  ")
		return xjAgentMCPTextResult(string(built), false), nil
	case "xj_list_tasks":
		limit, ok := xjAgentMCPArgInt(args, "limit")
		if !ok || limit <= 0 {
			limit = 10
		}
		if limit > 30 {
			limit = 30
		}
		list, err := model.ListXjAgentTasksAccessible(id.UserId, limit)
		if err != nil {
			return xjAgentMCPTextResult("读取任务列表失败", true), nil
		}
		items := make([]gin.H, 0, len(list))
		for _, t := range list {
			if xjAgentMCPTaskVisible(id, t) {
				items = append(items, xjAgentMCPTaskSummary(t, false))
			}
			if len(items) >= limit {
				break
			}
		}
		built, _ := json.MarshalIndent(gin.H{"tasks": items}, "", "  ")
		return xjAgentMCPTextResult(string(built), false), nil
	case "xj_list_projects":
		if id.CI && id.ProjectId > 0 {
			p, _ := model.GetXjAgentProjectById(id.ProjectId)
			items := []gin.H{}
			if p != nil {
				items = append(items, gin.H{
					"id": p.Id, "name": p.Name, "repo_url": p.RepoUrl, "updated_at": p.UpdatedAt,
					"workspace_alive": xjAgentProjectWorkspaceAlive(p),
				})
			}
			built, _ := json.MarshalIndent(gin.H{"projects": items}, "", "  ")
			return xjAgentMCPTextResult(string(built), false), nil
		}
		list, _, err := model.ListXjAgentProjectsAccessible(id.UserId)
		if err != nil {
			return xjAgentMCPTextResult("读取项目列表失败", true), nil
		}
		items := make([]gin.H, 0, len(list))
		for _, p := range list {
			items = append(items, gin.H{
				"id": p.Id, "name": p.Name, "repo_url": p.RepoUrl, "updated_at": p.UpdatedAt,
				"workspace_alive": xjAgentProjectWorkspaceAlive(p),
			})
		}
		built, _ := json.MarshalIndent(gin.H{"projects": items}, "", "  ")
		return xjAgentMCPTextResult(string(built), false), nil
	case "xj_stop_task":
		taskId, ok := xjAgentMCPArgInt(args, "task_id")
		if !ok || taskId <= 0 {
			return xjAgentMCPTextResult("task_id 必须是正整数", true), nil
		}
		t, err := xjAgentMCPStopTask(id, taskId)
		if err != nil {
			return xjAgentMCPTextResult(err.Error(), true), nil
		}
		built, _ := json.MarshalIndent(xjAgentMCPTaskSummary(t, false), "", "  ")
		return xjAgentMCPTextResult(string(built), false), nil
	default:
		return gin.H{}, &xjAgentMCPError{Code: -32602, Message: "未知工具：" + name}
	}
}

func xjAgentMCPHandleOne(id *xjAgentMCPIdentity, raw []byte) (*xjAgentMCPResponse, bool) {
	var req xjAgentMCPRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return &xjAgentMCPResponse{Jsonrpc: "2.0", Id: json.RawMessage("null"), Error: &xjAgentMCPError{Code: -32700, Message: "JSON 解析失败"}}, false
	}
	hasId := len(req.Id) > 0
	if req.Jsonrpc != "2.0" {
		if !hasId {
			return nil, true
		}
		return &xjAgentMCPResponse{Jsonrpc: "2.0", Id: req.Id, Error: &xjAgentMCPError{Code: -32600, Message: "jsonrpc 必须为 2.0"}}, false
	}
	if strings.HasPrefix(req.Method, "notifications/") {
		if !hasId {
			return nil, true
		}
		return &xjAgentMCPResponse{Jsonrpc: "2.0", Id: req.Id, Result: gin.H{}}, false
	}
	if !hasId {
		// 没有 id 的请求按 JSON-RPC 通知处理，但不支持需要响应的方法。
		return nil, true
	}
	resp := &xjAgentMCPResponse{Jsonrpc: "2.0", Id: req.Id}
	switch req.Method {
	case "initialize":
		protocol := "2025-03-26"
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &params)
		}
		if strings.TrimSpace(params.ProtocolVersion) != "" {
			protocol = strings.TrimSpace(params.ProtocolVersion)
		}
		resp.Result = gin.H{
			"protocolVersion": protocol,
			"capabilities":    gin.H{"tools": gin.H{"listChanged": false}},
			"serverInfo":      gin.H{"name": "xingji-agent", "version": common.Version},
			"instructions":    "Astra Agent 远程 MCP：可创建编程任务（xj_run_task）、查询任务（xj_get_task）、列任务/项目、停止任务。任务运行在Astra Agent 服务器端的工作区；默认等待 45 秒，超时可轮询 xj_get_task。",
		}
	case "ping":
		resp.Result = gin.H{}
	case "prompts/list":
		resp.Result = gin.H{"prompts": []any{}}
	case "resources/list":
		resp.Result = gin.H{"resources": []any{}}
	case "tools/list":
		resp.Result = gin.H{"tools": xjAgentMCPToolDefsFor(id)}
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			resp.Error = &xjAgentMCPError{Code: -32602, Message: "params 无效"}
			break
		}
		args := map[string]any{}
		if len(params.Arguments) > 0 {
			_ = json.Unmarshal(params.Arguments, &args)
		}
		if !id.xjMCPAllowsTool(params.Name) {
			resp.Error = &xjAgentMCPError{Code: -32003, Message: "当前令牌没有该 MCP 工具的权限：" + params.Name + "（请检查个人访问令牌的 Agent 查看/执行权限或使用项目 CI 令牌）"}
			break
		}
		result, rpcErr := xjAgentRemoteMCPCallTool(id, params.Name, args)
		if rpcErr != nil {
			resp.Error = rpcErr
		} else {
			resp.Result = result
		}
	default:
		resp.Error = &xjAgentMCPError{Code: -32601, Message: "Method not found: " + req.Method}
	}
	return resp, false
}

// XjAgentMCP 是远程 Streamable HTTP MCP Server（无状态 JSON-RPC 2.0）。
func XjAgentMCP(c *gin.Context) {
	identity, msg := xjAgentMCPAuth(c)
	if msg != "" {
		c.JSON(http.StatusUnauthorized, gin.H{"jsonrpc": "2.0", "id": nil, "error": gin.H{"code": -32001, "message": msg}})
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, xjAgentMaxRequestBytes))
	if err != nil {
		c.JSON(http.StatusBadRequest, xjAgentMCPResponse{Jsonrpc: "2.0", Id: json.RawMessage("null"), Error: &xjAgentMCPError{Code: -32700, Message: "读取请求失败"}})
		return
	}
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		c.JSON(http.StatusOK, xjAgentMCPResponse{Jsonrpc: "2.0", Id: json.RawMessage("null"), Error: &xjAgentMCPError{Code: -32600, Message: "请求不能为空"}})
		return
	}
	c.Header("MCP-Protocol-Version", "2025-03-26")
	if strings.HasPrefix(trimmed, "[") {
		var batch []json.RawMessage
		if err := json.Unmarshal(body, &batch); err != nil {
			c.JSON(http.StatusOK, xjAgentMCPResponse{Jsonrpc: "2.0", Id: json.RawMessage("null"), Error: &xjAgentMCPError{Code: -32700, Message: "JSON 解析失败"}})
			return
		}
		out := make([]*xjAgentMCPResponse, 0, len(batch))
		for _, item := range batch {
			if resp, _ := xjAgentMCPHandleOne(identity, item); resp != nil {
				out = append(out, resp)
			}
		}
		if len(out) == 0 {
			c.Status(http.StatusAccepted)
			return
		}
		c.JSON(http.StatusOK, out)
		return
	}
	resp, notification := xjAgentMCPHandleOne(identity, body)
	if notification || resp == nil {
		c.Status(http.StatusAccepted)
		return
	}
	c.JSON(http.StatusOK, resp)
}
