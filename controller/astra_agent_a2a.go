package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

// Astra Agent2Agent (A2A) v0.3 remote agent.
//
// The public agent card follows the A2A well-known convention and the JSON-RPC
// endpoint implements message/send, tasks/get and tasks/cancel. Task creation
// and reads reuse the existing Astra Agent task queue, project permissions,
// billing guards and CI/PAT/session token authentication used by MCP.

const astraAgentA2AProtocolVersion = "0.3.0"

type astraAgentA2APart struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     any    `json:"data,omitempty"`
	URL      string `json:"url,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

type astraAgentA2AMessage struct {
	Role      string              `json:"role"`
	Parts     []astraAgentA2APart `json:"parts"`
	MessageID string              `json:"messageId,omitempty"`
	ContextID string              `json:"contextId,omitempty"`
	TaskID    string              `json:"taskId,omitempty"`
	Metadata  map[string]any      `json:"metadata,omitempty"`
}

type astraAgentA2ATaskStatus struct {
	State     string                `json:"state"`
	Message   *astraAgentA2AMessage `json:"message,omitempty"`
	Timestamp string                `json:"timestamp,omitempty"`
}

type astraAgentA2AArtifact struct {
	ArtifactID  string              `json:"artifactId"`
	Name        string              `json:"name,omitempty"`
	Description string              `json:"description,omitempty"`
	Parts       []astraAgentA2APart `json:"parts"`
}

type astraAgentA2ATask struct {
	ID        string                  `json:"id"`
	ContextID string                  `json:"contextId,omitempty"`
	Status    astraAgentA2ATaskStatus `json:"status"`
	History   []astraAgentA2AMessage  `json:"history,omitempty"`
	Artifacts []astraAgentA2AArtifact `json:"artifacts,omitempty"`
	Metadata  map[string]any          `json:"metadata,omitempty"`
}

type astraAgentA2ARequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type astraAgentA2AError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type astraAgentA2AResponse struct {
	JSONRPC string              `json:"jsonrpc"`
	ID      json.RawMessage     `json:"id"`
	Result  any                 `json:"result,omitempty"`
	Error   *astraAgentA2AError `json:"error,omitempty"`
}

// astraAgentA2ATaskOps isolates task side effects so the JSON-RPC protocol can
// be tested without creating workspaces, charge records or worker jobs.
type astraAgentA2ATaskOps struct {
	Create               func(astraAgentAutoTaskSpec) (*model.AstraAgentTask, error)
	Get                  func(taskId, userId int) (*model.AstraAgentTask, error)
	Stop                 func(id *astraAgentMCPIdentity, taskId int) (*model.AstraAgentTask, error)
	LoadProject          func(projectId, userId int) (*model.AstraAgentProject, string)
	ListProjects         func(userId int) ([]*model.AstraAgentProject, map[int]string, error)
	EnsureDefaultProject func(userId int) (int, error)
}

var astraAgentA2ATaskOpsDefault = astraAgentA2ATaskOps{
	Create: astraAgentCreateAutomationTask,
	Get:    model.GetAstraAgentTask,
	Stop:   astraAgentMCPStopTask,
	LoadProject: func(projectId, userId int) (*model.AstraAgentProject, string) {
		return model.GetAstraAgentProjectAccess(projectId, userId)
	},
	ListProjects:         model.ListAstraAgentProjectsAccessible,
	EnsureDefaultProject: astraAgentA2AEnsureDefaultProject,
}

// astraAgentA2ATaskOpsCurrent is replaced only by tests.
var astraAgentA2ATaskOpsCurrent = astraAgentA2ATaskOpsDefault

func astraAgentA2AScopeForMethod(method string) string {
	switch method {
	case "message/send", "tasks/cancel":
		return "agent:write"
	case "tasks/get":
		return "agent:read"
	default:
		return ""
	}
}

func astraAgentA2AAllows(id *astraAgentMCPIdentity, method string) bool {
	if id == nil {
		return false
	}
	required := astraAgentA2AScopeForMethod(method)
	if required == "" {
		return false
	}
	if id.CI || id.Credential == "session" {
		return true
	}
	for _, scope := range id.Scopes {
		if scope == required {
			return true
		}
	}
	return false
}

// AstraAgentA2AAgentCard serves the public A2A agent card. It is mounted both
// at /.well-known/agent-card.json and /api/astra/agent/.well-known/agent-card.json.
func AstraAgentA2AAgentCard(c *gin.Context) {
	base := strings.TrimRight(astraAgentPublicBaseURL(c), "/")
	endpoint := base + "/api/astra/agent/a2a"
	card := gin.H{
		"protocolVersion":    astraAgentA2AProtocolVersion,
		"name":               "Astra Agent",
		"description":        "Astra 远程 Agent：在持久化项目工作区中规划、调用工具、读写文件、运行代码与测试，并在完成后返回结果与产物。",
		"url":                endpoint,
		"preferredTransport": "JSONRPC",
		"additionalInterfaces": []gin.H{
			{"url": endpoint, "transport": "JSONRPC"},
		},
		"provider": gin.H{
			"organization": "Astra",
			"url":          base,
		},
		"version": common.Version,
		"capabilities": gin.H{
			"streaming":              false,
			"pushNotifications":      false,
			"stateTransitionHistory": true,
		},
		"defaultInputModes":  []string{"text/plain", "application/json"},
		"defaultOutputModes": []string{"text/plain", "application/json"},
		"securitySchemes": gin.H{
			"bearerAuth": gin.H{"type": "http", "scheme": "bearer"},
		},
		"security": []gin.H{{"bearerAuth": []string{}}},
		"skills": []gin.H{
			{
				"id":          "astra-agent-task",
				"name":        "执行 Astra Agent 任务",
				"description": "创建并异步执行一个 Astra Agent 任务。任务可访问绑定的项目工作区；支持权限模式、成本上限和等待完成。完成后返回任务结果与可查询的历史状态。",
				"tags":        []string{"coding", "research", "automation"},
				"examples": []string{
					"阅读当前项目并修复失败的测试",
					"调研一个技术主题并给出带来源的结论",
					"在项目中实现一个小功能并运行验证",
				},
				"inputModes":  []string{"text/plain", "application/json"},
				"outputModes": []string{"text/plain", "application/json"},
			},
		},
	}
	c.Header("Cache-Control", "public, max-age=300")
	c.JSON(http.StatusOK, card)
}

// AstraAgentA2A is the stateless JSON-RPC 2.0 A2A endpoint.
func AstraAgentA2A(c *gin.Context) {
	identity, msg := astraAgentMCPAuth(c)
	if msg != "" {
		c.JSON(http.StatusUnauthorized, gin.H{"jsonrpc": "2.0", "id": nil, "error": gin.H{"code": -32001, "message": msg}})
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, astraAgentMaxRequestBytes))
	if err != nil {
		c.JSON(http.StatusBadRequest, astraAgentA2AResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &astraAgentA2AError{Code: -32700, Message: "读取请求失败"}})
		return
	}
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		c.JSON(http.StatusOK, astraAgentA2AResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &astraAgentA2AError{Code: -32600, Message: "请求不能为空"}})
		return
	}
	c.Header("A2A-Version", astraAgentA2AProtocolVersion)
	if strings.HasPrefix(trimmed, "[") {
		var batch []json.RawMessage
		if err := json.Unmarshal(body, &batch); err != nil {
			c.JSON(http.StatusOK, astraAgentA2AResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &astraAgentA2AError{Code: -32700, Message: "JSON 解析失败"}})
			return
		}
		out := make([]*astraAgentA2AResponse, 0, len(batch))
		for _, item := range batch {
			if resp, notification := astraAgentA2AHandleOne(c.Request.Context(), identity, item); resp != nil && !notification {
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
	resp, notification := astraAgentA2AHandleOne(c.Request.Context(), identity, body)
	if notification || resp == nil {
		c.Status(http.StatusAccepted)
		return
	}
	c.JSON(http.StatusOK, resp)
}

func astraAgentA2AHandleOne(ctx context.Context, id *astraAgentMCPIdentity, raw json.RawMessage) (*astraAgentA2AResponse, bool) {
	var req astraAgentA2ARequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return &astraAgentA2AResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &astraAgentA2AError{Code: -32700, Message: "JSON 解析失败"}}, false
	}
	hasID := len(req.ID) > 0 && string(req.ID) != "null" && string(req.ID) != ""
	if req.JSONRPC != "2.0" {
		if !hasID {
			return nil, true
		}
		return &astraAgentA2AResponse{JSONRPC: "2.0", ID: req.ID, Error: &astraAgentA2AError{Code: -32600, Message: "jsonrpc 必须为 2.0"}}, false
	}
	if strings.HasPrefix(req.Method, "notifications/") && !hasID {
		return nil, true
	}
	if !hasID {
		return nil, true
	}
	resp := &astraAgentA2AResponse{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "message/send":
		if !astraAgentA2AAllows(id, req.Method) {
			resp.Error = &astraAgentA2AError{Code: -32003, Message: "当前令牌没有 A2A message/send 权限（需要 agent:write）"}
			return resp, false
		}
		result, rpcErr := astraAgentA2AMessageSend(ctx, id, req.Params)
		if rpcErr != nil {
			resp.Error = rpcErr
		} else {
			resp.Result = result
		}
	case "tasks/get":
		if !astraAgentA2AAllows(id, req.Method) {
			resp.Error = &astraAgentA2AError{Code: -32003, Message: "当前令牌没有 A2A tasks/get 权限（需要 agent:read）"}
			return resp, false
		}
		task, rpcErr := astraAgentA2ATaskGet(id, req.Params)
		if rpcErr != nil {
			resp.Error = rpcErr
		} else {
			resp.Result = task
		}
	case "tasks/cancel":
		if !astraAgentA2AAllows(id, req.Method) {
			resp.Error = &astraAgentA2AError{Code: -32003, Message: "当前令牌没有 A2A tasks/cancel 权限（需要 agent:write）"}
			return resp, false
		}
		task, rpcErr := astraAgentA2ATaskCancel(id, req.Params)
		if rpcErr != nil {
			resp.Error = rpcErr
		} else {
			resp.Result = task
		}
	case "message/stream", "tasks/resubscribe":
		resp.Error = &astraAgentA2AError{Code: -32004, Message: "Astra A2A 当前不支持流式推送，请使用 message/send 与 tasks/get 轮询（capabilities.streaming=false）"}
	case "agent/getAuthenticatedExtendedCard":
		resp.Error = &astraAgentA2AError{Code: -32004, Message: "未提供扩展 Agent Card"}
	default:
		resp.Error = &astraAgentA2AError{Code: -32601, Message: "Method not found: " + req.Method}
	}
	return resp, false
}

func astraAgentA2AParseMessageParts(msg *astraAgentA2AMessage) (string, error) {
	if msg == nil {
		return "", errors.New("message 不能为空")
	}
	if msg.Role != "" && msg.Role != "user" {
		return "", errors.New("message.role 必须为 user")
	}
	if len(msg.Parts) == 0 {
		return "", errors.New("message.parts 不能为空")
	}
	chunks := make([]string, 0, len(msg.Parts))
	for i, part := range msg.Parts {
		switch strings.ToLower(strings.TrimSpace(part.Type)) {
		case "text":
			if text := strings.TrimSpace(part.Text); text != "" {
				chunks = append(chunks, text)
			}
		case "data":
			if part.Data == nil {
				continue
			}
			raw, err := json.Marshal(part.Data)
			if err != nil {
				return "", fmt.Errorf("message.parts[%d].data 无法序列化", i)
			}
			chunks = append(chunks, string(raw))
		case "file", "filewithuri", "filewithbytes":
			return "", errors.New("暂不支持 file 类型的 message part，请直接传文本或内联数据")
		default:
			if part.Text != "" {
				chunks = append(chunks, strings.TrimSpace(part.Text))
			} else {
				return "", fmt.Errorf("message.parts[%d] 类型不受支持：%s", i, part.Type)
			}
		}
	}
	text := strings.TrimSpace(strings.Join(chunks, "\n"))
	if text == "" {
		return "", errors.New("message 没有可用的文本或数据内容")
	}
	if utf8.RuneCountInString(text) > 4000 {
		return "", errors.New("message 内容不能超过 4000 字")
	}
	return text, nil
}

func astraAgentA2AResolveProject(id *astraAgentMCPIdentity, metadata map[string]any) (int, error) {
	ops := astraAgentA2ATaskOpsCurrent
	if id == nil || id.UserId <= 0 {
		return 0, errors.New("令牌身份无效")
	}
	pid := 0
	if p, ok := astraAgentMCPArgInt(metadata, "project_id"); ok && p > 0 {
		pid = p
	}
	if id.CI {
		if id.ProjectId <= 0 {
			return 0, errors.New("CI 令牌未绑定项目")
		}
		if pid > 0 && pid != id.ProjectId {
			return 0, fmt.Errorf("该 CI 令牌仅绑定项目 #%d，不能操作其他项目", id.ProjectId)
		}
		return id.ProjectId, nil
	}
	if pid > 0 {
		project, role := ops.LoadProject(pid, id.UserId)
		if project == nil || role == "" {
			return 0, fmt.Errorf("项目 #%d 不存在或无权访问", pid)
		}
		if model.AstraAgentTeamRoleRank(role) < 2 {
			return 0, errors.New("只读成员不能在该项目中创建任务")
		}
		return project.Id, nil
	}
	projects, roles, err := ops.ListProjects(id.UserId)
	if err != nil {
		return 0, errors.New("读取项目列表失败")
	}
	for _, project := range projects {
		if project != nil && model.AstraAgentTeamRoleRank(roles[project.Id]) >= 2 {
			return project.Id, nil
		}
	}
	if ops.EnsureDefaultProject != nil {
		if createdId, cerr := ops.EnsureDefaultProject(id.UserId); cerr == nil && createdId > 0 {
			return createdId, nil
		} else if cerr != nil {
			return 0, cerr
		}
	}
	return 0, errors.New("没有可用的可写 Agent 项目，请先创建项目或在 metadata.project_id 指定项目")
}

// astraAgentA2AResolveDefaultModel keeps remote callers working when the
// configured default model is not listed in the current pricing catalogue.
func astraAgentA2AResolveDefaultModel(group string) (string, string) {
	defModel, defGroup := astraAgentGitDefaultRoute()
	if strings.TrimSpace(group) == "" {
		group = defGroup
	}
	pricing, err := astraAgentFetchPricing()
	if err != nil || pricing == nil {
		return defModel, group
	}
	allowed := func(it *astraAgentPricingItem) bool {
		if it == nil {
			return false
		}
		if len(it.EnableGroups) == 0 {
			return group != "free"
		}
		for _, g := range it.EnableGroups {
			if g == group {
				return true
			}
		}
		return false
	}
	for i := range pricing.Data {
		it := &pricing.Data[i]
		if it.ModelName == defModel && allowed(it) {
			return defModel, group
		}
	}
	for i := range pricing.Data {
		it := &pricing.Data[i]
		if allowed(it) {
			return it.ModelName, group
		}
	}
	return defModel, group
}

var astraAgentA2ADefaultProjectMu sync.Mutex

// astraAgentA2AEnsureDefaultProject lazily creates one personal workspace so a
// fresh account can use A2A without first opening the web workspace UI.
func astraAgentA2AEnsureDefaultProject(userId int) (int, error) {
	if userId <= 0 {
		return 0, errors.New("用户无效")
	}
	astraAgentA2ADefaultProjectMu.Lock()
	defer astraAgentA2ADefaultProjectMu.Unlock()
	accessible, roles, err := model.ListAstraAgentProjectsAccessible(userId)
	if err != nil {
		return 0, errors.New("读取项目列表失败")
	}
	personalCount := 0
	for _, p := range accessible {
		if p == nil {
			continue
		}
		if p.TeamId == 0 && p.UserId == userId {
			personalCount++
			if model.AstraAgentTeamRoleRank(roles[p.Id]) >= 2 {
				return p.Id, nil
			}
		}
	}
	if maxProjects := model.AstraAgentUserMaxProjects(userId); maxProjects >= 0 && personalCount >= maxProjects {
		return 0, errors.New("没有可用的可写 Agent 项目，且个人项目数量已达上限，请先清理旧项目")
	}
	name, nerr := astraAgentValidateProjectName("A2A 工作区")
	if nerr != nil {
		return 0, errors.New("A2A 服务暂时无法创建默认工作区")
	}
	now := common.GetTimestamp()
	p := &model.AstraAgentProject{
		UserId: userId, Name: name,
		Description: "由 A2A 远程调用自动创建的默认持久工作区，可继续在 Astra 网页端管理。",
		CreatedAt:   now, UpdatedAt: now,
	}
	if err := model.CreateAstraAgentProject(p); err != nil {
		return 0, errors.New("创建 A2A 默认工作区失败")
	}
	wsName, _, err := astraAgentInitProjectWorkspace(p)
	if err != nil {
		_ = model.DeleteAstraAgentProjectById(p.Id)
		return 0, errors.New("初始化 A2A 默认工作区失败：" + err.Error())
	}
	if err := model.UpdateAstraAgentProjectById(p.Id, map[string]any{"workspace": wsName, "updated_at": common.GetTimestamp()}); err != nil {
		_ = model.DeleteAstraAgentProjectById(p.Id)
		if dir, ok := astraAgentProjectWorkspacePath(p.Id, wsName); ok {
			_ = os.RemoveAll(dir)
		}
		return 0, errors.New("保存 A2A 默认工作区失败")
	}
	return p.Id, nil
}

func astraAgentA2AMessageSend(ctx context.Context, id *astraAgentMCPIdentity, raw json.RawMessage) (any, *astraAgentA2AError) {
	var params struct {
		Message       *astraAgentA2AMessage `json:"message"`
		Configuration struct {
			Blocking *bool `json:"blocking"`
		} `json:"configuration"`
		Metadata map[string]any `json:"metadata"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &params); err != nil {
			return nil, &astraAgentA2AError{Code: -32602, Message: "params 无效"}
		}
	}
	if params.Message == nil {
		return nil, &astraAgentA2AError{Code: -32602, Message: "message 不能为空"}
	}
	if strings.TrimSpace(params.Message.TaskID) != "" {
		return nil, &astraAgentA2AError{Code: -32004, Message: "不支持向已有任务追加消息；请使用 tasks/get 查询，或新建 message/send"}
	}
	prompt, err := astraAgentA2AParseMessageParts(params.Message)
	if err != nil {
		return nil, &astraAgentA2AError{Code: -32602, Message: err.Error()}
	}
	meta := map[string]any{}
	for k, v := range params.Metadata {
		meta[k] = v
	}
	for k, v := range params.Message.Metadata {
		meta[k] = v
	}
	projectId, err := astraAgentA2AResolveProject(id, meta)
	if err != nil {
		return nil, &astraAgentA2AError{Code: -32003, Message: err.Error()}
	}
	mode := id.Mode
	modelName := id.Model
	group := id.Group
	if !id.CI {
		mode = astraAgentMCPArgString(meta, "permission_mode")
		if mode == "" {
			mode = "build"
		}
		modelName = astraAgentMCPArgString(meta, "model")
		group = astraAgentMCPArgString(meta, "group")
		if modelName == "" {
			modelName, group = astraAgentA2AResolveDefaultModel(group)
		}
	}
	normMode, ok := astraAgentNormalizePermissionMode(mode)
	if !ok {
		return nil, &astraAgentA2AError{Code: -32602, Message: "permission_mode 无效，可选 plan / edit / build / guarded / yolo"}
	}
	title := astraAgentMCPArgString(meta, "title")
	if title == "" {
		title = "A2A: " + prompt
	}
	capQuota := id.MaxCostQuota
	if reqCost, hasCost := astraAgentMCPArgFloat(meta, "max_cost"); hasCost && reqCost > 0 {
		if reqCost < 0.5 || reqCost > astraAgentMaxCostCNY {
			return nil, &astraAgentA2AError{Code: -32602, Message: "max_cost 需在 0.5 到 20 元之间"}
		}
		reqQuota := int64(math.Ceil(reqCost * astraAgentQuotaPerCNY))
		if capQuota > 0 && reqQuota > capQuota {
			return nil, &astraAgentA2AError{Code: -32602, Message: fmt.Sprintf("max_cost 超过令牌允许上限 ¥%.2f", float64(capQuota)/astraAgentQuotaPerCNY)}
		}
		capQuota = reqQuota
	}
	task, err := astraAgentA2ATaskOpsCurrent.Create(astraAgentAutoTaskSpec{
		UserId: id.UserId, ProjectId: projectId, Branch: astraAgentMCPArgString(meta, "branch"),
		Title: title, Prompt: prompt, Model: modelName, Group: group,
		PermissionMode: normMode, MaxCostQuotaCap: capQuota,
		QueueWeight: astraAgentQueueWeightMCP,
		GoalMode:    astraAgentMCPArgString(meta, "goal_mode") == "true",
		Goal:        astraAgentMCPArgString(meta, "goal"),
		Acceptance:  astraAgentMCPArgString(meta, "acceptance_criteria"),
	})
	if err != nil {
		return nil, &astraAgentA2AError{Code: -32000, Message: err.Error()}
	}
	if task == nil {
		return nil, &astraAgentA2AError{Code: -32000, Message: "任务创建失败"}
	}
	wait := 20 * time.Second
	if params.Configuration.Blocking != nil && !*params.Configuration.Blocking {
		wait = 0
	}
	if sec, hasWait := astraAgentMCPArgInt(meta, "wait_seconds"); hasWait {
		if sec < 0 {
			sec = 0
		}
		if sec > 60 {
			sec = 60
		}
		wait = time.Duration(sec) * time.Second
	}
	cur := task
	if wait > 0 && !astraAgentA2ATaskTerminal(cur.Status) {
		deadline := time.Now().Add(wait)
		for time.Now().Before(deadline) {
			select {
			case <-ctx.Done():
				return astraAgentA2ATaskFromLocal(cur, params.Message.ContextID, params.Message.MessageID, 20), nil
			case <-time.After(500 * time.Millisecond):
			}
			fresh, gerr := astraAgentA2ATaskOpsCurrent.Get(task.Id, id.UserId)
			if gerr == nil && fresh != nil {
				cur = fresh
			}
			if astraAgentA2ATaskTerminal(cur.Status) {
				break
			}
		}
	}
	return astraAgentA2ATaskFromLocal(cur, params.Message.ContextID, params.Message.MessageID, 20), nil
}

