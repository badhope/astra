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

const (
	xjAgentCITokenPrefix = "astraci_"
	// xjAgentCITokenLegacyPrefix 是改名前 (xj-agent) 的 CI 令牌前缀，仍然接受。
	xjAgentCITokenLegacyPrefix = "xjci_"
)

// xjAgentIsCIToken 判断令牌是否是项目 CI 令牌（新前缀 astraci_ 或旧前缀 xjci_）。
func xjAgentIsCIToken(raw string) bool {
	raw = strings.TrimSpace(raw)
	return strings.HasPrefix(raw, xjAgentCITokenPrefix) || strings.HasPrefix(raw, xjAgentCITokenLegacyPrefix)
}

func xjAgentCITokenPlain() string {
	return xjAgentCITokenPrefix + xjAgentRandomHex(24)
}

func xjAgentCITokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func xjAgentCITokenDisplayPrefix(token string) string {
	if len(token) > 12 {
		return token[:12]
	}
	return token
}

func xjAgentCITokenManageable(t *model.XjAgentCIToken, userId int) bool {
	if t == nil || userId <= 0 {
		return false
	}
	if t.UserId == userId {
		return true
	}
	if t.TeamId > 0 && model.XjAgentTeamRoleRank(model.GetXjAgentTeamRole(t.TeamId, userId)) >= 3 {
		return true
	}
	return false
}

func xjAgentCITokenDTO(t *model.XjAgentCIToken) gin.H {
	return xjAgentCITokenDTOFor(t, 0)
}

func xjAgentCITokenDTOFor(t *model.XjAgentCIToken, viewerId int) gin.H {
	projectName := ""
	teamName := ""
	if p, _ := model.GetXjAgentProjectById(t.ProjectId); p != nil {
		projectName = p.Name
	}
	if t.TeamId > 0 {
		if tm, _ := model.GetXjAgentTeam(t.TeamId); tm != nil {
			teamName = tm.Name
		}
	}
	creatorName, _ := xjAgentUserDisplayName(t.UserId)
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
		"max_cost":        math.Round(float64(t.MaxCostQuota)/xjAgentQuotaPerCNY*100) / 100,
		"max_cost_quota":  t.MaxCostQuota,
		"enabled":         t.Enabled,
		"can_manage":      xjAgentCITokenManageable(t, viewerId),
		"last_used_at":    t.LastUsedAt,
		"created_at":      t.CreatedAt,
		"updated_at":      t.UpdatedAt,
	}
}

func xjAgentValidateCITokenConfig(userId int, projectId int, modelName, group, mode string, maxCost float64) (int, int, string, string, string, float64, error) {
	project, projectRole := model.GetXjAgentProjectAccess(projectId, userId)
	if project == nil || projectRole == "" {
		return 0, 0, "", "", "", 0, errors.New("请选择一个有权限的项目工作区")
	}
	if model.XjAgentTeamRoleRank(projectRole) < 2 {
		return 0, 0, "", "", "", 0, errors.New("只读成员不能创建 CI 令牌或定时任务")
	}
	if !xjAgentProjectWorkspaceAlive(project) {
		return 0, 0, "", "", "", 0, errors.New("项目工作区不存在或已丢失，请先重新创建项目")
	}
	defModel, defGroup := xjAgentGitDefaultRoute()
	modelName = strings.TrimSpace(modelName)
	group = strings.TrimSpace(group)
	if modelName == "" {
		modelName = defModel
	}
	if group == "" {
		group = defGroup
	}
	if _, err := xjAgentEstimateInfo("ci task", modelName, group); err != nil {
		return 0, 0, "", "", "", 0, fmt.Errorf("模型或分组不可用：%v", err)
	}
	if strings.TrimSpace(mode) == "" {
		mode = "build"
	}
	normalizedMode, ok := xjAgentNormalizePermissionMode(mode)
	if !ok {
		return 0, 0, "", "", "", 0, errors.New("权限模式无效，可选 plan / edit / build / guarded / yolo")
	}
	if maxCost == 0 {
		maxCost = xjAgentDefaultMaxCostCNY
	}
	if maxCost < 0.5 || maxCost > xjAgentMaxCostCNY {
		return 0, 0, "", "", "", 0, errors.New("单任务金额上限需在 ¥0.5 到 ¥20 之间")
	}
	maxCost = math.Round(maxCost*100) / 100
	return project.Id, project.TeamId, modelName, group, normalizedMode, maxCost, nil
}

