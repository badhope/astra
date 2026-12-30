package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/badhope/astra/pkg/egressauth"
	"github.com/badhope/astra/service"
	"github.com/gin-gonic/gin"
)

const astraAgentArtifactRoot = "/opt/astra/agent_artifacts"

type astraAgentStep struct {
	Index            int      `json:"index"`
	Model            string   `json:"model,omitempty"`
	Thought          string   `json:"thought"`
	Action           string   `json:"action"`
	Input            string   `json:"input"`
	Output           string   `json:"output"`
	DurationMs       int64    `json:"duration_ms"`
	PromptTokens     int      `json:"prompt_tokens,omitempty"`
	CompletionTokens int      `json:"completion_tokens,omitempty"`
	CachedTokens     int      `json:"cached_tokens,omitempty"`
	Images           []string `json:"images,omitempty"` // read_image 产生的图片引用（artifact:xxx / workspace:xxx），上下文构建时转成 image_url
	At               int64    `json:"at"`
}

type astraAgentArtifact struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	Step int    `json:"step"`
}

func astraTaskArtifacts(id int) []astraAgentArtifact {
	dir := filepath.Join(astraAgentArtifactRoot, strconv.Itoa(id))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []astraAgentArtifact{}
	}
	out := make([]astraAgentArtifact, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, astraAgentArtifact{Name: e.Name(), Size: info.Size()})
	}
	return out
}

func astraAgentVerificationDTO(raw string) any {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return nil
	}
	return v
}