func astraAgentA2AParseTaskID(raw json.RawMessage) (int, string, *astraAgentA2AError) {
	var params struct {
		ID            string `json:"id"`
		HistoryLength int    `json:"historyLength"`
	}
	if len(raw) == 0 {
		return 0, "", &astraAgentA2AError{Code: -32602, Message: "params 不能为空"}
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return 0, "", &astraAgentA2AError{Code: -32602, Message: "params 无效"}
	}
	rawID := strings.TrimSpace(params.ID)
	if rawID == "" {
		return 0, "", &astraAgentA2AError{Code: -32602, Message: "id 不能为空"}
	}
	rawID = strings.TrimPrefix(rawID, "astra-")
	id, err := strconv.Atoi(rawID)
	if err != nil || id <= 0 {
		return 0, "", &astraAgentA2AError{Code: -32602, Message: "id 格式无效，应为 astra-<任务ID>"}
	}
	return id, params.ID, nil
}

func astraAgentA2ALoadVisibleTask(id *astraAgentMCPIdentity, raw json.RawMessage) (*model.AstraAgentTask, json.RawMessage, *astraAgentA2AError) {
	taskID, _, rpcErr := astraAgentA2AParseTaskID(raw)
	if rpcErr != nil {
		return nil, raw, rpcErr
	}
	task, err := astraAgentA2ATaskOpsCurrent.Get(taskID, id.UserId)
	if err != nil || task == nil || !astraAgentMCPTaskVisible(id, task) {
		return nil, raw, &astraAgentA2AError{Code: -32001, Message: "任务不存在或无权访问"}
	}
	return task, raw, nil
}

