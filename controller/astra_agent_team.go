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

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

const (
	astraAgentMaxTeamsOwned    = 10
	astraAgentMaxTeamMembers   = 50
	astraAgentMaxTeamNameRunes = 60
	astraAgentMaxTeamDescRunes = 1000
	astraAgentMaxTeamQuotaCNY  = 100000.0
	astraAgentMinTeamQuotaCNY  = 0.01
)

func astraAgentTeamMonthRange(now time.Time) (int64, int64) {
	loc := now.Location()
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
	return start.Unix(), start.AddDate(0, 1, 0).Unix()
}

func astraAgentUserDisplayName(userId int) (username, displayName string) {
	if userId <= 0 || model.DB == nil {
		return "", ""
	}
	u, err := model.GetUserById(userId, false)
	if err != nil || u == nil {
		return "", ""
	}
	return u.Username, u.DisplayName
}

// astraAgentTeamAudit 记录团队协作审计；非团队资源静默跳过。
func astraAgentTeamAudit(c *gin.Context, teamId, actorId int, action, resourceType string, resourceId int, detail string) {
	if teamId <= 0 || actorId <= 0 {
		return
	}
	username, _ := astraAgentUserDisplayName(actorId)
	ip := ""
	if c != nil && c.Request != nil {
		ip = c.ClientIP()
	}
	_ = model.CreateAstraAgentTeamAudit(&model.AstraAgentTeamAudit{
		TeamId: teamId, UserId: actorId, Username: username,
		Action: action, ResourceType: resourceType, ResourceId: resourceId,
		Detail: astraAgentTruncateRunes(strings.TrimSpace(detail), 1000), Ip: ip,
		CreatedAt: common.GetTimestamp(),
	})
}

func astraAgentAuditTaskAction(c *gin.Context, task *model.AstraAgentTask, action, detail string) {
	if task == nil || action == "" {
		return
	}
	p, _ := model.GetAstraAgentProjectById(task.ProjectId)
	if p == nil || p.TeamId <= 0 {
		return
	}
	userId := c.GetInt("id")
	astraAgentTeamAudit(c, p.TeamId, userId, action, "task", task.Id, detail)
}

// astraAgentTeamQuotaBlocked 返回团队月额度已耗尽的原因；空字符串表示放行。
func astraAgentTeamQuotaBlocked(project *model.AstraAgentProject) string {
	if project == nil || project.TeamId <= 0 {
		return ""
	}
	team, _ := model.GetAstraAgentTeam(project.TeamId)
	if team == nil {
		return "所属团队不存在"
	}
	if team.MonthlyQuotaQuota <= 0 {
		return ""
	}
	start, end := astraAgentTeamMonthRange(time.Now())
	used, _, err := model.SumAstraAgentTeamQuota(team.Id, start, end)
	if err != nil {
		return ""
	}
	if used >= team.MonthlyQuotaQuota {
		return fmt.Sprintf("团队「%s」本月额度已用完（已用 ¥%.2f / 额度 ¥%.2f），请联系团队管理员调高额度或下月再试",
			team.Name, float64(used)/astraAgentQuotaPerCNY, float64(team.MonthlyQuotaQuota)/astraAgentQuotaPerCNY)
	}
	return ""
}

// astraAgentTaskWriteRole 计算当前用户对任务的写权限角色：团队任务看团队角色，个人任务看是否本人。
func astraAgentTaskWriteRole(task *model.AstraAgentTask, userId int) string {
	if task == nil || userId <= 0 {
		return ""
	}
	if task.ProjectId > 0 {
		p, _ := model.GetAstraAgentProjectById(task.ProjectId)
		if p == nil {
			return ""
		}
		if p.TeamId > 0 {
			return model.GetAstraAgentTeamRole(p.TeamId, userId)
		}
		if p.UserId == userId {
			return model.AstraTeamRoleOwner
		}
		return ""
	}
	if task.UserId == userId {
		return model.AstraTeamRoleOwner
	}
	return ""
}

func astraAgentCanWriteTask(task *model.AstraAgentTask, userId int) bool {
	return model.AstraAgentTeamRoleRank(astraAgentTaskWriteRole(task, userId)) >= 2
}

