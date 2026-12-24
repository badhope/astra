package controller

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

const (
	xjAgentMaxTeamsOwned    = 10
	xjAgentMaxTeamMembers   = 50
	xjAgentMaxTeamNameRunes = 60
	xjAgentMaxTeamDescRunes = 1000
	xjAgentMaxTeamQuotaCNY  = 100000.0
	xjAgentMinTeamQuotaCNY  = 0.01
)

func xjAgentTeamMonthRange(now time.Time) (int64, int64) {
	loc := now.Location()
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
	return start.Unix(), start.AddDate(0, 1, 0).Unix()
}

func xjAgentUserDisplayName(userId int) (username, displayName string) {
	if userId <= 0 || model.DB == nil {
		return "", ""
	}
	u, err := model.GetUserById(userId, false)
	if err != nil || u == nil {
		return "", ""
	}
	return u.Username, u.DisplayName
}

// xjAgentTeamAudit 记录团队协作审计；非团队资源静默跳过。
func xjAgentTeamAudit(c *gin.Context, teamId, actorId int, action, resourceType string, resourceId int, detail string) {
	if teamId <= 0 || actorId <= 0 {
		return
	}
	username, _ := xjAgentUserDisplayName(actorId)
	ip := ""
	if c != nil && c.Request != nil {
		ip = c.ClientIP()
	}
	_ = model.CreateXjAgentTeamAudit(&model.XjAgentTeamAudit{
		TeamId: teamId, UserId: actorId, Username: username,
		Action: action, ResourceType: resourceType, ResourceId: resourceId,
		Detail: xjAgentTruncateRunes(strings.TrimSpace(detail), 1000), Ip: ip,
		CreatedAt: common.GetTimestamp(),
	})
}

func xjAgentAuditTaskAction(c *gin.Context, task *model.XjAgentTask, action, detail string) {
	if task == nil || action == "" {
		return
	}
	p, _ := model.GetXjAgentProjectById(task.ProjectId)
	if p == nil || p.TeamId <= 0 {
		return
	}
	userId := c.GetInt("id")
	xjAgentTeamAudit(c, p.TeamId, userId, action, "task", task.Id, detail)
}

// xjAgentTeamQuotaBlocked 返回团队月额度已耗尽的原因；空字符串表示放行。
func xjAgentTeamQuotaBlocked(project *model.XjAgentProject) string {
	if project == nil || project.TeamId <= 0 {
		return ""
	}
	team, _ := model.GetXjAgentTeam(project.TeamId)
	if team == nil {
		return "所属团队不存在"
	}
	if team.MonthlyQuotaQuota <= 0 {
		return ""
	}
	start, end := xjAgentTeamMonthRange(time.Now())
	used, _, err := model.SumXjAgentTeamQuota(team.Id, start, end)
	if err != nil {
		return ""
	}
	if used >= team.MonthlyQuotaQuota {
		return fmt.Sprintf("团队「%s」本月额度已用完（已用 ¥%.2f / 额度 ¥%.2f），请联系团队管理员调高额度或下月再试",
			team.Name, float64(used)/xjAgentQuotaPerCNY, float64(team.MonthlyQuotaQuota)/xjAgentQuotaPerCNY)
	}
	return ""
}

// xjAgentTaskWriteRole 计算当前用户对任务的写权限角色：团队任务看团队角色，个人任务看是否本人。
func xjAgentTaskWriteRole(task *model.XjAgentTask, userId int) string {
	if task == nil || userId <= 0 {
		return ""
	}
	if task.ProjectId > 0 {
		p, _ := model.GetXjAgentProjectById(task.ProjectId)
		if p == nil {
			return ""
		}
		if p.TeamId > 0 {
			return model.GetXjAgentTeamRole(p.TeamId, userId)
		}
		if p.UserId == userId {
			return model.XjTeamRoleOwner
		}
		return ""
	}
	if task.UserId == userId {
		return model.XjTeamRoleOwner
	}
	return ""
}

func xjAgentCanWriteTask(task *model.XjAgentTask, userId int) bool {
	return model.XjAgentTeamRoleRank(xjAgentTaskWriteRole(task, userId)) >= 2
}