func astraAgentA2ATaskGet(id *astraAgentMCPIdentity, raw json.RawMessage) (any, *astraAgentA2AError) {
	task, params, rpcErr := astraAgentA2ALoadVisibleTask(id, raw)
	if rpcErr != nil {
		return nil, rpcErr
	}
	var p struct {
		HistoryLength int `json:"historyLength"`
	}
	_ = json.Unmarshal(params, &p)
	return astraAgentA2ATaskFromLocal(task, "", "", p.HistoryLength), nil
}

func astraAgentA2ATaskCancel(id *astraAgentMCPIdentity, raw json.RawMessage) (any, *astraAgentA2AError) {
	task, params, rpcErr := astraAgentA2ALoadVisibleTask(id, raw)
	if rpcErr != nil {
		return nil, rpcErr
	}
	fresh, err := astraAgentA2ATaskOpsCurrent.Stop(id, task.Id)
	if err != nil {
		return nil, &astraAgentA2AError{Code: -32002, Message: err.Error()}
	}
	if fresh == nil {
		fresh = task
	}
	var p struct {
		HistoryLength int `json:"historyLength"`
	}
	_ = json.Unmarshal(params, &p)
	return astraAgentA2ATaskFromLocal(fresh, "", "", p.HistoryLength), nil
}