func astraAgentTeamDTO(t *model.AstraAgentTeam, role string, userId int) gin.H {
	if t == nil {
		return nil
	}
	start, end := astraAgentTeamMonthRange(time.Now())
	used, tasks, _ := model.SumAstraAgentTeamQuota(t.Id, start, end)
	ownerName, _ := astraAgentUserDisplayName(t.OwnerId)
	h := gin.H{
		"id":                  t.Id,
		"name":                t.Name,
		"description":         t.Description,
		"owner_id":            t.OwnerId,
		"owner_name":          ownerName,
		"role":                role,
		"monthly_quota":       math.Round(float64(t.MonthlyQuotaQuota)/astraAgentQuotaPerCNY*100) / 100,
		"monthly_used":        math.Round(float64(used)/astraAgentQuotaPerCNY*100) / 100,
		"monthly_tasks":       tasks,
		"monthly_quota_quota": t.MonthlyQuotaQuota,
		"monthly_used_quota":  used,
		"member_count":        model.CountAstraAgentTeamMembers(t.Id),
		"project_count":       model.CountAstraAgentTeamProjects(t.Id),
		"created_at":          t.CreatedAt,
		"updated_at":          t.UpdatedAt,
	}
	if t.MonthlyQuotaQuota > 0 {
		remaining := t.MonthlyQuotaQuota - used
		if remaining < 0 {
			remaining = 0
		}
		h["monthly_remaining"] = math.Round(float64(remaining)/astraAgentQuotaPerCNY*100) / 100
	} else {
		h["monthly_remaining"] = nil
	}
	h["is_self_owner"] = t.OwnerId == userId
	return h
}

func astraAgentValidateTeamName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", fmt.Errorf("团队名称不能为空")
	}
	if utf8.RuneCountInString(name) > astraAgentMaxTeamNameRunes {
		return "", fmt.Errorf("团队名称不能超过 %d 字", astraAgentMaxTeamNameRunes)
	}
	if strings.ContainsAny(name, "\x00\r\n\t") {
		return "", fmt.Errorf("团队名称包含非法字符")
	}
	return name, nil
}

func astraAgentQuotaCNYToQuota(cny float64) (int64, error) {
	if cny == 0 {
		return 0, nil
	}
	if cny < astraAgentMinTeamQuotaCNY || cny > astraAgentMaxTeamQuotaCNY {
		return 0, fmt.Errorf("团队月额度需为 0（不限）或 ¥%.2f 到 ¥%.0f 之间", astraAgentMinTeamQuotaCNY, astraAgentMaxTeamQuotaCNY)
	}
	cny = math.Round(cny*100) / 100
	return int64(math.Ceil(cny * astraAgentQuotaPerCNY)), nil
}

func astraAgentTeamAccess(c *gin.Context, teamId int) (*model.AstraAgentTeam, string, bool) {
	userId := c.GetInt("id")
	team, _ := model.GetAstraAgentTeam(teamId)
	role := model.GetAstraAgentTeamRole(teamId, userId)
	if team == nil || role == "" {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "团队不存在或无权访问"})
		return nil, "", false
	}
	return team, role, true
}

// ---- 团队管理 ----

func AstraAgentListTeams(c *gin.Context) {
	userId := c.GetInt("id")
	list, err := model.ListAstraAgentTeamsByUser(userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取团队列表失败"})
		return
	}
	items := make([]gin.H, 0, len(list))
	for _, t := range list {
		role := model.GetAstraAgentTeamRole(t.Id, userId)
		if role == "" {
			continue
		}
		items = append(items, astraAgentTeamDTO(t, role, userId))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

func AstraAgentCreateTeam(c *gin.Context) {
	userId := c.GetInt("id")
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	name, err := astraAgentValidateTeamName(req.Name)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	desc := strings.TrimSpace(req.Description)
	if utf8.RuneCountInString(desc) > astraAgentMaxTeamDescRunes {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": fmt.Sprintf("团队说明不能超过 %d 字", astraAgentMaxTeamDescRunes)})
		return
	}
	if model.CountAstraAgentTeamsOwned(userId) >= astraAgentMaxTeamsOwned {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": fmt.Sprintf("最多创建 %d 个团队，请先删除不用的团队", astraAgentMaxTeamsOwned)})
		return
	}
	now := common.GetTimestamp()
	team := &model.AstraAgentTeam{
		Name: name, Description: desc, OwnerId: userId,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := model.CreateAstraAgentTeam(team); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "创建团队失败"})
		return
	}
	member := &model.AstraAgentTeamMember{
		TeamId: team.Id, UserId: userId, Role: model.AstraTeamRoleOwner,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := model.CreateAstraAgentTeamMember(member); err != nil {
		_ = model.DeleteAstraAgentTeamCascade(team.Id)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "创建团队失败"})
		return
	}
	astraAgentTeamAudit(c, team.Id, userId, "team.create", "team", team.Id, "创建团队："+name)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraAgentTeamDTO(team, model.AstraTeamRoleOwner, userId)})
}

