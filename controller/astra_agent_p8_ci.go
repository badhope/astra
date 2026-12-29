package controller

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

const astraAgentCITokenPrefix = "astraci_"

// astraAgentIsCIToken 判断令牌是否是项目 CI 令牌（astraci_ 前缀）。
func astraAgentIsCIToken(raw string) bool {
	return strings.HasPrefix(strings.TrimSpace(raw), astraAgentCITokenPrefix)
}

func astraAgentCITokenPlain() string {
	return astraAgentCITokenPrefix + astraAgentRandomHex(24)
}

func astraAgentCITokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func astraAgentCITokenDisplayPrefix(token string) string {
	if len(token) > 12 {
		return token[:12]
	}
	return token
}

func astraAgentCITokenManageable(t *model.AstraAgentCIToken, userId int) bool {
	if t == nil || userId <= 0 {
		return false
	}
	if t.UserId == userId {
		return true
	}
	if t.TeamId > 0 && model.AstraAgentTeamRoleRank(model.GetAstraAgentTeamRole(t.TeamId, userId)) >= 3 {
		return true
	}
	return false
}

func astraAgentCITokenDTO(t *model.AstraAgentCIToken) gin.H {
	return astraAgentCITokenDTOFor(t, 0)
}

func astraAgentCITokenDTOFor(t *model.AstraAgentCIToken, viewerId int) gin.H {
	projectName := ""
	teamName := ""
	if p, _ := model.GetAstraAgentProjectById(t.ProjectId); p != nil {
		projectName = p.Name
	}
	if t.TeamId > 0 {
		if tm, _ := model.GetAstraAgentTeam(t.TeamId); tm != nil {
			teamName = tm.Name
		}
	}
	creatorName, _ := astraAgentUserDisplayName(t.UserId)
	return gin.H{
		"id":              t.Id,
		"user_id":         t.UserId,
		"creator_name":    creatorName,
		"team_id":         t.TeamId,
		"team_name":       teamName,
		"project_id":      t.ProjectId,
		"project_name":    projectName,
		"name":            t.Name,
		"token_prefix":    t.TokenPrefix,
		"model":           t.Model,
		"group":           t.Group,
		"permission_mode": t.PermissionMode,
		"max_cost":        math.Round(float64(t.MaxCostQuota)/astraAgentQuotaPerCNY*100) / 100,
		"max_cost_quota":  t.MaxCostQuota,
		"enabled":         t.Enabled,
		"can_manage":      astraAgentCITokenManageable(t, viewerId),
		"last_used_at":    t.LastUsedAt,
		"created_at":      t.CreatedAt,
		"updated_at":      t.UpdatedAt,
	}
}

func astraAgentValidateCITokenConfig(userId int, projectId int, modelName, group, mode string, maxCost float64) (int, int, string, string, string, float64, error) {
	project, projectRole := model.GetAstraAgentProjectAccess(projectId, userId)
	if project == nil || projectRole == "" {
		return 0, 0, "", "", "", 0, errors.New("请选择一个有权限的项目工作区")
	}
	if model.AstraAgentTeamRoleRank(projectRole) < 2 {
		return 0, 0, "", "", "", 0, errors.New("只读成员不能创建 CI 令牌或定时任务")
	}
	if !astraAgentProjectWorkspaceAlive(project) {
		return 0, 0, "", "", "", 0, errors.New("项目工作区不存在或已丢失，请先重新创建项目")
	}
	defModel, defGroup := astraAgentGitDefaultRoute()
	modelName = strings.TrimSpace(modelName)
	group = strings.TrimSpace(group)
	if modelName == "" {
		modelName = defModel
	}
	if group == "" {
		group = defGroup
	}
	if _, err := astraAgentEstimateInfo("ci task", modelName, group); err != nil {
		return 0, 0, "", "", "", 0, fmt.Errorf("模型或分组不可用：%v", err)
	}
	if strings.TrimSpace(mode) == "" {
		mode = "build"
	}
	normalizedMode, ok := astraAgentNormalizePermissionMode(mode)
	if !ok {
		return 0, 0, "", "", "", 0, errors.New("权限模式无效，可选 plan / edit / build / guarded / yolo")
	}
	if maxCost == 0 {
		maxCost = astraAgentDefaultMaxCostCNY
	}
	if maxCost < 0.5 || maxCost > astraAgentMaxCostCNY {
		return 0, 0, "", "", "", 0, errors.New("单任务金额上限需在 ¥0.5 到 ¥20 之间")
	}
	maxCost = math.Round(maxCost*100) / 100
	return project.Id, project.TeamId, modelName, group, normalizedMode, maxCost, nil
}