func astraTaskDTO(t *model.AstraAgentTask, withSteps bool) gin.H {
	steps := []astraAgentStep{}
	if t.StepsJson != "" {
		_ = json.Unmarshal([]byte(t.StepsJson), &steps)
	}
	arts := []astraAgentArtifact{}
	if t.ArtifactsJson != "" {
		_ = json.Unmarshal([]byte(t.ArtifactsJson), &arts)
	}
	diskArts := astraTaskArtifacts(t.Id)
	if len(arts) == 0 {
		arts = diskArts
	} else if len(diskArts) > 0 {
		// 产物被恢复/覆盖后磁盘大小会变化，DTO 以磁盘实际大小为准。
		sizes := make(map[string]int64, len(diskArts))
		for _, a := range diskArts {
			sizes[a.Name] = a.Size
		}
		for i := range arts {
			if sz, ok := sizes[arts[i].Name]; ok {
				arts[i].Size = sz
			}
		}
	}
	plan := astraAgentParsePlanItems(t.PlanJson)
	h := gin.H{
		"id":                  t.Id,
		"title":               t.Title,
		"prompt":              t.Prompt,
		"model":               t.Model,
		"group":               t.Group,
		"project_id":          t.ProjectId,
		"spec_id":             t.SpecId,
		"branch":              t.Branch,
		"base_branch":         t.BaseBranch,
		"merge_status":        t.MergeStatus,
		"merged_at":           t.MergedAt,
		"merge_commit":        t.MergeCommit,
		"pr_url":              t.PRUrl,
		"pr_number":           t.PRNumber,
		"pr_provider":         t.PRProvider,
		"pr_state":            t.PRState,
		"pr_base_branch":      t.PRBaseBranch,
		"pr_commit":           t.PRCommit,
		"pr_created_at":       t.PRCreatedAt,
		"route":               astraAgentParseRoute(t.RouteJson),
		"permission_mode":     astraAgentTaskPermissionMode(t),
		"goal_mode":           t.GoalMode,
		"goal":                t.Goal,
		"acceptance_criteria": t.AcceptanceCriteria,
		"goal_status":         t.GoalStatus,
		"network_allowlist":   astraAgentTaskAllowlist(t),
		"status":              t.Status,
		"result":              t.Result,
		"error":               t.Error,
		"artifacts":           arts,
		"step_count":          t.StepCount,
		"cost_quota":          t.CostQuota,
		"max_steps":           t.MaxSteps,
		"max_cost_quota":      t.MaxCostQuota,
		"priority":            t.Priority,
		"queue_weight":        t.QueueWeight,
		"resume_count":        t.ResumeCount,
		"followups":           astraAgentFollowupPrompts(t.Prompt),
		"attachments":         astraAgentAttachmentMetaDTO(astraAgentTaskAttachments(t)),
		"granted_tools":       astraAgentTaskGrantedTools(t),
		"plan":                plan,
		"can_resume":          astraAgentTaskCanResume(t),
		"can_followup":        astraAgentTaskCanFollowup(t),
		"trace":               astraAgentTraceSummary(t, steps),
		"verification":        astraAgentVerificationDTO(t.VerificationJson),
		"created_at":          t.CreatedAt,
		"updated_at":          t.UpdatedAt,
		"started_at":          t.StartedAt,
		"finished_at":         t.FinishedAt,
	}
	h["trusted_hooks_digest"] = t.TrustedHooksDigest
	h["user_id"] = t.UserId
	if creator, _ := astraAgentUserDisplayName(t.UserId); creator != "" {
		h["creator_name"] = creator
	}
	if t.ProjectId > 0 {
		if p, _ := model.GetAstraAgentProjectById(t.ProjectId); p != nil {
			h["project_name"] = p.Name
			h["project_team_id"] = p.TeamId
		}
	}
	if withSteps {
		h["steps"] = steps
		if subs := model.ListAstraAgentSubtasks(t.Id); len(subs) > 0 {
			out := make([]map[string]any, 0, len(subs))
			for _, sub := range subs {
				if sub == nil {
					continue
				}
				subSteps := []astraAgentStep{}
				if sub.StepsJson != "" {
					_ = json.Unmarshal([]byte(sub.StepsJson), &subSteps)
				}
				files := []string{}
				if sub.FilesJson != "" {
					_ = json.Unmarshal([]byte(sub.FilesJson), &files)
				}
				conflicts := []string{}
				if sub.ConflictsJson != "" {
					_ = json.Unmarshal([]byte(sub.ConflictsJson), &conflicts)
				}
				role := sub.Role
				if role == "" {
					role = "general"
				}
				out = append(out, map[string]any{
					"id":            sub.Id,
					"prompt":        sub.Prompt,
					"role":          role,
					"role_label":    astraAgentSubagentRoleLabel(role),
					"mode":          sub.Mode,
					"status":        sub.Status,
					"result":        sub.Result,
					"error":         sub.Error,
					"step_count":    sub.StepCount,
					"steps":         subSteps,
					"isolated":      sub.Isolated,
					"background":    sub.Background,
					"workflow":      sub.Workflow,
					"phase":         sub.Phase,
					"changed_files": sub.ChangedFiles,
					"files":         files,
					"conflicts":     conflicts,
					"duration_ms":   sub.DurationMs,
					"created_at":    sub.CreatedAt,
					"finished_at":   sub.FinishedAt,
				})
			}
			h["subtasks"] = out
		}
	}
	if t.Status == "waiting_approval" {
		if pa := astraAgentPendingApprovalFromTask(t); pa != nil {
			h["pending_approval"] = astraAgentPendingApprovalDTO(pa)
		}
	}
	if ws, ok := astraAgentTaskWorkspace(t); ok {
		if hooks, digest, events, err := astraAgentProjectHooks(ws); err == nil && digest != "" {
			h["project_hooks"] = map[string]any{
				"digest":  digest,
				"count":   len(hooks),
				"events":  events,
				"trusted": astraAgentProjectHooksTrusted(digest, t.TrustedHooksDigest),
			}
		}
	}
	return h
}

// astraAgentAccessByok 解析前端显式选择的模型接入方式：
// "site" 使用站内余额；"provider" 使用用户自己的中转与 API Key；留空保持旧客户端“存在配置即 BYOK”的兼容行为。
func astraAgentAccessByok(accessMode string, provider *model.AstraAgentProvider) (bool, string) {
	switch strings.ToLower(strings.TrimSpace(accessMode)) {
	case "":
		return provider != nil, ""
	case "site", "balance", "station":
		return false, ""
	case "provider", "byok", "key", "own":
		if provider == nil {
			return false, "还没有配置模型接入，请先填写接口地址和 API Key，或改用站内余额"
		}
		return true, ""
	default:
		return false, "接入方式无效，可选 site（站内余额）或 provider（自带密钥）"
	}
}