func AstraAgentGetTeam(c *gin.Context) {
	teamId, _ := strconv.Atoi(c.Param("id"))
	team, role, ok := astraAgentTeamAccess(c, teamId)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraAgentTeamDTO(team, role, c.GetInt("id"))})
}

func AstraAgentUpdateTeam(c *gin.Context) {
	userId := c.GetInt("id")
	teamId, _ := strconv.Atoi(c.Param("id"))
	team, role, ok := astraAgentTeamAccess(c, teamId)
	if !ok {
		return
	}
	if model.AstraAgentTeamRoleRank(role) < 3 {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只有团队所有者或管理员可以修改团队设置"})
		return
	}
	var req struct {
		Name         *string  `json:"name"`
		Description  *string  `json:"description"`
		MonthlyQuota *float64 `json:"monthly_quota"`
	}
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	fields := map[string]any{"updated_at": common.GetTimestamp()}
	if req.Name != nil {
		name, err := astraAgentValidateTeamName(*req.Name)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
		fields["name"] = name
		team.Name = name
	}
	if req.Description != nil {
		desc := strings.TrimSpace(*req.Description)
		if utf8.RuneCountInString(desc) > astraAgentMaxTeamDescRunes {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": fmt.Sprintf("团队说明不能超过 %d 字", astraAgentMaxTeamDescRunes)})
			return
		}
		fields["description"] = desc
		team.Description = desc
	}
	if req.MonthlyQuota != nil {
		q, err := astraAgentQuotaCNYToQuota(*req.MonthlyQuota)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
		fields["monthly_quota_quota"] = q
		team.MonthlyQuotaQuota = q
	}
	if err := model.UpdateAstraAgentTeamFields(team.Id, fields); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存团队设置失败"})
		return
	}
	team.UpdatedAt = common.GetTimestamp()
	astraAgentTeamAudit(c, team.Id, userId, "team.update", "team", team.Id, "更新团队设置")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraAgentTeamDTO(team, role, userId)})
}

func AstraAgentDeleteTeam(c *gin.Context) {
	teamId, _ := strconv.Atoi(c.Param("id"))
	team, role, ok := astraAgentTeamAccess(c, teamId)
	if !ok {
		return
	}
	if role != model.AstraTeamRoleOwner {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只有团队所有者可以解散团队"})
		return
	}
	projects, _ := model.ListAstraAgentTeamProjects(teamId)
	for _, p := range projects {
		if p == nil {
			continue
		}
		if n, _ := model.CountActiveAstraAgentTasksByProjectAny(p.Id); n > 0 {
			c.JSON(http.StatusConflict, gin.H{"success": false, "message": "团队项目还有进行中的任务，请先停止后再解散团队"})
			return
		}
	}
	for _, p := range projects {
		if p == nil {
			continue
		}
		astraAgentRemoveProjectWorktrees(p)
		if dir, ok := astraAgentProjectWorkspacePath(p.Id, p.Workspace); ok {
			if fi, err := os.Lstat(dir); err == nil && fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 {
				_ = os.RemoveAll(dir)
			}
		}
		_ = model.ClearProjectFromAstraAgentTasksAny(p.Id)
		_ = model.DeleteAstraAgentProjectById(p.Id)
	}
	if err := model.DeleteAstraAgentTeamCascade(team.Id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "解散团队失败：" + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"deleted": true, "team_id": teamId}})
}