func AstraAgentListCITokens(c *gin.Context) {
	userId := c.GetInt("id")
	list, err := model.ListAstraAgentCITokensAccessible(userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取 CI 令牌失败"})
		return
	}
	items := make([]gin.H, 0, len(list))
	for _, t := range list {
		items = append(items, astraAgentCITokenDTOFor(t, userId))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

func AstraAgentCreateCIToken(c *gin.Context) {
	userId := c.GetInt("id")
	var req struct {
		ProjectId      int     `json:"project_id"`
		Name           string  `json:"name"`
		Model          string  `json:"model"`
		Group          string  `json:"group"`
		PermissionMode string  `json:"permission_mode"`
		MaxCost        float64 `json:"max_cost"`
	}
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	pid, teamId, modelName, group, mode, maxCost, err := astraAgentValidateCITokenConfig(userId, req.ProjectId, req.Model, req.Group, req.PermissionMode, req.MaxCost)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	if existing, _ := model.ListAstraAgentCITokensAccessible(userId); len(existing) >= 100 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "CI 令牌数量已达上限（100 个），请先删除不用的令牌"})
		return
	}
	token := astraAgentCITokenPlain()
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "CI / MCP 令牌"
	}
	if utf8.RuneCountInString(name) > 80 {
		name = string([]rune(name)[:80])
	}
	now := common.GetTimestamp()
	row := &model.AstraAgentCIToken{
		UserId: userId, TeamId: teamId, ProjectId: pid, Name: name,
		TokenHash: astraAgentCITokenHash(token), TokenPrefix: astraAgentCITokenDisplayPrefix(token),
		Model: modelName, Group: group, PermissionMode: mode,
		MaxCostQuota: int64(math.Ceil(maxCost * astraAgentQuotaPerCNY)),
		Enabled:      true, CreatedAt: now, UpdatedAt: now,
	}
	if err := model.CreateAstraAgentCIToken(row); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "创建 CI 令牌失败：" + err.Error()})
		return
	}
	if teamId > 0 {
		astraAgentTeamAudit(c, teamId, userId, "ci_token.create", "ci_token", row.Id, "创建团队 CI 令牌："+name)
	}
	data := astraAgentCITokenDTOFor(row, userId)
	data["token"] = token
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

