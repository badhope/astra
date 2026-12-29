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

const (
	astraAgentSpecMaxPerProject = 100
	astraAgentSpecMaxTitle      = 120
	astraAgentSpecMaxProblem    = 4000
	astraAgentSpecMaxReq        = 8000
	astraAgentSpecMaxAccept     = 4000
)

func astraAgentSpecStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "approved":
		return "approved"
	case "archived":
		return "archived"
	default:
		return "draft"
	}
}

func astraAgentSpecProject(c *gin.Context) (*model.AstraAgentProject, string, bool) {
	userId := c.GetInt("id")
	pid, err := strconv.Atoi(c.Param("id"))
	if err != nil || pid <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "项目 ID 无效"})
		return nil, "", false
	}
	p, role := model.GetAstraAgentProjectAccess(pid, userId)
	if p == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "项目不存在或无权访问"})
		return nil, "", false
	}
	return p, role, true
}

func astraAgentSpecAccess(c *gin.Context) (*model.AstraAgentSpec, *model.AstraAgentProject, string, bool) {
	userId := c.GetInt("id")
	sid, err := strconv.Atoi(c.Param("id"))
	if err != nil || sid <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Spec ID 无效"})
		return nil, nil, "", false
	}
	sp, err := model.GetAstraAgentSpec(sid)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Spec 不存在"})
		return nil, nil, "", false
	}
	p, role := model.GetAstraAgentProjectAccess(sp.ProjectId, userId)
	if p == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Spec 不存在或无权访问"})
		return nil, nil, "", false
	}
	return sp, p, role, true
}

func astraAgentSpecValidate(c *gin.Context, title, problem, requirements, acceptance string) (string, string, string, string, bool) {
	title = strings.TrimSpace(title)
	problem = strings.TrimSpace(problem)
	requirements = strings.TrimSpace(requirements)
	acceptance = strings.TrimSpace(acceptance)
	if title == "" || utf8.RuneCountInString(title) > astraAgentSpecMaxTitle {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Spec 标题不能为空，且不超过 120 字"})
		return "", "", "", "", false
	}
	if utf8.RuneCountInString(problem) > astraAgentSpecMaxProblem || utf8.RuneCountInString(requirements) > astraAgentSpecMaxReq || utf8.RuneCountInString(acceptance) > astraAgentSpecMaxAccept {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Spec 内容过长：背景/验收各不超过 4000 字，需求不超过 8000 字"})
		return "", "", "", "", false
	}
	if requirements == "" && acceptance == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请至少填写需求说明或验收标准"})
		return "", "", "", "", false
	}
	return title, problem, requirements, acceptance, true
}

// AstraAgentListSpecs 列出项目下的需求 Spec（所有可访问项目的成员）。
func AstraAgentListSpecs(c *gin.Context) {
	p, _, ok := astraAgentSpecProject(c)
	if !ok {
		return
	}
	items, err := model.ListAstraAgentSpecsByProject(p.Id, 100)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取 Spec 失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

// AstraAgentCreateSpec 创建需求 Spec（成员及以上）。
func AstraAgentCreateSpec(c *gin.Context) {
	p, role, ok := astraAgentSpecProject(c)
	if !ok {
		return
	}
	if model.AstraAgentTeamRoleRank(role) < 2 {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只读成员不能创建 Spec"})
		return
	}
	var req struct {
		Title        string `json:"title"`
		Problem      string `json:"problem"`
		Requirements string `json:"requirements"`
		Acceptance   string `json:"acceptance"`
		Status       string `json:"status"`
	}
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	title, problem, requirements, acceptance, ok := astraAgentSpecValidate(c, req.Title, req.Problem, req.Requirements, req.Acceptance)
	if !ok {
		return
	}
	if model.CountAstraAgentSpecsByProject(p.Id) >= astraAgentSpecMaxPerProject {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "该项目 Spec 数量已达上限（100 个）"})
		return
	}
	now := time.Now().Unix()
	status := astraAgentSpecStatus(req.Status)
	if status == "approved" {
		status = "draft" // 只能通过审批接口转为 approved，保证审批动作显式
	}
	sp := &model.AstraAgentSpec{
		ProjectId: p.Id, UserId: c.GetInt("id"), Title: title, Problem: problem,
		Requirements: requirements, Acceptance: acceptance, Status: status,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := model.CreateAstraAgentSpec(sp); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "创建 Spec 失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": sp})
}