// ---- 成员管理 ----

func astraAgentTeamMemberDTO(m *model.AstraAgentTeamMember, detail bool) gin.H {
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

func AstraAgentListTeamMembers(c *gin.Context) {
	teamId, _ := strconv.Atoi(c.Param("id"))
	if _, _, ok := astraAgentTeamAccess(c, teamId); !ok {
		return
	}
	members, err := model.ListAstraAgentTeamMembers(teamId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取团队成员失败"})
		return
	}
	items := make([]gin.H, 0, len(members))
	for _, m := range members {
		items = append(items, astraAgentTeamMemberDTO(m, true))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

func AstraAgentAddTeamMember(c *gin.Context) {
	userId := c.GetInt("id")
	teamId, _ := strconv.Atoi(c.Param("id"))
	team, role, ok := astraAgentTeamAccess(c, teamId)
	if !ok {
		return
	}
	if model.AstraAgentTeamRoleRank(role) < 3 {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只有团队所有者或管理员可以添加成员"})
		return
	}
	var req struct {
		Account string `json:"account"`
		Role    string `json:"role"`
	}
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	account := strings.TrimSpace(req.Account)
	if account == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请输入要添加用户的用户名或邮箱"})
		return
	}
	newRole := strings.ToLower(strings.TrimSpace(req.Role))
	if newRole == "" {
		newRole = model.AstraTeamRoleMember
	}
	if newRole != model.AstraTeamRoleAdmin && newRole != model.AstraTeamRoleMember && newRole != model.AstraTeamRoleViewer {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "角色无效，可选 admin / member / viewer"})
		return
	}
	if newRole == model.AstraTeamRoleAdmin && role != model.AstraTeamRoleOwner {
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
	if existing, _ := model.GetAstraAgentTeamMemberByUser(teamId, target.Id); existing != nil {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "该用户已经是团队成员"})
		return
	}
	if model.CountAstraAgentTeamMembers(teamId) >= astraAgentMaxTeamMembers {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": fmt.Sprintf("团队成员数量已达上限（%d 人）", astraAgentMaxTeamMembers)})
		return
	}
	now := common.GetTimestamp()
	m := &model.AstraAgentTeamMember{
		TeamId: teamId, UserId: target.Id, Role: newRole, InvitedBy: userId,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := model.CreateAstraAgentTeamMember(m); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "添加成员失败"})
		return
	}
	_ = model.UpdateAstraAgentTeamFields(team.Id, map[string]any{"updated_at": now})
	astraNotifyTeamJoinedInApp(team, target, newRole)
	astraAgentTeamAudit(c, teamId, userId, "member.add", "member", target.Id, fmt.Sprintf("添加成员 %s，角色 %s", target.Username, newRole))
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraAgentTeamMemberDTO(m, true)})
}

func AstraAgentUpdateTeamMember(c *gin.Context) {
	userId := c.GetInt("id")
	teamId, _ := strconv.Atoi(c.Param("id"))
	memberId, _ := strconv.Atoi(c.Param("memberId"))
	team, actorRole, ok := astraAgentTeamAccess(c, teamId)
	if !ok {
		return
	}
	if model.AstraAgentTeamRoleRank(actorRole) < 3 {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只有团队所有者或管理员可以调整成员角色"})
		return
	}
	m, err := model.GetAstraAgentTeamMember(memberId)
	if err != nil || m == nil || m.TeamId != teamId {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "成员不存在"})
		return
	}
	if m.Role == model.AstraTeamRoleOwner {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "团队所有者角色不能直接修改，请使用转让所有权"})
		return
	}
	var req struct {
		Role string `json:"role"`
	}
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	newRole := strings.ToLower(strings.TrimSpace(req.Role))
	if newRole != model.AstraTeamRoleAdmin && newRole != model.AstraTeamRoleMember && newRole != model.AstraTeamRoleViewer {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "角色无效，可选 admin / member / viewer"})
		return
	}
	if actorRole != model.AstraTeamRoleOwner && (newRole == model.AstraTeamRoleAdmin || m.Role == model.AstraTeamRoleAdmin) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只有团队所有者可以任命或调整管理员"})
		return
	}
	if m.Role == newRole {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": astraAgentTeamMemberDTO(m, true)})
		return
	}
	old := m.Role
	now := common.GetTimestamp()
	if err := model.UpdateAstraAgentTeamMemberFields(m.Id, map[string]any{"role": newRole, "updated_at": now}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存成员角色失败"})
		return
	}
	m.Role = newRole
	m.UpdatedAt = now
	_ = model.UpdateAstraAgentTeamFields(team.Id, map[string]any{"updated_at": now})
	astraAgentTeamAudit(c, teamId, userId, "member.role_update", "member", m.UserId, fmt.Sprintf("成员 %d 角色 %s → %s", m.UserId, old, newRole))
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraAgentTeamMemberDTO(m, true)})
}