func AstraAgentUpdateCIToken(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	row, err := model.GetAstraAgentCITokenById(id)
	if err != nil || row == nil || !astraAgentCITokenManageable(row, userId) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "CI 令牌不存在或无权管理"})
		return
	}
	raw, rerr := io.ReadAll(io.LimitReader(c.Request.Body, astraAgentMaxRequestBytes))
	if rerr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求内容过大"})
		return
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	var sent map[string]json.RawMessage
	_ = json.Unmarshal(raw, &sent)
	has := func(k string) bool { _, ok := sent[k]; return ok }
	var req struct {
		Name           string   `json:"name"`
		Model          string   `json:"model"`
		Group          string   `json:"group"`
		PermissionMode string   `json:"permission_mode"`
		MaxCost        *float64 `json:"max_cost"`
		Enabled        *bool    `json:"enabled"`
	}
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	if !has("name") {
		req.Name = row.Name
	}
	if !has("model") {
		req.Model = row.Model
	}
	if !has("group") {
		req.Group = row.Group
	}
	if !has("permission_mode") {
		req.PermissionMode = row.PermissionMode
	}
	maxCost := float64(row.MaxCostQuota) / astraAgentQuotaPerCNY
	if req.MaxCost != nil {
		maxCost = *req.MaxCost
	}
	_, teamId, modelName, group, mode, maxCost, err := astraAgentValidateCITokenConfig(userId, row.ProjectId, req.Model, req.Group, req.PermissionMode, maxCost)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		row.Name = astraAgentTruncateRunes(strings.TrimSpace(req.Name), 80)
	}
	row.TeamId = teamId
	row.Model = modelName
	row.Group = group
	row.PermissionMode = mode
	row.MaxCostQuota = int64(math.Ceil(maxCost * astraAgentQuotaPerCNY))
	if req.Enabled != nil {
		row.Enabled = *req.Enabled
	}
	row.UpdatedAt = common.GetTimestamp()
	if err := model.UpdateAstraAgentCIToken(row); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存 CI 令牌失败"})
		return
	}
	if row.TeamId > 0 {
		astraAgentTeamAudit(c, row.TeamId, userId, "ci_token.update", "ci_token", row.Id, "更新团队 CI 令牌："+row.Name)
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraAgentCITokenDTOFor(row, userId)})
}

func AstraAgentRotateCIToken(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	row, err := model.GetAstraAgentCITokenById(id)
	if err != nil || row == nil || !astraAgentCITokenManageable(row, userId) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "CI 令牌不存在或无权管理"})
		return
	}
	token := astraAgentCITokenPlain()
	row.TokenHash = astraAgentCITokenHash(token)
	row.TokenPrefix = astraAgentCITokenDisplayPrefix(token)
	row.UpdatedAt = common.GetTimestamp()
	if err := model.UpdateAstraAgentCIToken(row); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "轮换 CI 令牌失败"})
		return
	}
	if row.TeamId > 0 {
		astraAgentTeamAudit(c, row.TeamId, userId, "ci_token.rotate", "ci_token", row.Id, "轮换团队 CI 令牌："+row.Name)
	}
	data := astraAgentCITokenDTOFor(row, userId)
	data["token"] = token
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

func AstraAgentDeleteCIToken(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	row, err := model.GetAstraAgentCITokenById(id)
	if err != nil || row == nil || !astraAgentCITokenManageable(row, userId) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "CI 令牌不存在或无权管理"})
		return
	}
	ok, derr := model.DeleteAstraAgentCIToken(id, row.UserId)
	if derr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "删除 CI 令牌失败"})
		return
	}
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "CI 令牌不存在"})
		return
	}
	if row.TeamId > 0 {
		astraAgentTeamAudit(c, row.TeamId, userId, "ci_token.delete", "ci_token", row.Id, "删除团队 CI 令牌："+row.Name)
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"deleted": true}})
}

func astraAgentExtractToken(c *gin.Context) string {
	auth := strings.TrimSpace(c.GetHeader("Authorization"))
	if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	if v := strings.TrimSpace(c.GetHeader("X-CI-Token")); v != "" {
		return v
	}
	if v := strings.TrimSpace(c.GetHeader("X-API-Key")); v != "" {
		return v
	}
	return ""
}

func astraAgentLookupCIToken(raw string) (*model.AstraAgentCIToken, *model.User, string) {
	raw = strings.TrimSpace(raw)
	if !astraAgentIsCIToken(raw) {
		return nil, nil, "缺少或无效的 CI 令牌"
	}
	row, err := model.GetAstraAgentCITokenByHash(astraAgentCITokenHash(raw))
	if err != nil || row == nil {
		return nil, nil, "CI 令牌无效或已删除"
	}
	if !row.Enabled {
		return nil, nil, "CI 令牌已停用"
	}
	user, err := model.GetUserById(row.UserId, true)
	if err != nil || user == nil || user.Status != 1 {
		return nil, nil, "令牌所属用户不存在或已停用"
	}
	return row, user, ""
}