func xjAgentTeamDTO(t *model.XjAgentTeam, role string, userId int) gin.H {
	if t == nil {
		return nil
	}
	start, end := xjAgentTeamMonthRange(time.Now())
	used, tasks, _ := model.SumXjAgentTeamQuota(t.Id, start, end)
	ownerName, _ := xjAgentUserDisplayName(t.OwnerId)
	h := gin.H{
		"id":                  t.Id,
		"name":                t.Name,
		"description":         t.Description,
		"owner_id":            t.OwnerId,
		"owner_name":          ownerName,
		"role":                role,
		"monthly_quota":       math.Round(float64(t.MonthlyQuotaQuota)/xjAgentQuotaPerCNY*100) / 100,
		"monthly_used":        math.Round(float64(used)/xjAgentQuotaPerCNY*100) / 100,
		"monthly_tasks":       tasks,
		"monthly_quota_quota": t.MonthlyQuotaQuota,
		"monthly_used_quota":  used,
		"member_count":        model.CountXjAgentTeamMembers(t.Id),
		"project_count":       model.CountXjAgentTeamProjects(t.Id),
		"created_at":          t.CreatedAt,
		"updated_at":          t.UpdatedAt,
	}
	if t.MonthlyQuotaQuota > 0 {
		remaining := t.MonthlyQuotaQuota - used
		if remaining < 0 {
			remaining = 0
		}
		h["monthly_remaining"] = math.Round(float64(remaining)/xjAgentQuotaPerCNY*100) / 100
	} else {
		h["monthly_remaining"] = nil
	}
	h["is_self_owner"] = t.OwnerId == userId
	return h
}

func xjAgentValidateTeamName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", fmt.Errorf("团队名称不能为空")
	}
	if utf8.RuneCountInString(name) > xjAgentMaxTeamNameRunes {
		return "", fmt.Errorf("团队名称不能超过 %d 字", xjAgentMaxTeamNameRunes)
	}
	if strings.ContainsAny(name, "\x00\r\n\t") {
		return "", fmt.Errorf("团队名称包含非法字符")
	}
	return name, nil
}

func xjAgentQuotaCNYToQuota(cny float64) (int64, error) {
	if cny == 0 {
		return 0, nil
	}
	if cny < xjAgentMinTeamQuotaCNY || cny > xjAgentMaxTeamQuotaCNY {
		return 0, fmt.Errorf("团队月额度需为 0（不限）或 ¥%.2f 到 ¥%.0f 之间", xjAgentMinTeamQuotaCNY, xjAgentMaxTeamQuotaCNY)
	}
	cny = math.Round(cny*100) / 100
	return int64(math.Ceil(cny * xjAgentQuotaPerCNY)), nil
}

func xjAgentTeamAccess(c *gin.Context, teamId int) (*model.XjAgentTeam, string, bool) {
	userId := c.GetInt("id")
	team, _ := model.GetXjAgentTeam(teamId)
	role := model.GetXjAgentTeamRole(teamId, userId)
	if team == nil || role == "" {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "团队不存在或无权访问"})
		return nil, "", false
	}
	return team, role, true
}

// ---- 团队管理 ----

func XjAgentListTeams(c *gin.Context) {
	userId := c.GetInt("id")
	list, err := model.ListXjAgentTeamsByUser(userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取团队列表失败"})
		return
	}
	items := make([]gin.H, 0, len(list))
	for _, t := range list {
		role := model.GetXjAgentTeamRole(t.Id, userId)
		if role == "" {
			continue
		}
		items = append(items, xjAgentTeamDTO(t, role, userId))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

func XjAgentCreateTeam(c *gin.Context) {
	userId := c.GetInt("id")
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := xjAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": xjAgentBindErrorMessage(err)})
		return
	}
	name, err := xjAgentValidateTeamName(req.Name)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	desc := strings.TrimSpace(req.Description)
	if utf8.RuneCountInString(desc) > xjAgentMaxTeamDescRunes {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": fmt.Sprintf("团队说明不能超过 %d 字", xjAgentMaxTeamDescRunes)})
		return
	}
	if model.CountXjAgentTeamsOwned(userId) >= xjAgentMaxTeamsOwned {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": fmt.Sprintf("最多创建 %d 个团队，请先删除不用的团队", xjAgentMaxTeamsOwned)})
		return
	}
	now := common.GetTimestamp()
	team := &model.XjAgentTeam{
		Name: name, Description: desc, OwnerId: userId,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := model.CreateXjAgentTeam(team); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "创建团队失败"})
		return
	}
	member := &model.XjAgentTeamMember{
		TeamId: team.Id, UserId: userId, Role: model.XjTeamRoleOwner,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := model.CreateXjAgentTeamMember(member); err != nil {
		_ = model.DeleteXjAgentTeamCascade(team.Id)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "创建团队失败"})
		return
	}
	xjAgentTeamAudit(c, team.Id, userId, "team.create", "team", team.Id, "创建团队："+name)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": xjAgentTeamDTO(team, model.XjTeamRoleOwner, userId)})
}

