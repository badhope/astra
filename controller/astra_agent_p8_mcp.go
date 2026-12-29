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

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/badhope/astra/service"
	"github.com/gin-gonic/gin"
)

type astraAgentMCPIdentity struct {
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

// astraAgentMCPToolScope 返回 MCP 工具所需的最小个人访问令牌权限。
// CI 令牌和登录会话令牌由项目绑定/会话本身授权；带权限的个人访问令牌必须显式勾选对应 Agent 权限。
func astraAgentMCPToolScope(name string) string {
	switch name {
	case "astra_get_task", "astra_list_tasks", "astra_list_projects":
		return "agent:read"
	case "astra_run_task", "astra_stop_task":
		return "agent:write"
	default:
		return ""
	}
}

func (id *astraAgentMCPIdentity) astraMCPAllowsTool(name string) bool {
	if id == nil {
		return false
	}
	if id.CI || id.Credential == "session" {
		return astraAgentMCPToolScope(name) != ""
	}
	required := astraAgentMCPToolScope(name)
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

func astraAgentMCPAuth(c *gin.Context) (*astraAgentMCPIdentity, string) {
	raw := astraAgentExtractToken(c)
	if raw == "" {
		return nil, "缺少 Authorization: Bearer 令牌"
	}
	if astraAgentIsCIToken(raw) {
		row, user, msg := astraAgentLookupCIToken(raw)
		if msg != "" {
			return nil, msg
		}
		now := common.GetTimestamp()
		if now-row.LastUsedAt >= 60 {
			model.TouchAstraAgentCIToken(row.Id, now)
		}
		return &astraAgentMCPIdentity{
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
		return &astraAgentMCPIdentity{UserId: user.Id, Credential: "session"}, ""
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
		return &astraAgentMCPIdentity{UserId: user.Id, Credential: "pat", Scopes: token.GetScopes()}, ""
	}
	// 旧版个人访问令牌没有可选权限范围，不再允许用于 MCP；请改用带 Agent 权限的新版个人访问令牌或项目 CI 令牌。
	return nil, "令牌无效：请使用 CI 令牌（astraci_ 开头）、带 Agent 权限的个人访问令牌或登录令牌；旧版个人访问令牌已停用"
}

type astraAgentMCPRequest struct {
	Jsonrpc string          `json:"jsonrpc"`
	Id      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type astraAgentMCPError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type astraAgentMCPResponse struct {
	Jsonrpc string              `json:"jsonrpc"`
	Id      json.RawMessage     `json:"id,omitempty"`
	Result  any                 `json:"result,omitempty"`
	Error   *astraAgentMCPError `json:"error,omitempty"`
}

func astraAgentMCPToolDefs() []gin.H {
	return astraAgentMCPToolDefsFor(nil)
}

func astraAgentMCPToolDefsFor(id *astraAgentMCPIdentity) []gin.H {
	modeEnum := []string{"plan", "edit", "build", "guarded", "yolo"}
	all := []gin.H{
		{
			"name":        "astra_run_task",
			"description": "在Astra Agent 的项目工作区里创建一个编程任务并等待结果。默认等待最多 45 秒，超时会返回 task_id，可再用 astra_get_task 轮询。如果使用 CI 令牌，创建任务时绑定项目、模型、权限模式和金额上限均以令牌设置为准。",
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
			"name":        "astra_get_task",
			"description": "查询Astra Agent 任务的状态、结果与最近步骤。",
			"inputSchema": gin.H{
				"type":       "object",
				"properties": gin.H{"task_id": gin.H{"type": "integer", "description": "任务 ID"}},
				"required":   []string{"task_id"},
			},
		},
		{
			"name":        "astra_list_tasks",
			"description": "列出当前用户（CI 令牌则为绑定项目）最近的Astra Agent 任务。",
			"inputSchema": gin.H{
				"type":       "object",
				"properties": gin.H{"limit": gin.H{"type": "integer", "description": "返回数量，默认 10，最大 30"}},
			},
		},
		{
			"name":        "astra_list_projects",
			"description": "列出可用的项目工作区；使用 CI 令牌时只返回令牌绑定的项目。",
			"inputSchema": gin.H{"type": "object", "properties": gin.H{}},
		},
		{
			"name":        "astra_stop_task",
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
		if id.astraMCPAllowsTool(name) {
			out = append(out, tool)
		}
	}
	return out
}

func astraAgentMCPArgString(args map[string]any, key string) string {
	if v, ok := args[key]; ok {
		if s, ok := v.(string); ok {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func astraAgentMCPArgInt(args map[string]any, key string) (int, bool) {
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

func astraAgentMCPArgFloat(args map[string]any, key string) (float64, bool) {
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

func astraAgentMCPTextResult(text string, isError bool) gin.H {
	return gin.H{
		"content": []gin.H{{"type": "text", "text": text}},
		"isError": isError,
	}
}

func astraAgentMCPTaskSummary(t *model.AstraAgentTask, withSteps bool) gin.H {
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
		"permission_mode": astraAgentTaskPermissionMode(t),
		"step_count":      t.StepCount,
		"cost_cny":        math.Round(float64(t.CostQuota)/astraAgentQuotaPerCNY*10000) / 10000,
		"created_at":      t.CreatedAt,
		"started_at":      t.StartedAt,
		"finished_at":     t.FinishedAt,
	}
	if t.ProjectId > 0 {
		if p, _ := model.GetAstraAgentProjectById(t.ProjectId); p != nil {
			h["project_name"] = p.Name
		}
	}
	if t.Status == "waiting_approval" {
		h["note"] = "任务正在等待用户在Astra Agent 网页端审批或回答问题，请前往网页处理。"
	}
	if withSteps {
		steps := []astraAgentStep{}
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
				"thought":     astraAgentTruncateRunes(s.Thought, 300),
				"input":       astraAgentTruncateRunes(s.Input, 300),
				"output":      astraAgentTruncateRunes(s.Output, 600),
				"duration_ms": s.DurationMs,
				"at":          s.At,
			})
		}
		h["steps"] = out
	}
	return h
}

func astraAgentMCPTaskVisible(id *astraAgentMCPIdentity, t *model.AstraAgentTask) bool {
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
	// 非 CI 登录令牌：GetAstraAgentTask 已按个人或团队访问权限过滤。
	return true
}

func astraAgentMCPStopTask(id *astraAgentMCPIdentity, taskId int) (*model.AstraAgentTask, error) {
	t, err := model.GetAstraAgentTask(taskId, id.UserId)
	if err != nil || t == nil || !astraAgentMCPTaskVisible(id, t) {
		return nil, errors.New("任务不存在或无权访问")
	}
	if !astraAgentCanWriteTask(t, id.UserId) {
		return nil, errors.New("只读成员不能停止任务")
	}
	if t.Status != "queued" && t.Status != "running" && t.Status != "waiting_approval" {
		return t, nil
	}
	astraAgentCancelLocal(taskId)
	astraAgentCancelBackgroundSubtasks(taskId)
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
	ok, uerr := model.UpdateAstraAgentTaskIfActiveAny(taskId, map[string]any{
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
		astraAgentEventPublish(taskId)
		astraTraceEvent(taskId, "task_stopped", map[string]any{"by": "mcp", "step_count": t.StepCount}, 0)
		if p, _ := model.GetAstraAgentProjectById(t.ProjectId); p != nil && p.TeamId > 0 {
			username, _ := astraAgentUserDisplayName(id.UserId)
			_ = model.CreateAstraAgentTeamAudit(&model.AstraAgentTeamAudit{
				TeamId: p.TeamId, UserId: id.UserId, Username: username,
				Action: "task.stop", ResourceType: "task", ResourceId: t.Id, Detail: "通过 MCP 停止任务", CreatedAt: common.GetTimestamp(),
			})
		}
		go astraAgentDispatchUserWebhooks(id.UserId, taskId, "task.stopped", nil)
	} else if fresh, e := model.GetAstraAgentTask(taskId, id.UserId); e == nil && fresh != nil {
		t = fresh
	}
	return t, nil
}

func astraAgentRemoteMCPCallTool(id *astraAgentMCPIdentity, name string, args map[string]any) (gin.H, *astraAgentMCPError) {
	if args == nil {
		args = map[string]any{}
	}
	switch name {
	case "astra_run_task":
		prompt := astraAgentMCPArgString(args, "prompt")
		if prompt == "" {
			return astraAgentMCPTextResult("prompt 不能为空", true), nil
		}
		if len([]rune(prompt)) > 4000 {
			return astraAgentMCPTextResult("prompt 不能超过 4000 字", true), nil
		}
		projectId := id.ProjectId
		if argPid, ok := astraAgentMCPArgInt(args, "project_id"); ok && argPid > 0 {
			if id.CI && id.ProjectId > 0 && argPid != id.ProjectId {
				return astraAgentMCPTextResult(fmt.Sprintf("该 CI 令牌仅绑定项目 #%d，不能操作其他项目", id.ProjectId), true), nil
			}
			if !id.CI {
				projectId = argPid
			}
		}
		mode := id.Mode
		if !id.CI {
			mode = astraAgentMCPArgString(args, "permission_mode")
			if mode == "" {
				mode = "build"
			}
		}
		normMode, modeOK := astraAgentNormalizePermissionMode(mode)
		if !modeOK {
			return astraAgentMCPTextResult("permission_mode 无效，可选 plan / edit / build / guarded / yolo", true), nil
		}
		modelName := id.Model
		group := id.Group
		if !id.CI {
			modelName = astraAgentMCPArgString(args, "model")
			group = astraAgentMCPArgString(args, "group")
		}
		capQuota := id.MaxCostQuota
		if reqCost, ok := astraAgentMCPArgFloat(args, "max_cost"); ok && reqCost > 0 {
			if reqCost < 0.5 || reqCost > astraAgentMaxCostCNY {
				return astraAgentMCPTextResult("max_cost 需在 0.5 到 20 元之间", true), nil
			}
			reqQuota := int64(math.Ceil(reqCost * astraAgentQuotaPerCNY))
			if capQuota > 0 && reqQuota > capQuota {
				return astraAgentMCPTextResult(fmt.Sprintf("max_cost 超过令牌允许上限 ¥%.2f", float64(capQuota)/astraAgentQuotaPerCNY), true), nil
			}
			capQuota = reqQuota
		}
		title := astraAgentMCPArgString(args, "title")
		if title == "" {
			title = "MCP: " + prompt
		}
		branch := astraAgentMCPArgString(args, "branch")
		task, err := astraAgentCreateAutomationTask(astraAgentAutoTaskSpec{
			UserId: id.UserId, ProjectId: projectId, Branch: branch, Title: title, Prompt: prompt,
			Model: modelName, Group: group, PermissionMode: normMode, MaxCostQuotaCap: capQuota,
			QueueWeight: astraAgentQueueWeightMCP,
		})
		if err != nil {
			return astraAgentMCPTextResult(err.Error(), true), nil
		}
		waitSeconds, hasWait := astraAgentMCPArgInt(args, "wait_seconds")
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
			if fresh, e := model.GetAstraAgentTask(task.Id, id.UserId); e == nil && fresh != nil {
				cur = fresh
			}
		}
		summary := astraAgentMCPTaskSummary(cur, true)
		built, _ := json.MarshalIndent(summary, "", "  ")
		return astraAgentMCPTextResult(string(built), false), nil
	case "astra_get_task":
		taskId, ok := astraAgentMCPArgInt(args, "task_id")
		if !ok || taskId <= 0 {
			return astraAgentMCPTextResult("task_id 必须是正整数", true), nil
		}
		t, err := model.GetAstraAgentTask(taskId, id.UserId)
		if err != nil || t == nil || !astraAgentMCPTaskVisible(id, t) {
			return astraAgentMCPTextResult("任务不存在或无权访问", true), nil
		}
		built, _ := json.MarshalIndent(astraAgentMCPTaskSummary(t, true), "", "  ")
		return astraAgentMCPTextResult(string(built), false), nil
	case "astra_list_tasks":
		limit, ok := astraAgentMCPArgInt(args, "limit")
		if !ok || limit <= 0 {
			limit = 10
		}
		if limit > 30 {
			limit = 30
		}
		list, err := model.ListAstraAgentTasksAccessible(id.UserId, limit)
		if err != nil {
			return astraAgentMCPTextResult("读取任务列表失败", true), nil
		}
		items := make([]gin.H, 0, len(list))
		for _, t := range list {
			if astraAgentMCPTaskVisible(id, t) {
				items = append(items, astraAgentMCPTaskSummary(t, false))
			}
			if len(items) >= limit {
				break
			}
		}
		built, _ := json.MarshalIndent(gin.H{"tasks": items}, "", "  ")
		return astraAgentMCPTextResult(string(built), false), nil
	case "astra_list_projects":
		if id.CI && id.ProjectId > 0 {
			p, _ := model.GetAstraAgentProjectById(id.ProjectId)
			items := []gin.H{}
			if p != nil {
				items = append(items, gin.H{
					"id": p.Id, "name": p.Name, "repo_url": p.RepoUrl, "updated_at": p.UpdatedAt,
					"workspace_alive": astraAgentProjectWorkspaceAlive(p),
				})
			}
			built, _ := json.MarshalIndent(gin.H{"projects": items}, "", "  ")
			return astraAgentMCPTextResult(string(built), false), nil
		}
		list, _, err := model.ListAstraAgentProjectsAccessible(id.UserId)
		if err != nil {
			return astraAgentMCPTextResult("读取项目列表失败", true), nil
		}
		items := make([]gin.H, 0, len(list))
		for _, p := range list {
			items = append(items, gin.H{
				"id": p.Id, "name": p.Name, "repo_url": p.RepoUrl, "updated_at": p.UpdatedAt,
				"workspace_alive": astraAgentProjectWorkspaceAlive(p),
			})
		}
		built, _ := json.MarshalIndent(gin.H{"projects": items}, "", "  ")
		return astraAgentMCPTextResult(string(built), false), nil
	case "astra_stop_task":
		taskId, ok := astraAgentMCPArgInt(args, "task_id")
		if !ok || taskId <= 0 {
			return astraAgentMCPTextResult("task_id 必须是正整数", true), nil
		}
		t, err := astraAgentMCPStopTask(id, taskId)
		if err != nil {
			return astraAgentMCPTextResult(err.Error(), true), nil
		}
		built, _ := json.MarshalIndent(astraAgentMCPTaskSummary(t, false), "", "  ")
		return astraAgentMCPTextResult(string(built), false), nil
	default:
		return gin.H{}, &astraAgentMCPError{Code: -32602, Message: "未知工具：" + name}
	}
}

func astraAgentMCPHandleOne(id *astraAgentMCPIdentity, raw []byte) (*astraAgentMCPResponse, bool) {
	var req astraAgentMCPRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return &astraAgentMCPResponse{Jsonrpc: "2.0", Id: json.RawMessage("null"), Error: &astraAgentMCPError{Code: -32700, Message: "JSON 解析失败"}}, false
	}
	hasId := len(req.Id) > 0
	if req.Jsonrpc != "2.0" {
		if !hasId {
			return nil, true
		}
		return &astraAgentMCPResponse{Jsonrpc: "2.0", Id: req.Id, Error: &astraAgentMCPError{Code: -32600, Message: "jsonrpc 必须为 2.0"}}, false
	}
	if strings.HasPrefix(req.Method, "notifications/") {
		if !hasId {
			return nil, true
		}
		return &astraAgentMCPResponse{Jsonrpc: "2.0", Id: req.Id, Result: gin.H{}}, false
	}
	if !hasId {
		// 没有 id 的请求按 JSON-RPC 通知处理，但不支持需要响应的方法。
		return nil, true
	}
	resp := &astraAgentMCPResponse{Jsonrpc: "2.0", Id: req.Id}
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
			"serverInfo":      gin.H{"name": "astra-agent", "version": common.Version},
			"instructions":    "Astra Agent 远程 MCP：可创建编程任务（astra_run_task）、查询任务（astra_get_task）、列任务/项目、停止任务。任务运行在Astra Agent 服务器端的工作区；默认等待 45 秒，超时可轮询 astra_get_task。",
		}
	case "ping":
		resp.Result = gin.H{}
	case "prompts/list":
		resp.Result = gin.H{"prompts": []any{}}
	case "resources/list":
		resp.Result = gin.H{"resources": []any{}}
	case "tools/list":
		resp.Result = gin.H{"tools": astraAgentMCPToolDefsFor(id)}
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			resp.Error = &astraAgentMCPError{Code: -32602, Message: "params 无效"}
			break
		}
		args := map[string]any{}
		if len(params.Arguments) > 0 {
			_ = json.Unmarshal(params.Arguments, &args)
		}
		if !id.astraMCPAllowsTool(params.Name) {
			resp.Error = &astraAgentMCPError{Code: -32003, Message: "当前令牌没有该 MCP 工具的权限：" + params.Name + "（请检查个人访问令牌的 Agent 查看/执行权限或使用项目 CI 令牌）"}
			break
		}
		result, rpcErr := astraAgentRemoteMCPCallTool(id, params.Name, args)
		if rpcErr != nil {
			resp.Error = rpcErr
		} else {
			resp.Result = result
		}
	default:
		resp.Error = &astraAgentMCPError{Code: -32601, Message: "Method not found: " + req.Method}
	}
	return resp, false
}

// AstraAgentMCP 是远程 Streamable HTTP MCP Server（无状态 JSON-RPC 2.0）。
func AstraAgentMCP(c *gin.Context) {
	identity, msg := astraAgentMCPAuth(c)
	if msg != "" {
		c.JSON(http.StatusUnauthorized, gin.H{"jsonrpc": "2.0", "id": nil, "error": gin.H{"code": -32001, "message": msg}})
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, astraAgentMaxRequestBytes))
	if err != nil {
		c.JSON(http.StatusBadRequest, astraAgentMCPResponse{Jsonrpc: "2.0", Id: json.RawMessage("null"), Error: &astraAgentMCPError{Code: -32700, Message: "读取请求失败"}})
		return
	}
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		c.JSON(http.StatusOK, astraAgentMCPResponse{Jsonrpc: "2.0", Id: json.RawMessage("null"), Error: &astraAgentMCPError{Code: -32600, Message: "请求不能为空"}})
		return
	}
	c.Header("MCP-Protocol-Version", "2025-03-26")
	if strings.HasPrefix(trimmed, "[") {
		var batch []json.RawMessage
		if err := json.Unmarshal(body, &batch); err != nil {
			c.JSON(http.StatusOK, astraAgentMCPResponse{Jsonrpc: "2.0", Id: json.RawMessage("null"), Error: &astraAgentMCPError{Code: -32700, Message: "JSON 解析失败"}})
			return
		}
		out := make([]*astraAgentMCPResponse, 0, len(batch))
		for _, item := range batch {
			if resp, _ := astraAgentMCPHandleOne(identity, item); resp != nil {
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
	resp, notification := astraAgentMCPHandleOne(identity, body)
	if notification || resp == nil {
		c.Status(http.StatusAccepted)
		return
	}
	c.JSON(http.StatusOK, resp)
}