// AstraAgentCITokenAuth 用于 /api/astra/agent/ci/* 的 CI/CD 令牌鉴权。
func AstraAgentCITokenAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		row, user, msg := astraAgentLookupCIToken(astraAgentExtractToken(c))
		if msg != "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"success": false, "message": msg})
			return
		}
		now := common.GetTimestamp()
		if now-row.LastUsedAt >= 60 {
			model.TouchAstraAgentCIToken(row.Id, now)
			row.LastUsedAt = now
		}
		c.Set("id", user.Id)
		c.Set("ci_token_id", row.Id)
		c.Set("ci_project_id", row.ProjectId)
		c.Set("ci_token_name", row.Name)
		c.Set("ci_token_model", row.Model)
		c.Set("ci_token_group", row.Group)
		c.Set("ci_permission_mode", row.PermissionMode)
		c.Set("ci_max_cost_quota", row.MaxCostQuota)
		c.Next()
	}
}

type astraAgentAutoTaskSpec struct {
	UserId          int
	ProjectId       int
	Branch          string
	StartRef        string
	ReuseWorktree   string
	Title           string
	Prompt          string
	Model           string
	Group           string
	PermissionMode  string
	MaxCostQuotaCap int64
	QueueWeight     int
	GoalMode        bool
	Goal            string
	Acceptance      string
}

// astraAgentNormalizeGoalFields 统一 Goal 验收字段：显式 goal_mode 或填写了目标/验收标准
// 任一字段即开启 Goal 模式，目标缺省回退为任务描述，并限制长度。
func astraAgentNormalizeGoalFields(goalMode bool, goal, acceptance, prompt string) (bool, string, string, error) {
	goal = strings.TrimSpace(goal)
	acceptance = strings.TrimSpace(acceptance)
	goalMode = goalMode || goal != "" || acceptance != ""
	if !goalMode {
		return false, "", "", nil
	}
	if goal == "" {
		goal = prompt
	}
	if utf8.RuneCountInString(goal) > 4000 || utf8.RuneCountInString(acceptance) > 4000 {
		return false, "", "", errors.New("Goal 目标和验收标准均不能超过 4000 字")
	}
	return true, goal, acceptance, nil
}