func XjAgentGetTeam(c *gin.Context) {
	teamId, _ := strconv.Atoi(c.Param("id"))
	team, role, ok := xjAgentTeamAccess(c, teamId)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": xjAgentTeamDTO(team, role, c.GetInt("id"))})
}

func XjAgentUpdateTeam(c *gin.Context) {
	userId := c.GetInt("id")
	teamId, _ := strconv.Atoi(c.Param("id"))
	team, role, ok := xjAgentTeamAccess(c, teamId)
	if !ok {
		return
	}
	if model.XjAgentTeamRoleRank(role) < 3 {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只有团队所有者或管理员可以修改团队设置"})
		return
	}
	var req struct {
		Name         *string  `json:"name"`
		Description  *string  `json:"description"`
		MonthlyQuota *float64 `json:"monthly_quota"`
	}
	if err := xjAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": xjAgentBindErrorMessage(err)})
		return
	}
	fields := map[string]any{"updated_at": common.GetTimestamp()}
	if req.Name != nil {
		name, err := xjAgentValidateTeamName(*req.Name)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
		fields["name"] = name
		team.Name = name
	}
	if req.Description != nil {
		desc := strings.TrimSpace(*req.Description)
		if utf8.RuneCountInString(desc) > xjAgentMaxTeamDescRunes {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": fmt.Sprintf("团队说明不能超过 %d 字", xjAgentMaxTeamDescRunes)})
			return
		}
		fields["description"] = desc
		team.Description = desc
	}
	if req.MonthlyQuota != nil {
		q, err := xjAgentQuotaCNYToQuota(*req.MonthlyQuota)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
		fields["monthly_quota_quota"] = q
		team.MonthlyQuotaQuota = q
	}
	if err := model.UpdateXjAgentTeamFields(team.Id, fields); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存团队设置失败"})
		return
	}
	team.UpdatedAt = common.GetTimestamp()
	xjAgentTeamAudit(c, team.Id, userId, "team.update", "team", team.Id, "更新团队设置")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": xjAgentTeamDTO(team, role, userId)})
}

func XjAgentDeleteTeam(c *gin.Context) {
	teamId, _ := strconv.Atoi(c.Param("id"))
	team, role, ok := xjAgentTeamAccess(c, teamId)
	if !ok {
		return
	}
	if role != model.XjTeamRoleOwner {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只有团队所有者可以解散团队"})
		return
	}
	projects, _ := model.ListXjAgentTeamProjects(teamId)
	for _, p := range projects {
		if p == nil {
			continue
		}
		if n, _ := model.CountActiveXjAgentTasksByProjectAny(p.Id); n > 0 {
			c.JSON(http.StatusConflict, gin.H{"success": false, "message": "团队项目还有进行中的任务，请先停止后再解散团队"})
			return
		}
	}
	for _, p := range projects {
		if p == nil {
			continue
		}
		xjAgentRemoveProjectWorktrees(p)
		if dir, ok := xjAgentProjectWorkspacePath(p.Id, p.Workspace); ok {
			if fi, err := os.Lstat(dir); err == nil && fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 {
				_ = os.RemoveAll(dir)
			}
		}
		_ = model.ClearProjectFromXjAgentTasksAny(p.Id)
		_ = model.DeleteXjAgentProjectById(p.Id)
	}
	if err := model.DeleteXjAgentTeamCascade(team.Id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "解散团队失败：" + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"deleted": true, "team_id": teamId}})
}

// ---- 成员管理 ----

func xjAgentTeamMemberDTO(m *model.XjAgentTeamMember, detail bool) gin.H {
	h := gin.H{
		"id":         m.Id,
		"team_id":    m.TeamId,
		"user_id":    m.UserId,
		"role":       m.Role,
		"invited_by": m.InvitedBy,
		"created_at": m.CreatedAt,
		"updated_at": m.UpdatedAt,
	}
	u, err := model.GetUserById(m.UserId, false)
	if err == nil && u != nil {
		h["username"] = u.Username
		h["display_name"] = u.DisplayName
		if detail {
			h["email"] = u.Email
			h["status"] = u.Status
		}
	}
	return h
}