func astraAgentA2ATaskTerminal(status string) bool {
	switch status {
	case "done", "failed", "stopped", "cancelled", "canceled":
		return true
	default:
		return false
	}
}

func astraAgentA2AState(status string) string {
	switch status {
	case "queued", "pending":
		return "submitted"
	case "running", "planning":
		return "working"
	case "waiting_approval":
		return "input-required"
	case "done":
		return "completed"
	case "failed":
		return "failed"
	case "stopped", "cancelled", "canceled":
		return "canceled"
	default:
		return "unknown"
	}
}

func astraAgentA2ATimestamp(ts int64) string {
	if ts <= 0 {
		return time.Now().UTC().Format(time.RFC3339)
	}
	return time.Unix(ts, 0).UTC().Format(time.RFC3339)
}

func astraAgentA2AMessageFromText(role, text, messageID string) *astraAgentA2AMessage {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if utf8.RuneCountInString(text) > 12000 {
		text = astraAgentTruncateRunes(text, 12000) + "\n…（内容过长已截断）"
	}
	return &astraAgentA2AMessage{
		Role:      role,
		MessageID: messageID,
		Parts:     []astraAgentA2APart{{Type: "text", Text: text}},
	}
}

// astraAgentA2ATaskFromLocal preserves the local Astra task representation as
// an A2A Task while keeping stable IDs and truncating history consistently.
func astraAgentA2ATaskFromLocal(t *model.AstraAgentTask, contextID, messageID string, historyLength int) astraAgentA2ATask {
	if t == nil {
		return astraAgentA2ATask{}
	}
	if strings.TrimSpace(contextID) == "" {
		contextID = fmt.Sprintf("astra-ctx-%d", t.Id)
	}
	if strings.TrimSpace(messageID) == "" {
		messageID = fmt.Sprintf("astra-msg-%d-user", t.Id)
	}
	state := astraAgentA2AState(t.Status)
	statusText := ""
	switch state {
	case "completed":
		statusText = "任务完成"
		if strings.TrimSpace(t.Result) != "" {
			statusText = astraAgentTruncateRunes(strings.TrimSpace(t.Result), 600)
		}
	case "failed":
		statusText = strings.TrimSpace(t.Error)
		if statusText == "" {
			statusText = "任务失败"
		}
		statusText = astraAgentTruncateRunes(statusText, 600)
	case "canceled":
		statusText = "任务已取消"
	case "input-required":
		statusText = "任务等待用户在 Astra 网页端审批或回答"
	case "submitted":
		statusText = "任务已排队"
	default:
		statusText = "任务正在执行"
	}
	ts := t.UpdatedAt
	if ts <= 0 {
		ts = t.CreatedAt
	}
	if t.FinishedAt > 0 {
		ts = t.FinishedAt
	}
	history := make([]astraAgentA2AMessage, 0, 2)
	if userMsg := astraAgentA2AMessageFromText("user", t.Prompt, messageID); userMsg != nil {
		history = append(history, *userMsg)
	}
	finalText := strings.TrimSpace(t.Result)
	if finalText == "" && state == "failed" {
		finalText = strings.TrimSpace(t.Error)
	}
	if finalText == "" && state == "canceled" {
		finalText = "任务已取消"
	}
	if agentMsg := astraAgentA2AMessageFromText("agent", finalText, fmt.Sprintf("astra-msg-%d-agent", t.Id)); agentMsg != nil {
		history = append(history, *agentMsg)
	}
	if historyLength > 0 && len(history) > historyLength {
		history = history[len(history)-historyLength:]
	}
	if historyLength == 0 && len(history) > 20 {
		history = history[len(history)-20:]
	}
	artifacts := make([]astraAgentA2AArtifact, 0, 2)
	if strings.TrimSpace(t.Result) != "" {
		artifacts = append(artifacts, astraAgentA2AArtifact{
			ArtifactID:  fmt.Sprintf("astra-result-%d", t.Id),
			Name:        "result",
			Description: "Astra Agent 最终结果",
			Parts:       []astraAgentA2APart{{Type: "text", Text: astraAgentTruncateRunes(strings.TrimSpace(t.Result), 12000)}},
		})
	}
	if strings.TrimSpace(t.ArtifactsJson) != "" {
		var arts []astraAgentArtifact
		if err := json.Unmarshal([]byte(t.ArtifactsJson), &arts); err == nil && len(arts) > 0 {
			names := make([]string, 0, len(arts))
			for _, a := range arts {
				if strings.TrimSpace(a.Name) != "" {
					names = append(names, a.Name)
				}
			}
			if len(names) > 0 {
				artifacts = append(artifacts, astraAgentA2AArtifact{
					ArtifactID:  fmt.Sprintf("astra-files-%d", t.Id),
					Name:        "artifacts",
					Description: "任务产物列表",
					Parts:       []astraAgentA2APart{{Type: "data", Data: gin.H{"files": names}}},
				})
			}
		}
	}
	metadata := map[string]any{
		"astra_task_id":   t.Id,
		"project_id":      t.ProjectId,
		"model":           t.Model,
		"permission_mode": astraAgentTaskPermissionMode(t),
		"step_count":      t.StepCount,
		"cost_cny":        math.Round(float64(t.CostQuota)/astraAgentQuotaPerCNY*10000) / 10000,
	}
	if t.PRUrl != "" {
		metadata["pr_url"] = t.PRUrl
	}
	if t.GoalMode {
		metadata["goal_mode"] = true
		metadata["goal_status"] = t.GoalStatus
	}
	statusMsg := astraAgentA2AMessageFromText("agent", statusText, fmt.Sprintf("astra-msg-%d-status", t.Id))
	// A2A status messages must be concise; the full result is in history/artifacts.
	if statusMsg != nil && len(statusMsg.Parts) > 0 && utf8.RuneCountInString(statusMsg.Parts[0].Text) > 600 {
		statusMsg.Parts[0].Text = astraAgentTruncateRunes(statusMsg.Parts[0].Text, 600)
	}
	return astraAgentA2ATask{
		ID:        fmt.Sprintf("astra-%d", t.Id),
		ContextID: contextID,
		Status: astraAgentA2ATaskStatus{
			State:     state,
			Message:   statusMsg,
			Timestamp: astraAgentA2ATimestamp(ts),
		},
		History:   history,
		Artifacts: artifacts,
		Metadata:  metadata,
	}
}