// astraAgentCreateAutomationTask 构造并创建自动化任务（CI / 定时任务共用）。
func astraAgentCreateAutomationTask(spec astraAgentAutoTaskSpec) (*model.AstraAgentTask, error) {
	user, _ := model.GetUserById(spec.UserId, true)
	if user == nil || user.Status != 1 {
		return nil, &astraAgentGitTaskSkipError{Reason: "任务所属用户不存在或已被停用"}
	}
	project, projectRole := model.GetAstraAgentProjectAccess(spec.ProjectId, spec.UserId)
	if project == nil || projectRole == "" {
		return nil, &astraAgentGitTaskSkipError{Reason: "绑定项目不存在或无权访问"}
	}
	if model.AstraAgentTeamRoleRank(projectRole) < 2 {
		return nil, &astraAgentGitTaskSkipError{Reason: "只读成员不能在团队项目中创建任务"}
	}
	if !astraAgentProjectWorkspaceAlive(project) {
		return nil, &astraAgentGitTaskSkipError{Reason: "项目工作区不存在或已丢失"}
	}
	prompt := strings.TrimSpace(spec.Prompt)
	if prompt == "" || utf8.RuneCountInString(prompt) > 4000 {
		return nil, &astraAgentGitTaskSkipError{Reason: "任务描述不能为空，且不超过 4000 字"}
	}
	modelName := strings.TrimSpace(spec.Model)
	group := strings.TrimSpace(spec.Group)
	if modelName == "" || group == "" {
		defModel, defGroup := astraAgentGitDefaultRoute()
		if modelName == "" {
			modelName = defModel
		}
		if group == "" {
			group = defGroup
		}
	}
	if err := astraAgentValidateUserGroup(spec.UserId, group); err != nil {
		return nil, &astraAgentGitTaskSkipError{Reason: err.Error()}
	}
	est, err := astraAgentEstimateInfo(prompt, modelName, group)
	if err != nil {
		return nil, err
	}
	isFree := est.Free
	if isFree {
		if msg, blocked := astraAgentFreeModelBlocked(modelName); blocked {
			return nil, &astraAgentGitTaskSkipError{Reason: msg}
		}
	}
	maxCostQuota := int64(0)
	if !isFree {
		q, _ := model.GetUserQuota(spec.UserId, true)
		estQuota := int64(math.Ceil(est.EstCostCNY * astraAgentQuotaPerCNY))
		if q <= 0 || int64(q) < estQuota {
			return nil, &astraAgentGitTaskSkipError{Reason: "账户余额不足以发起任务，请先充值或换免费模型"}
		}
		capQuota := spec.MaxCostQuotaCap
		if capQuota <= 0 {
			capQuota = int64(math.Ceil(astraAgentDefaultMaxCostCNY * astraAgentQuotaPerCNY))
		}
		maxCostQuota = capQuota
	}
	if msg := astraAgentTeamQuotaBlocked(project); msg != "" {
		return nil, &astraAgentGitTaskSkipError{Reason: msg}
	}
	goalMode, goal, acceptance, gerr := astraAgentNormalizeGoalFields(spec.GoalMode, spec.Goal, spec.Acceptance, prompt)
	if gerr != nil {
		return nil, &astraAgentGitTaskSkipError{Reason: gerr.Error()}
	}
	mode, ok := astraAgentNormalizePermissionMode(spec.PermissionMode)
	if !ok {
		mode = "build"
	}
	title := strings.TrimSpace(spec.Title)
	if title == "" {
		title = prompt
	}
	title = astraAgentTruncateRunes(title, 40)
	now := common.GetTimestamp()
	quotaBefore, _ := model.GetUserQuota(spec.UserId, true)
	priority := 1
	maxSteps := astraAgentPaidMaxSteps
	if isFree {
		priority = 0
		maxSteps = astraAgentFreeMaxSteps
	}
	route := astraAgentResolveRoute(modelName, group, prompt, est.EstSteps, isFree, false)
	astraAgentProjectBranchOpsMu.Lock()
	var setup *astraAgentBranchSetup
	var berr error
	cleanupOnFail := true
	if strings.TrimSpace(spec.ReuseWorktree) != "" {
		branch, base, nerr := astraAgentNormalizeTaskBranch(project, spec.Branch)
		if nerr != nil || branch == base {
			astraAgentProjectBranchOpsMu.Unlock()
			return nil, &astraAgentGitTaskSkipError{Reason: "复用工作树必须指定非默认分支"}
		}
		if busy := astraAgentFindActiveTaskOnBranch(project, branch, 0); busy != nil {
			astraAgentProjectBranchOpsMu.Unlock()
			return nil, &astraAgentGitTaskSkipError{Reason: fmt.Sprintf("分支 %s 有进行中的任务（任务 #%d），请等待完成或先停止", branch, busy.Id)}
		}
		if defBusy := astraAgentFindActiveTaskOnBranch(project, base, 0); defBusy != nil {
			astraAgentProjectBranchOpsMu.Unlock()
			return nil, &astraAgentGitTaskSkipError{Reason: fmt.Sprintf("默认分支 %s 有进行中的任务（任务 #%d），请等待完成后再处理冲突", base, defBusy.Id)}
		}
		wtDir, ok := astraAgentProjectWorktreePath(project, spec.ReuseWorktree)
		if !ok {
			astraAgentProjectBranchOpsMu.Unlock()
			return nil, &astraAgentGitTaskSkipError{Reason: "复用的工作树路径无效"}
		}
		if fi, e := os.Lstat(wtDir); e != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			astraAgentProjectBranchOpsMu.Unlock()
			return nil, &astraAgentGitTaskSkipError{Reason: "复用的分支工作树不存在或已被清理"}
		}
		setup = &astraAgentBranchSetup{Branch: branch, BaseBranch: base, Worktree: spec.ReuseWorktree, WorktreeDir: wtDir, MergeStatus: "pending"}
		cleanupOnFail = false
	} else {
		setup, berr = astraAgentSetupTaskBranchFromRef(project, spec.Branch, spec.StartRef)
		if berr != nil {
			astraAgentProjectBranchOpsMu.Unlock()
			return nil, &astraAgentGitTaskSkipError{Reason: berr.Error()}
		}
	}
	queueWeight := spec.QueueWeight
	if queueWeight <= 0 {
		queueWeight = astraAgentQueueWeightCI
	}
	task := &model.AstraAgentTask{
		UserId: spec.UserId, Title: title, Prompt: prompt, Model: modelName, Group: group,
		RouteJson: astraAgentRouteJSON(route), ProjectId: project.Id, PermissionMode: mode,
		Status: "queued", StepsJson: "[]", QuotaBefore: int64(quotaBefore), QuotaAfter: int64(quotaBefore),
		MaxSteps: maxSteps, MaxCostQuota: maxCostQuota, Priority: priority, QueueWeight: queueWeight, Confirmed: true,
		GoalMode: goalMode, Goal: goal, AcceptanceCriteria: acceptance,
		GoalStatus: map[bool]string{true: "pending", false: ""}[goalMode],
		CreatedAt:  now, UpdatedAt: now, LastProgressAt: now,
	}
	astraAgentApplyBranchFields(task, setup)
	activeLimit := model.AstraAgentUserMaxActiveTasks(spec.UserId)
	created, err := model.CreateAstraAgentTaskWithActiveLimit(task, activeLimit)
	if err != nil {
		if cleanupOnFail {
			astraAgentCleanupPreparedBranch(project, setup)
		}
		astraAgentProjectBranchOpsMu.Unlock()
		if errors.Is(err, model.ErrAstraAgentDailyTaskLimit) {
			return nil, &astraAgentGitTaskSkipError{Reason: err.Error()}
		}
		return nil, err
	}
	if !created {
		if cleanupOnFail {
			astraAgentCleanupPreparedBranch(project, setup)
		}
		astraAgentProjectBranchOpsMu.Unlock()
		return nil, &astraAgentGitTaskSkipError{Reason: fmt.Sprintf("最多同时保留 %d 个进行中的 Agent 任务，请稍后再试", activeLimit)}
	}
	astraAgentProjectBranchOpsMu.Unlock()
	_ = model.UpdateAstraAgentProjectById(project.Id, map[string]any{"last_task_at": now, "updated_at": now})
	if project.TeamId > 0 {
		username, _ := astraAgentUserDisplayName(spec.UserId)
		_ = model.CreateAstraAgentTeamAudit(&model.AstraAgentTeamAudit{
			TeamId: project.TeamId, UserId: spec.UserId, Username: username,
			Action: "task.create", ResourceType: "task", ResourceId: task.Id,
			Detail:    "自动化任务在团队项目「" + project.Name + "」创建：" + title,
			CreatedAt: now,
		})
	}
	tok, terr := astraAgentCreateTaskToken(task)
	if terr != nil {
		_ = model.UpdateAstraAgentTask(task.Id, map[string]any{
			"status": "failed", "error": "创建任务令牌失败", "finished_at": now, "updated_at": now,
		})
		return nil, errors.New("创建任务令牌失败")
	}
	_ = model.UpdateAstraAgentTask(task.Id, map[string]any{"token_id": tok.Id})
	task.TokenId = tok.Id
	return task, nil
}