func XjAgentListTeamMembers(c *gin.Context) {
	teamId, _ := strconv.Atoi(c.Param("id"))
	if _, _, ok := xjAgentTeamAccess(c, teamId); !ok {
		return
	}
	members, err := model.ListXjAgentTeamMembers(teamId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取团队成员失败"})
		return
	}
	items := make([]gin.H, 0, len(members))
	for _, m := range members {
		items = append(items, xjAgentTeamMemberDTO(m, true))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

func XjAgentAddTeamMember(c *gin.Context) {
	userId := c.GetInt("id")
	teamId, _ := strconv.Atoi(c.Param("id"))
	team, role, ok := xjAgentTeamAccess(c, teamId)
	if !ok {
		return
	}
	if model.XjAgentTeamRoleRank(role) < 3 {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只有团队所有者或管理员可以添加成员"})
		return
	}
	var req struct {
		Account string `json:"account"`
		Role    string `json:"role"`
	}
	if err := xjAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": xjAgentBindErrorMessage(err)})
		return
	}
	account := strings.TrimSpace(req.Account)
	if account == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请输入要添加用户的用户名或邮箱"})
		return
	}
	newRole := strings.ToLower(strings.TrimSpace(req.Role))
	if newRole == "" {
		newRole = model.XjTeamRoleMember
	}
	if newRole != model.XjTeamRoleAdmin && newRole != model.XjTeamRoleMember && newRole != model.XjTeamRoleViewer {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "角色无效，可选 admin / member / viewer"})
		return
	}
	if newRole == model.XjTeamRoleAdmin && role != model.XjTeamRoleOwner {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只有团队所有者可以添加管理员"})
		return
	}
	target, err := model.FindActiveUserByAccount(account)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "查询用户失败"})
		return
	}
	if target == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "未找到该用户（请输入已注册且状态正常的用户名或邮箱）"})
		return
	}
	if target.Id == userId {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "你已经在团队中"})
		return
	}
	if existing, _ := model.GetXjAgentTeamMemberByUser(teamId, target.Id); existing != nil {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "该用户已经是团队成员"})
		return
	}
	if model.CountXjAgentTeamMembers(teamId) >= xjAgentMaxTeamMembers {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": fmt.Sprintf("团队成员数量已达上限（%d 人）", xjAgentMaxTeamMembers)})
		return
	}
	now := common.GetTimestamp()
	m := &model.XjAgentTeamMember{
		TeamId: teamId, UserId: target.Id, Role: newRole, InvitedBy: userId,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := model.CreateXjAgentTeamMember(m); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "添加成员失败"})
		return
	}
	_ = model.UpdateXjAgentTeamFields(team.Id, map[string]any{"updated_at": now})
	xjNotifyTeamJoinedInApp(team, target, newRole)
	xjAgentTeamAudit(c, teamId, userId, "member.add", "member", target.Id, fmt.Sprintf("添加成员 %s，角色 %s", target.Username, newRole))
	c.JSON(http.StatusOK, gin.H{"success": true, "data": xjAgentTeamMemberDTO(m, true)})
}

func XjAgentUpdateTeamMember(c *gin.Context) {
	userId := c.GetInt("id")
	teamId, _ := strconv.Atoi(c.Param("id"))
	memberId, _ := strconv.Atoi(c.Param("memberId"))
	team, actorRole, ok := xjAgentTeamAccess(c, teamId)
	if !ok {
		return
	}
	if model.XjAgentTeamRoleRank(actorRole) < 3 {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只有团队所有者或管理员可以调整成员角色"})
		return
	}
	m, err := model.GetXjAgentTeamMember(memberId)
	if err != nil || m == nil || m.TeamId != teamId {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "成员不存在"})
		return
	}
	if m.Role == model.XjTeamRoleOwner {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "团队所有者角色不能直接修改，请使用转让所有权"})
		return
	}
	var req struct {
		Role string `json:"role"`
	}
	if err := xjAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": xjAgentBindErrorMessage(err)})
		return
	}
	newRole := strings.ToLower(strings.TrimSpace(req.Role))
	if newRole != model.XjTeamRoleAdmin && newRole != model.XjTeamRoleMember && newRole != model.XjTeamRoleViewer {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "角色无效，可选 admin / member / viewer"})
		return
	}
	if actorRole != model.XjTeamRoleOwner && (newRole == model.XjTeamRoleAdmin || m.Role == model.XjTeamRoleAdmin) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只有团队所有者可以任命或调整管理员"})
		return
	}
	if m.Role == newRole {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": xjAgentTeamMemberDTO(m, true)})
		return
	}
	old := m.Role
	now := common.GetTimestamp()
	if err := model.UpdateXjAgentTeamMemberFields(m.Id, map[string]any{"role": newRole, "updated_at": now}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存成员角色失败"})
		return
	}
	m.Role = newRole
	m.UpdatedAt = now
	_ = model.UpdateXjAgentTeamFields(team.Id, map[string]any{"updated_at": now})
	xjAgentTeamAudit(c, teamId, userId, "member.role_update", "member", m.UserId, fmt.Sprintf("成员 %d 角色 %s → %s", m.UserId, old, newRole))
	c.JSON(http.StatusOK, gin.H{"success": true, "data": xjAgentTeamMemberDTO(m, true)})
}