func XjAgentListCITokens(c *gin.Context) {
	userId := c.GetInt("id")
	list, err := model.ListXjAgentCITokensAccessible(userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取 CI 令牌失败"})
		return
	}
	items := make([]gin.H, 0, len(list))
	for _, t := range list {
		items = append(items, xjAgentCITokenDTOFor(t, userId))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

func XjAgentCreateCIToken(c *gin.Context) {
	userId := c.GetInt("id")
	var req struct {
		ProjectId      int     `json:"project_id"`
		Name           string  `json:"name"`
		Model          string  `json:"model"`
		Group          string  `json:"group"`
		PermissionMode string  `json:"permission_mode"`
		MaxCost        float64 `json:"max_cost"`
	}
	if err := xjAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": xjAgentBindErrorMessage(err)})
		return
	}
	pid, teamId, modelName, group, mode, maxCost, err := xjAgentValidateCITokenConfig(userId, req.ProjectId, req.Model, req.Group, req.PermissionMode, req.MaxCost)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	if existing, _ := model.ListXjAgentCITokensAccessible(userId); len(existing) >= 100 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "CI 令牌数量已达上限（100 个），请先删除不用的令牌"})
		return
	}
	token := xjAgentCITokenPlain()
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "CI / MCP 令牌"
	}
	if utf8.RuneCountInString(name) > 80 {
		name = string([]rune(name)[:80])
	}
	now := common.GetTimestamp()
	row := &model.XjAgentCIToken{
		UserId: userId, TeamId: teamId, ProjectId: pid, Name: name,
		TokenHash: xjAgentCITokenHash(token), TokenPrefix: xjAgentCITokenDisplayPrefix(token),
		Model: modelName, Group: group, PermissionMode: mode,
		MaxCostQuota: int64(math.Ceil(maxCost * xjAgentQuotaPerCNY)),
		Enabled:      true, CreatedAt: now, UpdatedAt: now,
	}
	if err := model.CreateXjAgentCIToken(row); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "创建 CI 令牌失败：" + err.Error()})
		return
	}
	if teamId > 0 {
		xjAgentTeamAudit(c, teamId, userId, "ci_token.create", "ci_token", row.Id, "创建团队 CI 令牌："+name)
	}
	data := xjAgentCITokenDTOFor(row, userId)
	data["token"] = token
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

func XjAgentUpdateCIToken(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	row, err := model.GetXjAgentCITokenById(id)
	if err != nil || row == nil || !xjAgentCITokenManageable(row, userId) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "CI 令牌不存在或无权管理"})
		return
	}
	raw, rerr := io.ReadAll(io.LimitReader(c.Request.Body, xjAgentMaxRequestBytes))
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
	if err := xjAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": xjAgentBindErrorMessage(err)})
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
	maxCost := float64(row.MaxCostQuota) / xjAgentQuotaPerCNY
	if req.MaxCost != nil {
		maxCost = *req.MaxCost
	}
	_, teamId, modelName, group, mode, maxCost, err := xjAgentValidateCITokenConfig(userId, row.ProjectId, req.Model, req.Group, req.PermissionMode, maxCost)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		row.Name = xjAgentTruncateRunes(strings.TrimSpace(req.Name), 80)
	}
	row.TeamId = teamId
	row.Model = modelName
	row.Group = group
	row.PermissionMode = mode
	row.MaxCostQuota = int64(math.Ceil(maxCost * xjAgentQuotaPerCNY))
	if req.Enabled != nil {
		row.Enabled = *req.Enabled
	}
	row.UpdatedAt = common.GetTimestamp()
	if err := model.UpdateXjAgentCIToken(row); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存 CI 令牌失败"})
		return
	}
	if row.TeamId > 0 {
		xjAgentTeamAudit(c, row.TeamId, userId, "ci_token.update", "ci_token", row.Id, "更新团队 CI 令牌："+row.Name)
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": xjAgentCITokenDTOFor(row, userId)})
}