func AstraAgentCICreateTask(c *gin.Context) {
	userId := c.GetInt("id")
	tokenId := c.GetInt("ci_token_id")
	if userId == 0 || tokenId == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请使用 CI 令牌访问"})
		return
	}
	var req struct {
		Prompt     string  `json:"prompt"`
		Title      string  `json:"title"`
		ProjectId  int     `json:"project_id"`
		Branch     string  `json:"branch"`
		MaxCost    float64 `json:"max_cost"`
		GoalMode   bool    `json:"goal_mode"`
		Goal       string  `json:"goal"`
		Acceptance string  `json:"acceptance_criteria"`
	}
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	ciProject := c.GetInt("ci_project_id")
	if req.ProjectId > 0 && req.ProjectId != ciProject {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": fmt.Sprintf("该 CI 令牌仅绑定项目 #%d，不能操作其他项目", ciProject)})
		return
	}
	capQuota := int64(c.GetInt64("ci_max_cost_quota"))
	if capQuota <= 0 {
		capQuota = int64(math.Ceil(astraAgentDefaultMaxCostCNY * astraAgentQuotaPerCNY))
	}
	if req.MaxCost > 0 {
		if req.MaxCost > float64(capQuota)/astraAgentQuotaPerCNY+0.001 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求金额上限超过 CI 令牌允许的上限"})
			return
		}
		capQuota = int64(math.Ceil(req.MaxCost * astraAgentQuotaPerCNY))
	}
	task, err := astraAgentCreateAutomationTask(astraAgentAutoTaskSpec{
		UserId: userId, ProjectId: ciProject, Branch: req.Branch, Title: req.Title, Prompt: req.Prompt,
		Model: c.GetString("ci_token_model"), Group: c.GetString("ci_token_group"),
		PermissionMode: c.GetString("ci_permission_mode"), MaxCostQuotaCap: capQuota,
		QueueWeight: astraAgentQueueWeightCI, GoalMode: req.GoalMode, Goal: req.Goal, Acceptance: req.Acceptance,
	})
	if err != nil {
		status := http.StatusBadRequest
		var skip *astraAgentGitTaskSkipError
		if errors.As(err, &skip) {
			if strings.Contains(skip.Reason, "已有进行中的任务") {
				status = http.StatusConflict
			}
		} else {
			status = http.StatusInternalServerError
		}
		c.JSON(status, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraTaskDTO(task, true)})
}