// AstraAgentUpdateSpec 更新 Spec 内容；已审批的 Spec 修改后自动回到 draft，避免验收口径漂移。
func AstraAgentUpdateSpec(c *gin.Context) {
	sp, _, role, ok := astraAgentSpecAccess(c)
	if !ok {
		return
	}
	if model.AstraAgentTeamRoleRank(role) < 2 {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只读成员不能修改 Spec"})
		return
	}
	var req struct {
		Title        *string `json:"title"`
		Problem      *string `json:"problem"`
		Requirements *string `json:"requirements"`
		Acceptance   *string `json:"acceptance"`
		Status       *string `json:"status"`
	}
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	title, problem, requirements, acceptance := sp.Title, sp.Problem, sp.Requirements, sp.Acceptance
	if req.Title != nil {
		title = *req.Title
	}
	if req.Problem != nil {
		problem = *req.Problem
	}
	if req.Requirements != nil {
		requirements = *req.Requirements
	}
	if req.Acceptance != nil {
		acceptance = *req.Acceptance
	}
	title, problem, requirements, acceptance, ok = astraAgentSpecValidate(c, title, problem, requirements, acceptance)
	if !ok {
		return
	}
	fields := map[string]any{
		"title": title, "problem": problem, "requirements": requirements,
		"acceptance": acceptance, "updated_at": time.Now().Unix(),
	}
	changed := title != sp.Title || problem != sp.Problem || requirements != sp.Requirements || acceptance != sp.Acceptance
	if changed && sp.Status == "approved" {
		fields["status"] = "draft"
		fields["approved_at"] = int64(0)
	}
	if req.Status != nil {
		status := astraAgentSpecStatus(*req.Status)
		fields["status"] = status
		if status == "approved" {
			fields["approved_at"] = time.Now().Unix()
		} else {
			fields["approved_at"] = int64(0)
		}
	}
	if err := model.UpdateAstraAgentSpec(sp.Id, fields); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "更新 Spec 失败"})
		return
	}
	updated, _ := model.GetAstraAgentSpec(sp.Id)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": updated})
}

// AstraAgentApproveSpec 审批通过 Spec，之后可用于关联任务执行。
func AstraAgentApproveSpec(c *gin.Context) {
	sp, _, role, ok := astraAgentSpecAccess(c)
	if !ok {
		return
	}
	if model.AstraAgentTeamRoleRank(role) < 3 {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "仅项目所有者或管理员可以审批 Spec"})
		return
	}
	now := time.Now().Unix()
	if err := model.UpdateAstraAgentSpec(sp.Id, map[string]any{"status": "approved", "approved_at": now, "updated_at": now}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "审批 Spec 失败"})
		return
	}
	updated, _ := model.GetAstraAgentSpec(sp.Id)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": updated})
}

// AstraAgentDeleteSpec 删除 Spec（所有者/管理员）。
func AstraAgentDeleteSpec(c *gin.Context) {
	sp, _, role, ok := astraAgentSpecAccess(c)
	if !ok {
		return
	}
	if model.AstraAgentTeamRoleRank(role) < 3 {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "仅项目所有者或管理员可以删除 Spec"})
		return
	}
	if err := model.DeleteAstraAgentSpec(sp.Id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "删除 Spec 失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// astraAgentSpecClip 按字符截断，避免超长任务内容导致 Spec 校验失败。
func astraAgentSpecClip(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max-1]) + "…"
}