// astraAgentValidateUserGroup 校验当前用户所在分组是否允许选择目标分组，
// 避免客户端绕过令牌创建接口直接要求服务端创建高权限/内部组令牌。
func astraAgentValidateUserGroup(userId int, group string) error {
	userGroup, err := model.GetUserGroup(userId, false)
	if err != nil {
		return fmt.Errorf("无法确认账号分组，请稍后重试")
	}
	if !service.IsUserSelectableGroup(userGroup, group) {
		return fmt.Errorf("当前账号无权使用该分组，请重新选择")
	}
	return nil
}

// AstraAgentPreview 执行前评估：预计步骤、费用、工具和余额，需用户确认后才创建任务。
func AstraAgentPreview(c *gin.Context) {
	userId := c.GetInt("id")
	if userId == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	var req struct {
		Prompt     string `json:"prompt"`
		Model      string `json:"model"`
		Group      string `json:"group"`
		AccessMode string `json:"access_mode"`
	}
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	req.Prompt = strings.TrimSpace(req.Prompt)
	req.Model = strings.TrimSpace(req.Model)
	req.Group = strings.TrimSpace(req.Group)
	if req.Prompt == "" || utf8.RuneCountInString(req.Prompt) > 4000 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "任务描述不能为空，且不超过 4000 字"})
		return
	}
	provider, _ := model.GetAstraAgentProvider(userId)
	byok, modeMsg := astraAgentAccessByok(req.AccessMode, provider)
	if modeMsg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": modeMsg})
		return
	}
	if byok {
		if req.Model == "" && provider != nil {
			req.Model = strings.TrimSpace(provider.Model)
		}
		if req.Model == "" {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "还没有选择模型，请先在模型接入中识别并选择模型"})
			return
		}
		est := &astraAgentEstimateData{
			Free: false, Byok: true, EstSteps: 8, MaxSteps: astraAgentPaidMaxSteps,
			Tools:      astraAgentModeAllowedToolNames(astraAgentModeBuild),
			Note:       "使用你自行配置的中转接口和 API Key 执行；实际费用由该中转站按 tokens 结算，与Astra站内余额无关。",
			BalanceCNY: 0, EnoughBalance: true,
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "data": est})
		return
	}
	if req.Model == "" || req.Group == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请先选择执行任务的模型"})
		return
	}
	if err := astraAgentValidateUserGroup(userId, req.Group); err != nil {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": err.Error()})
		return
	}
	est, err := astraAgentEstimateInfo(req.Prompt, req.Model, req.Group)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	if est.Free {
		if msg, blocked := astraAgentFreeModelBlocked(req.Model); blocked {
			c.JSON(http.StatusTooManyRequests, gin.H{"success": false, "message": msg})
			return
		}
	}
	q, _ := model.GetUserQuota(userId, true)
	balanceCNY := float64(q) / astraAgentQuotaPerCNY
	estQuota := int64(math.Ceil(est.EstCostCNY * astraAgentQuotaPerCNY))
	enough := est.Free || int64(q) >= estQuota
	est.BalanceCNY = math.Round(balanceCNY*100) / 100
	est.EnoughBalance = enough
	c.JSON(http.StatusOK, gin.H{"success": true, "data": est})
}