func AstraAgentRemoveTeamMember(c *gin.Context) {
	userId := c.GetInt("id")
	teamId, _ := strconv.Atoi(c.Param("id"))
	memberId, _ := strconv.Atoi(c.Param("memberId"))
	team, actorRole, ok := astraAgentTeamAccess(c, teamId)
	if !ok {
		return
	}
	m, err := model.GetAstraAgentTeamMember(memberId)
	if err != nil || m == nil || m.TeamId != teamId {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "成员不存在"})
		return
	}
	if m.Role == model.AstraTeamRoleOwner {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "不能移除团队所有者，请先转让所有权或解散团队"})
		return
	}
	isSelf := m.UserId == userId
	if !isSelf {
		if model.AstraAgentTeamRoleRank(actorRole) < 3 {
			c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只有团队所有者或管理员可以移除成员"})
			return
		}
		if actorRole != model.AstraTeamRoleOwner && m.Role == model.AstraTeamRoleAdmin {
			c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只有团队所有者可以移除管理员"})
			return
		}
	}
	username, _ := astraAgentUserDisplayName(m.UserId)
	if err := model.DeleteAstraAgentTeamMember(m.Id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "移除成员失败"})
		return
	}
	_ = model.DisableAstraAgentTeamResourcesByUser(teamId, m.UserId)
	_ = model.UpdateAstraAgentTeamFields(team.Id, map[string]any{"updated_at": common.GetTimestamp()})
	detail := fmt.Sprintf("移除成员 %s", username)
	if isSelf {
		detail = fmt.Sprintf("成员 %s 主动退出", username)
	}
	astraAgentTeamAudit(c, teamId, userId, "member.remove", "member", m.UserId, detail)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"removed": true, "user_id": m.UserId}})
}

func AstraAgentTransferTeamOwner(c *gin.Context) {
	userId := c.GetInt("id")
	teamId, _ := strconv.Atoi(c.Param("id"))
	team, role, ok := astraAgentTeamAccess(c, teamId)
	if !ok {
		return
	}
	if role != model.AstraTeamRoleOwner {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只有团队所有者可以转让所有权"})
		return
	}
	var req struct {
		UserId int `json:"user_id"`
	}
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	if req.UserId <= 0 || req.UserId == userId {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请选择团队内的其他成员作为新所有者"})
		return
	}
	target, _ := model.GetAstraAgentTeamMemberByUser(teamId, req.UserId)
	oldOwner, _ := model.GetAstraAgentTeamMemberByUser(teamId, userId)
	if target == nil || oldOwner == nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "目标用户不是团队成员"})
		return
	}
	now := common.GetTimestamp()
	if err := model.UpdateAstraAgentTeamMemberFields(target.Id, map[string]any{"role": model.AstraTeamRoleOwner, "updated_at": now}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "转让所有权失败"})
		return
	}
	if err := model.UpdateAstraAgentTeamMemberFields(oldOwner.Id, map[string]any{"role": model.AstraTeamRoleAdmin, "updated_at": now}); err != nil {
		_ = model.UpdateAstraAgentTeamMemberFields(target.Id, map[string]any{"role": target.Role, "updated_at": now})
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "转让所有权失败"})
		return
	}
	if err := model.UpdateAstraAgentTeamFields(team.Id, map[string]any{"owner_id": req.UserId, "updated_at": now}); err != nil {
		_ = model.UpdateAstraAgentTeamMemberFields(target.Id, map[string]any{"role": target.Role, "updated_at": now})
		_ = model.UpdateAstraAgentTeamMemberFields(oldOwner.Id, map[string]any{"role": model.AstraTeamRoleOwner, "updated_at": now})
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "转让所有权失败"})
		return
	}
	team.OwnerId = req.UserId
	team.UpdatedAt = now
	astraAgentTeamAudit(c, teamId, userId, "member.transfer_owner", "team", teamId, fmt.Sprintf("团队所有权转让给用户 #%d", req.UserId))
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraAgentTeamDTO(team, model.AstraTeamRoleAdmin, userId)})
}