func XjAgentRemoveTeamMember(c *gin.Context) {
	userId := c.GetInt("id")
	teamId, _ := strconv.Atoi(c.Param("id"))
	memberId, _ := strconv.Atoi(c.Param("memberId"))
	team, actorRole, ok := xjAgentTeamAccess(c, teamId)
	if !ok {
		return
	}
	m, err := model.GetXjAgentTeamMember(memberId)
	if err != nil || m == nil || m.TeamId != teamId {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "成员不存在"})
		return
	}
	if m.Role == model.XjTeamRoleOwner {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "不能移除团队所有者，请先转让所有权或解散团队"})
		return
	}
	isSelf := m.UserId == userId
	if !isSelf {
		if model.XjAgentTeamRoleRank(actorRole) < 3 {
			c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只有团队所有者或管理员可以移除成员"})
			return
		}
		if actorRole != model.XjTeamRoleOwner && m.Role == model.XjTeamRoleAdmin {
			c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只有团队所有者可以移除管理员"})
			return
		}
	}
	username, _ := xjAgentUserDisplayName(m.UserId)
	if err := model.DeleteXjAgentTeamMember(m.Id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "移除成员失败"})
		return
	}
	_ = model.DisableXjAgentTeamResourcesByUser(teamId, m.UserId)
	_ = model.UpdateXjAgentTeamFields(team.Id, map[string]any{"updated_at": common.GetTimestamp()})
	detail := fmt.Sprintf("移除成员 %s", username)
	if isSelf {
		detail = fmt.Sprintf("成员 %s 主动退出", username)
	}
	xjAgentTeamAudit(c, teamId, userId, "member.remove", "member", m.UserId, detail)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"removed": true, "user_id": m.UserId}})
}

func XjAgentTransferTeamOwner(c *gin.Context) {
	userId := c.GetInt("id")
	teamId, _ := strconv.Atoi(c.Param("id"))
	team, role, ok := xjAgentTeamAccess(c, teamId)
	if !ok {
		return
	}
	if role != model.XjTeamRoleOwner {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只有团队所有者可以转让所有权"})
		return
	}
	var req struct {
		UserId int `json:"user_id"`
	}
	if err := xjAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": xjAgentBindErrorMessage(err)})
		return
	}
	if req.UserId <= 0 || req.UserId == userId {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请选择团队内的其他成员作为新所有者"})
		return
	}
	target, _ := model.GetXjAgentTeamMemberByUser(teamId, req.UserId)
	oldOwner, _ := model.GetXjAgentTeamMemberByUser(teamId, userId)
	if target == nil || oldOwner == nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "目标用户不是团队成员"})
		return
	}
	now := common.GetTimestamp()
	if err := model.UpdateXjAgentTeamMemberFields(target.Id, map[string]any{"role": model.XjTeamRoleOwner, "updated_at": now}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "转让所有权失败"})
		return
	}
	if err := model.UpdateXjAgentTeamMemberFields(oldOwner.Id, map[string]any{"role": model.XjTeamRoleAdmin, "updated_at": now}); err != nil {
		_ = model.UpdateXjAgentTeamMemberFields(target.Id, map[string]any{"role": target.Role, "updated_at": now})
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "转让所有权失败"})
		return
	}
	if err := model.UpdateXjAgentTeamFields(team.Id, map[string]any{"owner_id": req.UserId, "updated_at": now}); err != nil {
		_ = model.UpdateXjAgentTeamMemberFields(target.Id, map[string]any{"role": target.Role, "updated_at": now})
		_ = model.UpdateXjAgentTeamMemberFields(oldOwner.Id, map[string]any{"role": model.XjTeamRoleOwner, "updated_at": now})
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "转让所有权失败"})
		return
	}
	team.OwnerId = req.UserId
	team.UpdatedAt = now
	xjAgentTeamAudit(c, teamId, userId, "member.transfer_owner", "team", teamId, fmt.Sprintf("团队所有权转让给用户 #%d", req.UserId))
	c.JSON(http.StatusOK, gin.H{"success": true, "data": xjAgentTeamDTO(team, model.XjTeamRoleAdmin, userId)})
}