// AstraAgentCreateTask 创建 Agent 任务（需确认并提供金额上限；进入队列由独立 worker 执行）。
func AstraAgentCreateTask(c *gin.Context) {
	userId := c.GetInt("id")
	if userId == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	var req struct {
		Prompt           string                 `json:"prompt"`
		Model            string                 `json:"model"`
		Group            string                 `json:"group"`
		AccessMode       string                 `json:"access_mode"`
		PermissionMode   string                 `json:"permission_mode"`
		Title            string                 `json:"title"`
		Confirmed        bool                   `json:"confirmed"`
		MaxCost          float64                `json:"max_cost"`
		ProjectId        int                    `json:"project_id"`
		Branch           string                 `json:"branch"`
		GoalMode         bool                   `json:"goal_mode"`
		Goal             string                 `json:"goal"`
		Acceptance       string                 `json:"acceptance_criteria"`
		NetworkAllowlist []string               `json:"network_allowlist"`
		SpecId           int                    `json:"spec_id"`
		IdempotencyKey   string                 `json:"idempotency_key"`
		Attachments      []astraAgentAttachment `json:"attachments"`
	}
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	req.Prompt = strings.TrimSpace(req.Prompt)
	req.Model = strings.TrimSpace(req.Model)
	req.Group = strings.TrimSpace(req.Group)
	atts, attErr := astraAgentSanitizeAttachments(req.Attachments, 0)
	if attErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": attErr.Error()})
		return
	}
	if req.Prompt == "" && len(atts) > 0 {
		req.Prompt = "请阅读并处理我附带的文件"
	}
	if req.Prompt == "" || utf8.RuneCountInString(req.Prompt) > 4000 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "任务描述不能为空，且不超过 4000 字"})
		return
	}
	req.IdempotencyKey = strings.TrimSpace(req.IdempotencyKey)
	if req.IdempotencyKey != "" {
		if len(req.IdempotencyKey) > 128 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "idempotency_key 不能超过 128 字符"})
			return
		}
		validKey := true
		for _, r := range req.IdempotencyKey {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.' || r == ':' {
				continue
			}
			validKey = false
			break
		}
		if !validKey {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "idempotency_key 只能包含字母、数字、_ - . :"})
			return
		}
		if existing := model.GetAstraAgentTaskByIdempotencyKey(userId, req.IdempotencyKey); existing != nil {
			c.JSON(http.StatusOK, gin.H{"success": true, "data": astraTaskDTO(existing, true), "idempotent_replayed": true})
			return
		}
	}
	provider, _ := model.GetAstraAgentProvider(userId)
	byok, modeMsg := astraAgentAccessByok(req.AccessMode, provider)
	if modeMsg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": modeMsg})
		return
	}
	if byok {
		if req.Model == "" && provider != nil {
			req.Model = strings.TrimSpace(provider.Model)
		}
		if req.Model == "" {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "还没有选择模型，请先在模型接入中识别并选择模型"})
			return
		}
		req.Group = "provider"
	} else if req.Model == "" || req.Group == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请先选择执行任务的模型"})
		return
	} else if err := astraAgentValidateUserGroup(userId, req.Group); err != nil {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": err.Error()})
		return
	}
	req.Goal = strings.TrimSpace(req.Goal)
	req.Acceptance = strings.TrimSpace(req.Acceptance)
	if len(req.NetworkAllowlist) > 40 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "任务级网络白名单条目过多"})
		return
	}
	networkAllowlist, nerr := egressauth.NormalizeDomains(req.NetworkAllowlist)
	if nerr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "网络白名单：" + nerr.Error()})
		return
	}
	networkAllowlistJson := ""
	if len(networkAllowlist) > 0 {
		raw, _ := json.Marshal(networkAllowlist)
		networkAllowlistJson = string(raw)
	}
	goalMode := req.GoalMode || req.Goal != "" || req.Acceptance != ""
	if goalMode {
		if req.Goal == "" {
			req.Goal = req.Prompt
		}
		if utf8.RuneCountInString(req.Goal) > 4000 || utf8.RuneCountInString(req.Acceptance) > 4000 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Goal 目标和验收标准均不能超过 4000 字"})
			return
		}
	}
	permissionMode, modeOK := astraAgentNormalizePermissionMode(req.PermissionMode)
	if !modeOK {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "权限模式无效，可选 plan（只读分析）/ edit（文件编辑）/ build（完整执行）/ guarded（写操作与代码执行逐次审批）/ yolo（自动批准）"})
		return
	}
	if !req.Confirmed {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请先确认任务步骤、工具和费用上限"})
		return
	}
	var est *astraAgentEstimateData
	if byok {
		est = &astraAgentEstimateData{Byok: true, MaxSteps: astraAgentPaidMaxSteps, EnoughBalance: true}
	} else {
		var eerr error
		est, eerr = astraAgentEstimateInfo(req.Prompt, req.Model, req.Group)
		if eerr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": eerr.Error()})
			return
		}
	}
	isFree := est.Free
	if isFree && !byok {
		if msg, blocked := astraAgentFreeModelBlocked(req.Model); blocked {
			c.JSON(http.StatusTooManyRequests, gin.H{"success": false, "message": msg})
			return
		}
	}
	maxCost := req.MaxCost
	maxCostQuota := int64(0)
	if !isFree && !byok {
		if maxCost == 0 {
			maxCost = astraAgentDefaultMaxCostCNY
		}
		if maxCost < 0.5 || maxCost > astraAgentMaxCostCNY {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "单任务金额上限需在 ¥0.5 到 ¥20 之间"})
			return
		}
		maxCost = math.Round(maxCost*100) / 100
		maxCostQuota = int64(math.Ceil(maxCost * astraAgentQuotaPerCNY))
		q, _ := model.GetUserQuota(userId, true)
		estQuota := int64(math.Ceil(est.EstCostCNY * astraAgentQuotaPerCNY))
		if q <= 0 || int64(q) < estQuota {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "余额不足：本次任务预估约 ¥" + strconv.FormatFloat(est.EstCostCNY, 'f', 2, 64) + "，请先充值或换免费模型"})
			return
		}
	}
	var project *model.AstraAgentProject
	if req.ProjectId < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "项目参数无效"})
		return
	}
	if req.ProjectId > 0 {
		var projectRole string
		project, projectRole = model.GetAstraAgentProjectAccess(req.ProjectId, userId)
		if project == nil || projectRole == "" {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "项目不存在或无权访问"})
			return
		}
		if model.AstraAgentTeamRoleRank(projectRole) < 2 {
			c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只读成员不能在团队项目中创建任务"})
			return
		}
		if !astraAgentProjectWorkspaceAlive(project) {
			c.JSON(http.StatusConflict, gin.H{"success": false, "message": "项目工作区不存在或已丢失，请重新创建项目"})
			return
		}
		if msg := astraAgentTeamQuotaBlocked(project); msg != "" {
			c.JSON(http.StatusConflict, gin.H{"success": false, "message": msg})
			return
		}
	} else if strings.TrimSpace(req.Branch) != "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "未绑定项目时不能指定分支"})
		return
	}
	var linkedSpec *model.AstraAgentSpec
	if req.SpecId < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Spec 参数无效"})
		return
	}
	if req.SpecId > 0 {
		if project == nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "关联 Spec 前必须先选择项目"})
			return
		}
		sp, serr := model.GetAstraAgentSpec(req.SpecId)
		if serr != nil || sp == nil || sp.ProjectId != project.Id {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Spec 不存在或不属于当前项目"})
			return
		}
		if sp.Status != "approved" {
			c.JSON(http.StatusConflict, gin.H{"success": false, "message": "Spec 尚未审批通过，请先在项目面板审批后再执行"})
			return
		}
		linkedSpec = sp
		if strings.TrimSpace(req.Goal) == "" {
			req.Goal = "实现需求《" + sp.Title + "》"
			if strings.TrimSpace(sp.Requirements) != "" {
				req.Goal += "：" + strings.TrimSpace(sp.Requirements)
			}
		}
		if strings.TrimSpace(sp.Acceptance) != "" {
			if strings.TrimSpace(req.Acceptance) == "" {
				req.Acceptance = strings.TrimSpace(sp.Acceptance)
			} else {
				req.Acceptance = strings.TrimSpace(sp.Acceptance) + "\n" + strings.TrimSpace(req.Acceptance)
			}
		}
		goalMode = true
		req.GoalMode = true
		if utf8.RuneCountInString(req.Goal) > 4000 {
			req.Goal = string([]rune(req.Goal)[:3999]) + "…"
		}
		if utf8.RuneCountInString(req.Acceptance) > 4000 {
			req.Acceptance = string([]rune(req.Acceptance)[:3999]) + "…"
		}
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = req.Prompt
		if project != nil {
			title = project.Name + "：" + req.Prompt
		}
	}
	if utf8.RuneCountInString(title) > 40 {
		title = string([]rune(title)[:40]) + "…"
	}
	attsRaw, _ := json.Marshal(atts)
	now := common.GetTimestamp()
	quotaBefore, _ := model.GetUserQuota(userId, true)
	priority := 1
	maxSteps := astraAgentPaidMaxSteps
	if isFree {
		priority = 0
		maxSteps = astraAgentFreeMaxSteps
	}
	route := astraAgentResolveRoute(req.Model, req.Group, req.Prompt, est.EstSteps, isFree, byok)
	task := &model.AstraAgentTask{
		UserId:               userId,
		IdempotencyKey:       req.IdempotencyKey,
		Title:                title,
		Prompt:               req.Prompt,
		Model:                req.Model,
		Group:                req.Group,
		RouteJson:            astraAgentRouteJSON(route),
		ProjectId:            req.ProjectId,
		SpecId:               req.SpecId,
		PermissionMode:       permissionMode,
		Status:               "queued",
		StepsJson:            "[]",
		AttachmentsJson:      string(attsRaw),
		QuotaBefore:          int64(quotaBefore),
		QuotaAfter:           int64(quotaBefore),
		MaxSteps:             maxSteps,
		MaxCostQuota:         maxCostQuota,
		Priority:             priority,
		QueueWeight:          astraAgentQueueWeightInteractive,
		Confirmed:            true,
		GoalMode:             goalMode,
		Goal:                 req.Goal,
		AcceptanceCriteria:   req.Acceptance,
		GoalStatus:           map[bool]string{true: "pending", false: ""}[goalMode],
		NetworkAllowlistJson: networkAllowlistJson,
		CreatedAt:            now,
		UpdatedAt:            now,
		LastProgressAt:       now,
	}
	var setup *astraAgentBranchSetup
	if project != nil {
		astraAgentProjectBranchOpsMu.Lock()
		var berr error
		setup, berr = astraAgentSetupTaskBranch(project, req.Branch)
		if berr != nil {
			astraAgentProjectBranchOpsMu.Unlock()
			var herr *astraAgentBranchHTTPError
			if errors.As(berr, &herr) {
				c.JSON(herr.Status, gin.H{"success": false, "message": herr.Message})
			} else {
				c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "准备工作分支失败：" + berr.Error()})
			}
			return
		}
		astraAgentApplyBranchFields(task, setup)
	}
	activeLimit := model.AstraAgentUserMaxActiveTasks(userId)
	created, err := model.CreateAstraAgentTaskWithActiveLimit(task, activeLimit)
	if project != nil {
		astraAgentProjectBranchOpsMu.Unlock()
	}
	if err != nil {
		if project != nil {
			astraAgentCleanupPreparedBranch(project, setup)
		}
		if errors.Is(err, model.ErrAstraAgentDailyTaskLimit) {
			c.JSON(http.StatusTooManyRequests, gin.H{"success": false, "message": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "任务创建失败：" + err.Error()})
		return
	}
	if !created {
		if project != nil {
			astraAgentCleanupPreparedBranch(project, setup)
		}
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": fmt.Sprintf("最多同时保留 %d 个 Agent 任务在排队或运行，请等其中一个结束或先停止一个", activeLimit)})
		return
	}
	if linkedSpec != nil {
		model.IncrementAstraAgentSpecTaskCount(linkedSpec.Id)
	}
	if project != nil {
		_ = model.UpdateAstraAgentProjectById(project.Id, map[string]any{"last_task_at": now, "updated_at": now})
		if project.TeamId > 0 {
			astraAgentTeamAudit(c, project.TeamId, userId, "task.create", "task", task.Id, "在团队项目「"+project.Name+"」创建任务")
		}
	}
	if !byok {
		tok, terr := astraAgentCreateTaskToken(task)
		if terr != nil {
			_ = model.UpdateAstraAgentTask(task.Id, map[string]any{
				"status":      "failed",
				"error":       "创建任务令牌失败",
				"finished_at": now,
				"updated_at":  now,
			})
			if project != nil && setup != nil && setup.Worktree != "" {
				astraAgentCleanupPreparedBranch(project, setup)
				_ = model.UpdateAstraAgentTaskMergeFields(task.Id, map[string]any{"worktree": "", "merge_status": ""})
			}
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "任务创建失败：无法创建任务令牌"})
			return
		}
		_ = model.UpdateAstraAgentTask(task.Id, map[string]any{"token_id": tok.Id})
		task.TokenId = tok.Id
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraTaskDTO(task, true)})
}

