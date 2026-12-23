package controller

import (
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

const (
	xjAgentSpecMaxPerProject = 100
	xjAgentSpecMaxTitle      = 120
	xjAgentSpecMaxProblem    = 4000
	xjAgentSpecMaxReq        = 8000
	xjAgentSpecMaxAccept     = 4000
)

func xjAgentSpecStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "approved":
		return "approved"
	case "archived":
		return "archived"
	default:
		return "draft"
	}
}

func xjAgentSpecProject(c *gin.Context) (*model.XjAgentProject, string, bool) {
	userId := c.GetInt("id")
	pid, err := strconv.Atoi(c.Param("id"))
	if err != nil || pid <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "项目 ID 无效"})
		return nil, "", false
	}
	p, role := model.GetXjAgentProjectAccess(pid, userId)
	if p == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "项目不存在或无权访问"})
		return nil, "", false
	}
	return p, role, true
}

func xjAgentSpecAccess(c *gin.Context) (*model.XjAgentSpec, *model.XjAgentProject, string, bool) {
	userId := c.GetInt("id")
	sid, err := strconv.Atoi(c.Param("id"))
	if err != nil || sid <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Spec ID 无效"})
		return nil, nil, "", false
	}
	sp, err := model.GetXjAgentSpec(sid)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Spec 不存在"})
		return nil, nil, "", false
	}
	p, role := model.GetXjAgentProjectAccess(sp.ProjectId, userId)
	if p == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Spec 不存在或无权访问"})
		return nil, nil, "", false
	}
	return sp, p, role, true
}

func xjAgentSpecValidate(c *gin.Context, title, problem, requirements, acceptance string) (string, string, string, string, bool) {
	title = strings.TrimSpace(title)
	problem = strings.TrimSpace(problem)
	requirements = strings.TrimSpace(requirements)
	acceptance = strings.TrimSpace(acceptance)
	if title == "" || utf8.RuneCountInString(title) > xjAgentSpecMaxTitle {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Spec 标题不能为空，且不超过 120 字"})
		return "", "", "", "", false
	}
	if utf8.RuneCountInString(problem) > xjAgentSpecMaxProblem || utf8.RuneCountInString(requirements) > xjAgentSpecMaxReq || utf8.RuneCountInString(acceptance) > xjAgentSpecMaxAccept {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Spec 内容过长：背景/验收各不超过 4000 字，需求不超过 8000 字"})
		return "", "", "", "", false
	}
	if requirements == "" && acceptance == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请至少填写需求说明或验收标准"})
		return "", "", "", "", false
	}
	return title, problem, requirements, acceptance, true
}

// XjAgentListSpecs 列出项目下的需求 Spec（所有可访问项目的成员）。
func XjAgentListSpecs(c *gin.Context) {
	p, _, ok := xjAgentSpecProject(c)
	if !ok {
		return
	}
	items, err := model.ListXjAgentSpecsByProject(p.Id, 100)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取 Spec 失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

// XjAgentCreateSpec 创建需求 Spec（成员及以上）。
func XjAgentCreateSpec(c *gin.Context) {
	p, role, ok := xjAgentSpecProject(c)
	if !ok {
		return
	}
	if model.XjAgentTeamRoleRank(role) < 2 {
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
	if err := xjAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": xjAgentBindErrorMessage(err)})
		return
	}
	title, problem, requirements, acceptance, ok := xjAgentSpecValidate(c, req.Title, req.Problem, req.Requirements, req.Acceptance)
	if !ok {
		return
	}
	if model.CountXjAgentSpecsByProject(p.Id) >= xjAgentSpecMaxPerProject {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "该项目 Spec 数量已达上限（100 个）"})
		return
	}
	now := time.Now().Unix()
	status := xjAgentSpecStatus(req.Status)
	if status == "approved" {
		status = "draft" // 只能通过审批接口转为 approved，保证审批动作显式
	}
	sp := &model.XjAgentSpec{
		ProjectId: p.Id, UserId: c.GetInt("id"), Title: title, Problem: problem,
		Requirements: requirements, Acceptance: acceptance, Status: status,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := model.CreateXjAgentSpec(sp); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "创建 Spec 失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": sp})
}

// XjAgentUpdateSpec 更新 Spec 内容；已审批的 Spec 修改后自动回到 draft，避免验收口径漂移。
func XjAgentUpdateSpec(c *gin.Context) {
	sp, _, role, ok := xjAgentSpecAccess(c)
	if !ok {
		return
	}
	if model.XjAgentTeamRoleRank(role) < 2 {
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
	if err := xjAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": xjAgentBindErrorMessage(err)})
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
	title, problem, requirements, acceptance, ok = xjAgentSpecValidate(c, title, problem, requirements, acceptance)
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
		status := xjAgentSpecStatus(*req.Status)
		fields["status"] = status
		if status == "approved" {
			fields["approved_at"] = time.Now().Unix()
		} else {
			fields["approved_at"] = int64(0)
		}
	}
	if err := model.UpdateXjAgentSpec(sp.Id, fields); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "更新 Spec 失败"})
		return
	}
	updated, _ := model.GetXjAgentSpec(sp.Id)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": updated})
}

// XjAgentApproveSpec 审批通过 Spec，之后可用于关联任务执行。
func XjAgentApproveSpec(c *gin.Context) {
	sp, _, role, ok := xjAgentSpecAccess(c)
	if !ok {
		return
	}
	if model.XjAgentTeamRoleRank(role) < 3 {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "仅项目所有者或管理员可以审批 Spec"})
		return
	}
	now := time.Now().Unix()
	if err := model.UpdateXjAgentSpec(sp.Id, map[string]any{"status": "approved", "approved_at": now, "updated_at": now}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "审批 Spec 失败"})
		return
	}
	updated, _ := model.GetXjAgentSpec(sp.Id)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": updated})
}

// XjAgentDeleteSpec 删除 Spec（所有者/管理员）。
func XjAgentDeleteSpec(c *gin.Context) {
	sp, _, role, ok := xjAgentSpecAccess(c)
	if !ok {
		return
	}
	if model.XjAgentTeamRoleRank(role) < 3 {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "仅项目所有者或管理员可以删除 Spec"})
		return
	}
	if err := model.DeleteXjAgentSpec(sp.Id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "删除 Spec 失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}