func XjAgentRotateCIToken(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	row, err := model.GetXjAgentCITokenById(id)
	if err != nil || row == nil || !xjAgentCITokenManageable(row, userId) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "CI 令牌不存在或无权管理"})
		return
	}
	token := xjAgentCITokenPlain()
	row.TokenHash = xjAgentCITokenHash(token)
	row.TokenPrefix = xjAgentCITokenDisplayPrefix(token)
	row.UpdatedAt = common.GetTimestamp()
	if err := model.UpdateXjAgentCIToken(row); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "轮换 CI 令牌失败"})
		return
	}
	if row.TeamId > 0 {
		xjAgentTeamAudit(c, row.TeamId, userId, "ci_token.rotate", "ci_token", row.Id, "轮换团队 CI 令牌："+row.Name)
	}
	data := xjAgentCITokenDTOFor(row, userId)
	data["token"] = token
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

func XjAgentDeleteCIToken(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	row, err := model.GetXjAgentCITokenById(id)
	if err != nil || row == nil || !xjAgentCITokenManageable(row, userId) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "CI 令牌不存在或无权管理"})
		return
	}
	ok, derr := model.DeleteXjAgentCIToken(id, row.UserId)
	if derr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "删除 CI 令牌失败"})
		return
	}
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "CI 令牌不存在"})
		return
	}
	if row.TeamId > 0 {
		xjAgentTeamAudit(c, row.TeamId, userId, "ci_token.delete", "ci_token", row.Id, "删除团队 CI 令牌："+row.Name)
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"deleted": true}})
}