// ---- 用量与审计 ----

func XjAgentTeamUsage(c *gin.Context) {
	teamId, _ := strconv.Atoi(c.Param("id"))
	team, role, ok := xjAgentTeamAccess(c, teamId)
	if !ok {
		return
	}
	start, end := xjAgentTeamMonthRange(time.Now())
	monthUsed, monthTasks, err := model.SumXjAgentTeamQuota(teamId, start, end)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取团队用量失败"})
		return
	}
	totalUsed, totalTasks, _ := model.SumXjAgentTeamQuota(teamId, 0, time.Now().Unix()+86400)
	byMember, _ := model.XjAgentTeamUsageByMember(teamId, start, end)
	byProject, _ := model.XjAgentTeamUsageByProject(teamId, start, end)
	memberItems := make([]gin.H, 0, len(byMember))
	for _, b := range byMember {
		name, display := xjAgentUserDisplayName(b.UserId)
		memberItems = append(memberItems, gin.H{
			"user_id": b.UserId, "username": name, "display_name": display,
			"task_count": b.TaskCount, "cost": math.Round(float64(b.CostQuota)/xjAgentQuotaPerCNY*100) / 100,
			"cost_quota": b.CostQuota,
		})
	}
	projectItems := make([]gin.H, 0, len(byProject))
	for _, b := range byProject {
		p, _ := model.GetXjAgentProjectById(b.ProjectId)
		name := ""
		if p != nil {
			name = p.Name
		}
		projectItems = append(projectItems, gin.H{
			"project_id": b.ProjectId, "project_name": name,
			"task_count": b.TaskCount, "cost": math.Round(float64(b.CostQuota)/xjAgentQuotaPerCNY*100) / 100,
			"cost_quota": b.CostQuota,
		})
	}
	var remaining any
	if team.MonthlyQuotaQuota > 0 {
		r := team.MonthlyQuotaQuota - monthUsed
		if r < 0 {
			r = 0
		}
		remaining = math.Round(float64(r)/xjAgentQuotaPerCNY*100) / 100
	} else {
		remaining = nil
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"team_id": teamId, "team_name": team.Name, "role": role,
		"monthly_quota":       math.Round(float64(team.MonthlyQuotaQuota)/xjAgentQuotaPerCNY*100) / 100,
		"monthly_quota_quota": team.MonthlyQuotaQuota,
		"monthly_used":        math.Round(float64(monthUsed)/xjAgentQuotaPerCNY*100) / 100,
		"monthly_used_quota":  monthUsed, "monthly_tasks": monthTasks,
		"monthly_remaining": remaining,
		"total_used":        math.Round(float64(totalUsed)/xjAgentQuotaPerCNY*100) / 100,
		"total_used_quota":  totalUsed, "total_tasks": totalTasks,
		"month_start": start, "month_end": end,
		"by_member": memberItems, "by_project": projectItems,
	}})
}

func XjAgentTeamAudits(c *gin.Context) {
	teamId, _ := strconv.Atoi(c.Param("id"))
	if _, _, ok := xjAgentTeamAccess(c, teamId); !ok {
		return
	}
	limit, _ := strconv.Atoi(c.Query("limit"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	action := strings.TrimSpace(c.Query("action"))
	resourceType := strings.TrimSpace(c.Query("resource_type"))
	list, err := model.ListXjAgentTeamAudits(teamId, action, resourceType, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取团队审计日志失败"})
		return
	}
	items := make([]gin.H, 0, len(list))
	for _, a := range list {
		items = append(items, gin.H{
			"id": a.Id, "team_id": a.TeamId, "user_id": a.UserId, "username": a.Username,
			"action": a.Action, "resource_type": a.ResourceType, "resource_id": a.ResourceId,
			"detail": a.Detail, "ip": a.Ip, "created_at": a.CreatedAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

// 保留 json 引用：后续如需团队级批量操作可复用。
var _ = json.Marshal