// ---- 用量与审计 ----

func AstraAgentTeamUsage(c *gin.Context) {
	teamId, _ := strconv.Atoi(c.Param("id"))
	team, role, ok := astraAgentTeamAccess(c, teamId)
	if !ok {
		return
	}
	start, end := astraAgentTeamMonthRange(time.Now())
	monthUsed, monthTasks, err := model.SumAstraAgentTeamQuota(teamId, start, end)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取团队用量失败"})
		return
	}
	totalUsed, totalTasks, _ := model.SumAstraAgentTeamQuota(teamId, 0, time.Now().Unix()+86400)
	byMember, _ := model.AstraAgentTeamUsageByMember(teamId, start, end)
	byProject, _ := model.AstraAgentTeamUsageByProject(teamId, start, end)
	memberItems := make([]gin.H, 0, len(byMember))
	for _, b := range byMember {
		name, display := astraAgentUserDisplayName(b.UserId)
		memberItems = append(memberItems, gin.H{
			"user_id": b.UserId, "username": name, "display_name": display,
			"task_count": b.TaskCount, "cost": math.Round(float64(b.CostQuota)/astraAgentQuotaPerCNY*100) / 100,
			"cost_quota": b.CostQuota,
		})
	}
	projectItems := make([]gin.H, 0, len(byProject))
	for _, b := range byProject {
		p, _ := model.GetAstraAgentProjectById(b.ProjectId)
		name := ""
		if p != nil {
			name = p.Name
		}
		projectItems = append(projectItems, gin.H{
			"project_id": b.ProjectId, "project_name": name,
			"task_count": b.TaskCount, "cost": math.Round(float64(b.CostQuota)/astraAgentQuotaPerCNY*100) / 100,
			"cost_quota": b.CostQuota,
		})
	}
	var remaining any
	if team.MonthlyQuotaQuota > 0 {
		r := team.MonthlyQuotaQuota - monthUsed
		if r < 0 {
			r = 0
		}
		remaining = math.Round(float64(r)/astraAgentQuotaPerCNY*100) / 100
	} else {
		remaining = nil
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"team_id": teamId, "team_name": team.Name, "role": role,
		"monthly_quota":       math.Round(float64(team.MonthlyQuotaQuota)/astraAgentQuotaPerCNY*100) / 100,
		"monthly_quota_quota": team.MonthlyQuotaQuota,
		"monthly_used":        math.Round(float64(monthUsed)/astraAgentQuotaPerCNY*100) / 100,
		"monthly_used_quota":  monthUsed, "monthly_tasks": monthTasks,
		"monthly_remaining": remaining,
		"total_used":        math.Round(float64(totalUsed)/astraAgentQuotaPerCNY*100) / 100,
		"total_used_quota":  totalUsed, "total_tasks": totalTasks,
		"month_start": start, "month_end": end,
		"by_member": memberItems, "by_project": projectItems,
	}})
}

func AstraAgentTeamAudits(c *gin.Context) {
	teamId, _ := strconv.Atoi(c.Param("id"))
	if _, _, ok := astraAgentTeamAccess(c, teamId); !ok {
		return
	}
	limit, _ := strconv.Atoi(c.Query("limit"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	action := strings.TrimSpace(c.Query("action"))
	resourceType := strings.TrimSpace(c.Query("resource_type"))
	list, err := model.ListAstraAgentTeamAudits(teamId, action, resourceType, limit)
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