func astraAgentCITaskVisible(c *gin.Context, task *model.AstraAgentTask) bool {
	if task == nil || task.UserId != c.GetInt("id") {
		return false
	}
	if pid := c.GetInt("ci_project_id"); pid > 0 && task.ProjectId != pid {
		return false
	}
	return true
}

func AstraAgentCIGetTask(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	userId := c.GetInt("id")
	t, err := model.GetAstraAgentTask(id, userId)
	if err != nil || t == nil || !astraAgentCITaskVisible(c, t) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraTaskDTO(t, true)})
}

func AstraAgentCIListTasks(c *gin.Context) {
	userId := c.GetInt("id")
	limit, _ := strconv.Atoi(c.Query("limit"))
	if limit <= 0 || limit > 50 {
		limit = 30
	}
	list, err := model.ListAstraAgentTasksAccessible(userId, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取任务列表失败"})
		return
	}
	items := make([]gin.H, 0, len(list))
	for _, t := range list {
		if astraAgentCITaskVisible(c, t) {
			items = append(items, astraTaskDTO(t, false))
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"tasks": items}})
}

func AstraAgentCIStopTask(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	userId := c.GetInt("id")
	t, err := model.GetAstraAgentTask(id, userId)
	if err != nil || t == nil || !astraAgentCITaskVisible(c, t) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	AstraAgentStopTask(c)
}