func xjAgentExtractToken(c *gin.Context) string {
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

func xjAgentLookupCIToken(raw string) (*model.XjAgentCIToken, *model.User, string) {
	raw = strings.TrimSpace(raw)
	if !xjAgentIsCIToken(raw) {
		return nil, nil, "缺少或无效的 CI 令牌"
	}
	row, err := model.GetXjAgentCITokenByHash(xjAgentCITokenHash(raw))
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

// XjAgentCITokenAuth 用于 /api/xj/agent/ci/* 的 CI/CD 令牌鉴权。
func XjAgentCITokenAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		row, user, msg := xjAgentLookupCIToken(xjAgentExtractToken(c))
		if msg != "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"success": false, "message": msg})
			return
		}
		now := common.GetTimestamp()
		if now-row.LastUsedAt >= 60 {
			model.TouchXjAgentCIToken(row.Id, now)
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

type xjAgentAutoTaskSpec struct {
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

// xjAgentNormalizeGoalFields 统一 Goal 验收字段：显式 goal_mode 或填写了目标/验收标准
// 任一字段即开启 Goal 模式，目标缺省回退为任务描述，并限制长度。
func xjAgentNormalizeGoalFields(goalMode bool, goal, acceptance, prompt string) (bool, string, string, error) {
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

// xjAgentCreateAutomationTask 构造并创建自动化任务（CI / 定时任务共用）。
func xjAgentCreateAutomationTask(spec xjAgentAutoTaskSpec) (*model.XjAgentTask, error) {
	user, _ := model.GetUserById(spec.UserId, true)
	if user == nil || user.Status != 1 {
		return nil, &xjAgentGitTaskSkipError{Reason: "任务所属用户不存在或已被停用"}
	}
	project, projectRole := model.GetXjAgentProjectAccess(spec.ProjectId, spec.UserId)
	if project == nil || projectRole == "" {
		return nil, &xjAgentGitTaskSkipError{Reason: "绑定项目不存在或无权访问"}
	}
	if model.XjAgentTeamRoleRank(projectRole) < 2 {
		return nil, &xjAgentGitTaskSkipError{Reason: "只读成员不能在团队项目中创建任务"}
	}
	if !xjAgentProjectWorkspaceAlive(project) {
		return nil, &xjAgentGitTaskSkipError{Reason: "项目工作区不存在或已丢失"}
	}
	prompt := strings.TrimSpace(spec.Prompt)
	if prompt == "" || utf8.RuneCountInString(prompt) > 4000 {
		return nil, &xjAgentGitTaskSkipError{Reason: "任务描述不能为空，且不超过 4000 字"}
	}
	modelName := strings.TrimSpace(spec.Model)
	group := strings.TrimSpace(spec.Group)
	if modelName == "" || group == "" {
		defModel, defGroup := xjAgentGitDefaultRoute()
		if modelName == "" {
			modelName = defModel
		}
		if group == "" {
			group = defGroup
		}
	}
	if err := xjAgentValidateUserGroup(spec.UserId, group); err != nil {
		return nil, &xjAgentGitTaskSkipError{Reason: err.Error()}
	}
	est, err := xjAgentEstimateInfo(prompt, modelName, group)
	if err != nil {
		return nil, err
	}
	isFree := est.Free
	if isFree {
		if msg, blocked := xjAgentFreeModelBlocked(modelName); blocked {
			return nil, &xjAgentGitTaskSkipError{Reason: msg}
		}
	}
	maxCostQuota := int64(0)
	if !isFree {
		q, _ := model.GetUserQuota(spec.UserId, true)
		estQuota := int64(math.Ceil(est.EstCostCNY * xjAgentQuotaPerCNY))
		if q <= 0 || int64(q) < estQuota {
			return nil, &xjAgentGitTaskSkipError{Reason: "账户余额不足以发起任务，请先充值或换免费模型"}
		}
		capQuota := spec.MaxCostQuotaCap
		if capQuota <= 0 {
			capQuota = int64(math.Ceil(xjAgentDefaultMaxCostCNY * xjAgentQuotaPerCNY))
		}
		maxCostQuota = capQuota
	}
	if msg := xjAgentTeamQuotaBlocked(project); msg != "" {
		return nil, &xjAgentGitTaskSkipError{Reason: msg}
	}
	goalMode, goal, acceptance, gerr := xjAgentNormalizeGoalFields(spec.GoalMode, spec.Goal, spec.Acceptance, prompt)
	if gerr != nil {
		return nil, &xjAgentGitTaskSkipError{Reason: gerr.Error()}
	}
	mode, ok := xjAgentNormalizePermissionMode(spec.PermissionMode)
	if !ok {
		mode = "build"
	}
	title := strings.TrimSpace(spec.Title)
	if title == "" {
		title = prompt
	}
	title = xjAgentTruncateRunes(title, 40)
	now := common.GetTimestamp()
	quotaBefore, _ := model.GetUserQuota(spec.UserId, true)
	priority := 1
	maxSteps := xjAgentPaidMaxSteps
	if isFree {
		priority = 0
		maxSteps = xjAgentFreeMaxSteps
	}
	route := xjAgentResolveRoute(modelName, group, prompt, est.EstSteps, isFree, false)
	xjAgentProjectBranchOpsMu.Lock()
	var setup *xjAgentBranchSetup
	var berr error
	cleanupOnFail := true
	if strings.TrimSpace(spec.ReuseWorktree) != "" {
		branch, base, nerr := xjAgentNormalizeTaskBranch(project, spec.Branch)
		if nerr != nil || branch == base {
			xjAgentProjectBranchOpsMu.Unlock()
			return nil, &xjAgentGitTaskSkipError{Reason: "复用工作树必须指定非默认分支"}
		}
		if busy := xjAgentFindActiveTaskOnBranch(project, branch, 0); busy != nil {
			xjAgentProjectBranchOpsMu.Unlock()
			return nil, &xjAgentGitTaskSkipError{Reason: fmt.Sprintf("分支 %s 有进行中的任务（任务 #%d），请等待完成或先停止", branch, busy.Id)}
		}
		if defBusy := xjAgentFindActiveTaskOnBranch(project, base, 0); defBusy != nil {
			xjAgentProjectBranchOpsMu.Unlock()
			return nil, &xjAgentGitTaskSkipError{Reason: fmt.Sprintf("默认分支 %s 有进行中的任务（任务 #%d），请等待完成后再处理冲突", base, defBusy.Id)}
		}
		wtDir, ok := xjAgentProjectWorktreePath(project, spec.ReuseWorktree)
		if !ok {
			xjAgentProjectBranchOpsMu.Unlock()
			return nil, &xjAgentGitTaskSkipError{Reason: "复用的工作树路径无效"}
		}
		if fi, e := os.Lstat(wtDir); e != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			xjAgentProjectBranchOpsMu.Unlock()
			return nil, &xjAgentGitTaskSkipError{Reason: "复用的分支工作树不存在或已被清理"}
		}
		setup = &xjAgentBranchSetup{Branch: branch, BaseBranch: base, Worktree: spec.ReuseWorktree, WorktreeDir: wtDir, MergeStatus: "pending"}
		cleanupOnFail = false
	} else {
		setup, berr = xjAgentSetupTaskBranchFromRef(project, spec.Branch, spec.StartRef)
		if berr != nil {
			xjAgentProjectBranchOpsMu.Unlock()
			return nil, &xjAgentGitTaskSkipError{Reason: berr.Error()}
		}
	}
	queueWeight := spec.QueueWeight
	if queueWeight <= 0 {
		queueWeight = xjAgentQueueWeightCI
	}
	task := &model.XjAgentTask{
		UserId: spec.UserId, Title: title, Prompt: prompt, Model: modelName, Group: group,
		RouteJson: xjAgentRouteJSON(route), ProjectId: project.Id, PermissionMode: mode,
		Status: "queued", StepsJson: "[]", QuotaBefore: int64(quotaBefore), QuotaAfter: int64(quotaBefore),
		MaxSteps: maxSteps, MaxCostQuota: maxCostQuota, Priority: priority, QueueWeight: queueWeight, Confirmed: true,
		GoalMode: goalMode, Goal: goal, AcceptanceCriteria: acceptance,
		GoalStatus: map[bool]string{true: "pending", false: ""}[goalMode],
		CreatedAt:  now, UpdatedAt: now, LastProgressAt: now,
	}
	xjAgentApplyBranchFields(task, setup)
	activeLimit := model.XjAgentUserMaxActiveTasks(spec.UserId)
	created, err := model.CreateXjAgentTaskWithActiveLimit(task, activeLimit)
	if err != nil {
		if cleanupOnFail {
			xjAgentCleanupPreparedBranch(project, setup)
		}
		xjAgentProjectBranchOpsMu.Unlock()
		if errors.Is(err, model.ErrXjAgentDailyTaskLimit) {
			return nil, &xjAgentGitTaskSkipError{Reason: err.Error()}
		}
		return nil, err
	}
	if !created {
		if cleanupOnFail {
			xjAgentCleanupPreparedBranch(project, setup)
		}
		xjAgentProjectBranchOpsMu.Unlock()
		return nil, &xjAgentGitTaskSkipError{Reason: fmt.Sprintf("最多同时保留 %d 个进行中的 Agent 任务，请稍后再试", activeLimit)}
	}
	xjAgentProjectBranchOpsMu.Unlock()
	_ = model.UpdateXjAgentProjectById(project.Id, map[string]any{"last_task_at": now, "updated_at": now})
	if project.TeamId > 0 {
		username, _ := xjAgentUserDisplayName(spec.UserId)
		_ = model.CreateXjAgentTeamAudit(&model.XjAgentTeamAudit{
			TeamId: project.TeamId, UserId: spec.UserId, Username: username,
			Action: "task.create", ResourceType: "task", ResourceId: task.Id,
			Detail:    "自动化任务在团队项目「" + project.Name + "」创建：" + title,
			CreatedAt: now,
		})
	}
	tok, terr := xjAgentCreateTaskToken(task)
	if terr != nil {
		_ = model.UpdateXjAgentTask(task.Id, map[string]any{
			"status": "failed", "error": "创建任务令牌失败", "finished_at": now, "updated_at": now,
		})
		return nil, errors.New("创建任务令牌失败")
	}
	_ = model.UpdateXjAgentTask(task.Id, map[string]any{"token_id": tok.Id})
	task.TokenId = tok.Id
	return task, nil
}

func XjAgentCICreateTask(c *gin.Context) {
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
	if err := xjAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": xjAgentBindErrorMessage(err)})
		return
	}
	ciProject := c.GetInt("ci_project_id")
	if req.ProjectId > 0 && req.ProjectId != ciProject {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": fmt.Sprintf("该 CI 令牌仅绑定项目 #%d，不能操作其他项目", ciProject)})
		return
	}
	capQuota := int64(c.GetInt64("ci_max_cost_quota"))
	if capQuota <= 0 {
		capQuota = int64(math.Ceil(xjAgentDefaultMaxCostCNY * xjAgentQuotaPerCNY))
	}
	if req.MaxCost > 0 {
		if req.MaxCost > float64(capQuota)/xjAgentQuotaPerCNY+0.001 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求金额上限超过 CI 令牌允许的上限"})
			return
		}
		capQuota = int64(math.Ceil(req.MaxCost * xjAgentQuotaPerCNY))
	}
	task, err := xjAgentCreateAutomationTask(xjAgentAutoTaskSpec{
		UserId: userId, ProjectId: ciProject, Branch: req.Branch, Title: req.Title, Prompt: req.Prompt,
		Model: c.GetString("ci_token_model"), Group: c.GetString("ci_token_group"),
		PermissionMode: c.GetString("ci_permission_mode"), MaxCostQuotaCap: capQuota,
		QueueWeight: xjAgentQueueWeightCI, GoalMode: req.GoalMode, Goal: req.Goal, Acceptance: req.Acceptance,
	})
	if err != nil {
		status := http.StatusBadRequest
		var skip *xjAgentGitTaskSkipError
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
	c.JSON(http.StatusOK, gin.H{"success": true, "data": xjTaskDTO(task, true)})
}

func xjAgentCITaskVisible(c *gin.Context, task *model.XjAgentTask) bool {
	if task == nil || task.UserId != c.GetInt("id") {
		return false
	}
	if pid := c.GetInt("ci_project_id"); pid > 0 && task.ProjectId != pid {
		return false
	}
	return true
}

func XjAgentCIGetTask(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	userId := c.GetInt("id")
	t, err := model.GetXjAgentTask(id, userId)
	if err != nil || t == nil || !xjAgentCITaskVisible(c, t) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": xjTaskDTO(t, true)})
}

func XjAgentCIListTasks(c *gin.Context) {
	userId := c.GetInt("id")
	limit, _ := strconv.Atoi(c.Query("limit"))
	if limit <= 0 || limit > 50 {
		limit = 30
	}
	list, err := model.ListXjAgentTasksAccessible(userId, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取任务列表失败"})
		return
	}
	items := make([]gin.H, 0, len(list))
	for _, t := range list {
		if xjAgentCITaskVisible(c, t) {
			items = append(items, xjTaskDTO(t, false))
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"tasks": items}})
}

func XjAgentCIStopTask(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	userId := c.GetInt("id")
	t, err := model.GetXjAgentTask(id, userId)
	if err != nil || t == nil || !xjAgentCITaskVisible(c, t) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	XjAgentStopTask(c)
}