// astraAgentSpecDraftFromTask 确定性提炼任务为需求 Spec 草稿：标题取任务标题，背景取原始描述，
// 需求优先取 Goal，验收优先取验收标准；缺失验收时给出可编辑的默认检查项。
func astraAgentSpecDraftFromTask(task *model.AstraAgentTask) (title, problem, requirements, acceptance string) {
	title = astraAgentSpecClip(task.Title, astraAgentSpecMaxTitle)
	if title == "" {
		title = astraAgentSpecClip(task.Prompt, 40)
	}
	problem = astraAgentSpecClip(task.Prompt, astraAgentSpecMaxProblem)
	requirements = strings.TrimSpace(task.Goal)
	if requirements == "" {
		requirements = strings.TrimSpace(task.Prompt)
	}
	if requirements == "" {
		requirements = title
	}
	requirements = astraAgentSpecClip(requirements, astraAgentSpecMaxReq)
	acceptance = astraAgentSpecClip(task.AcceptanceCriteria, astraAgentSpecMaxAccept)
	if acceptance == "" {
		acceptance = "1. 需求全部实现\n2. 相关测试通过\n3. diagnostics 静态诊断无错误"
	}
	return
}

// AstraAgentCreateSpecFromTask 从项目内任务/对话结果提炼一个 Spec 草稿（成员及以上）。
func AstraAgentCreateSpecFromTask(c *gin.Context) {
	p, role, ok := astraAgentSpecProject(c)
	if !ok {
		return
	}
	if model.AstraAgentTeamRoleRank(role) < 2 {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只读成员不能创建 Spec"})
		return
	}
	var req struct {
		TaskId int `json:"task_id"`
	}
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	if req.TaskId <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请选择要提炼的任务"})
		return
	}
	task, err := model.GetAstraAgentTaskById(req.TaskId)
	if err != nil || task == nil || task.ProjectId != p.Id {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在或不属于当前项目"})
		return
	}
	if model.CountAstraAgentSpecsByProject(p.Id) >= astraAgentSpecMaxPerProject {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "该项目 Spec 数量已达上限（100 个）"})
		return
	}
	title, problem, requirements, acceptance := astraAgentSpecDraftFromTask(task)
	now := time.Now().Unix()
	sp := &model.AstraAgentSpec{
		ProjectId: p.Id, UserId: c.GetInt("id"), Title: title, Problem: problem,
		Requirements: requirements, Acceptance: acceptance, Status: "draft",
		SourceTaskId: task.Id, CreatedAt: now, UpdatedAt: now,
	}
	if err := model.CreateAstraAgentSpec(sp); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "提炼 Spec 失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": sp})
}

// astraAgentSpecRepoWebBase 把项目仓库地址转为可访问的网页基地址（仅支持公开托管平台）。
func astraAgentSpecRepoWebBase(repoURL string) string {
	raw := strings.TrimSpace(repoURL)
	raw = strings.TrimSuffix(raw, ".git")
	lower := strings.ToLower(raw)
	for _, prefix := range []string{"https://github.com/", "https://gitee.com/", "https://gitcode.com/", "https://gitlab.com/", "https://codeberg.org/", "https://bitbucket.org/"} {
		if strings.HasPrefix(lower, prefix) {
			return raw
		}
	}
	return ""
}

// AstraAgentSpecTasks 返回关联某 Spec 的任务执行记录及分支/提交链接。
func AstraAgentSpecTasks(c *gin.Context) {
	sp, p, _, ok := astraAgentSpecAccess(c)
	if !ok {
		return
	}
	tasks, err := model.ListAstraAgentTasksBySpec(sp.Id, p.Id, 50)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取关联任务失败"})
		return
	}
	base := astraAgentSpecRepoWebBase(p.RepoUrl)
	items := make([]gin.H, 0, len(tasks))
	for _, t := range tasks {
		commitURL, branchURL := "", ""
		if base != "" {
			if sha := strings.TrimSpace(t.MergeCommit); sha != "" {
				commitURL = base + "/commit/" + sha
			}
			if br := strings.TrimSpace(t.Branch); br != "" {
				branchURL = base + "/tree/" + br
			}
		}
		result := strings.TrimSpace(t.Result)
		if utf8.RuneCountInString(result) > 300 {
			result = string([]rune(result)[:300]) + "…"
		}
		items = append(items, gin.H{
			"id": t.Id, "title": t.Title, "status": t.Status, "goal_status": t.GoalStatus,
			"branch": t.Branch, "base_branch": t.BaseBranch, "merge_status": t.MergeStatus,
			"merge_commit": t.MergeCommit, "commit_url": commitURL, "branch_url": branchURL,
			"result_excerpt": result, "created_at": t.CreatedAt, "finished_at": t.FinishedAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}