// AstraAgentListTasks 列出当前用户的 Agent 任务。
func AstraAgentListTasks(c *gin.Context) {
	userId := c.GetInt("id")
	limit := 30
	if raw := c.Query("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			if n > 100 {
				n = 100
			}
			limit = n
		}
	}
	list, err := model.ListAstraAgentTasksAccessible(userId, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取任务列表失败"})
		return
	}
	items := make([]gin.H, 0, len(list))
	for _, t := range list {
		items = append(items, astraTaskDTO(t, false))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"tasks": items}})
}

// AstraAgentGetTask 查看单个任务详情（含步骤明细）。
func AstraAgentGetTask(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	t, err := model.GetAstraAgentTask(id, userId)
	if err != nil || t == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	out := astraTaskDTO(t, true)
	out["comment_count"] = model.CountAstraAgentTaskComments(t.Id)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": out})
}

// AstraAgentStopTask 停止排队或运行中的 Agent 任务（只扣实际已发生的消耗）。
func AstraAgentStopTask(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	t, err := model.GetAstraAgentTask(id, userId)
	if err != nil || t == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	if !astraAgentCanWriteTask(t, userId) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只读成员不能停止任务"})
		return
	}
	if t.Status == "queued" || t.Status == "running" || t.Status == "waiting_approval" {
		astraAgentCancelLocal(id)
		astraAgentCancelBackgroundSubtasks(id)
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
		ok, err := model.UpdateAstraAgentTaskIfActiveAny(id, map[string]any{
			"status":                "stopped",
			"error":                 "已手动停止",
			"cost_quota":            cost,
			"finished_at":           now,
			"updated_at":            now,
			"worker_id":             "",
			"lease_until":           0,
			"pending_approval_json": "",
		})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "停止任务失败，请稍后重试"})
			return
		}
		if ok {
			if t.TokenId > 0 {
				if tok, e := model.GetTokenById(t.TokenId); e == nil && tok != nil {
					_ = tok.Delete()
				}
			}
			t.Status = "stopped"
			t.Error = "已手动停止"
			t.CostQuota = cost
			t.FinishedAt = now
			t.PendingApprovalJson = ""
			astraAgentEventPublish(id)
			astraTraceEvent(id, "task_stopped", map[string]any{"by": "user", "step_count": t.StepCount}, 0)
			astraAgentAuditTaskAction(c, t, "task.stop", "停止任务")
			go astraAgentDispatchUserWebhooks(userId, id, "task.stopped", nil)
		} else if fresh, e := model.GetAstraAgentTask(id, userId); e == nil && fresh != nil {
			// 任务在读取后已经被 worker 正常收尾，返回最新状态，不覆盖结果。
			t = fresh
		}
	}
	out := astraTaskDTO(t, true)
	out["comment_count"] = model.CountAstraAgentTaskComments(t.Id)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": out})
}

// AstraAgentDownloadArtifact 下载 Agent 产物文件。
func AstraAgentDownloadArtifact(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	t, err := model.GetAstraAgentTask(id, userId)
	if err != nil || t == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	name, nameErr := astraAgentArtifactValidName(c.Param("name"))
	if nameErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "文件名无效"})
		return
	}
	full := filepath.Join(astraAgentArtifactRoot, strconv.Itoa(t.Id), name)
	// Lstat 不跟随符号链接，只允许下载普通产物文件。
	if st, err := os.Lstat(full); err != nil || !st.Mode().IsRegular() {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "文件不存在"})
		return
	}
	c.FileAttachment(full, name)
}

// 兼容旧引用；时间统一取服务端时间戳。
var _ = time.Now
