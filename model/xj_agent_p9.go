package model

import (
	"errors"
	"strings"

	"gorm.io/gorm"
)

const (
	XjTeamRoleOwner  = "owner"
	XjTeamRoleAdmin  = "admin"
	XjTeamRoleMember = "member"
	XjTeamRoleViewer = "viewer"
)

func XjAgentTeamRoleRank(role string) int {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case XjTeamRoleOwner:
		return 4
	case XjTeamRoleAdmin:
		return 3
	case XjTeamRoleMember:
		return 2
	case XjTeamRoleViewer:
		return 1
	default:
		return 0
	}
}

func XjAgentTeamRoleValid(role string) bool {
	return XjAgentTeamRoleRank(role) > 0
}

// XjAgentTeam 是团队/组织空间：项目、CI 令牌、定时任务与审计可归属团队共享。
type XjAgentTeam struct {
	Id                int    `gorm:"primaryKey" json:"id"`
	Name              string `gorm:"size:120;not null" json:"name"`
	Description       string `gorm:"type:text" json:"description"`
	OwnerId           int    `gorm:"index;not null" json:"owner_id"`
	MonthlyQuotaQuota int64  `gorm:"default:0" json:"monthly_quota_quota"`
	CreatedAt         int64  `json:"created_at"`
	UpdatedAt         int64  `json:"updated_at"`
}

func (XjAgentTeam) TableName() string { return "xj_agent_teams" }

type XjAgentTeamMember struct {
	Id        int    `gorm:"primaryKey" json:"id"`
	TeamId    int    `gorm:"not null;uniqueIndex:idx_xj_agent_team_member" json:"team_id"`
	UserId    int    `gorm:"not null;uniqueIndex:idx_xj_agent_team_member" json:"user_id"`
	Role      string `gorm:"size:20;not null" json:"role"`
	InvitedBy int    `gorm:"default:0" json:"invited_by"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

func (XjAgentTeamMember) TableName() string { return "xj_agent_team_members" }

type XjAgentTeamAudit struct {
	Id           int    `gorm:"primaryKey" json:"id"`
	TeamId       int    `gorm:"index;not null" json:"team_id"`
	UserId       int    `gorm:"index" json:"user_id"`
	Username     string `gorm:"size:160" json:"username"`
	Action       string `gorm:"size:80;index" json:"action"`
	ResourceType string `gorm:"size:40;index" json:"resource_type"`
	ResourceId   int    `json:"resource_id"`
	Detail       string `gorm:"type:text" json:"detail"`
	Ip           string `gorm:"size:64" json:"ip"`
	CreatedAt    int64  `gorm:"index" json:"created_at"`
}

func (XjAgentTeamAudit) TableName() string { return "xj_agent_team_audits" }

func CreateXjAgentTeam(t *XjAgentTeam) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Create(t).Error
}

func GetXjAgentTeam(id int) (*XjAgentTeam, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var t XjAgentTeam
	err := DB.First(&t, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func ListXjAgentTeamsByUser(userId int) ([]*XjAgentTeam, error) {
	if DB == nil || userId <= 0 {
		return nil, nil
	}
	var list []*XjAgentTeam
	err := DB.Raw(`SELECT t.* FROM xj_agent_teams t JOIN xj_agent_team_members m ON m.team_id = t.id WHERE m.user_id = ? ORDER BY t.updated_at DESC, t.id DESC LIMIT 100`, userId).Scan(&list).Error
	return list, err
}

func UpdateXjAgentTeamFields(id int, fields map[string]any) error {
	if DB == nil || id <= 0 {
		return nil
	}
	return DB.Model(&XjAgentTeam{}).Where("id = ?", id).Updates(fields).Error
}

func DeleteXjAgentTeamCascade(teamId int) error {
	if DB == nil || teamId <= 0 {
		return nil
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var scheduleIds []int
		if err := tx.Model(&XjAgentSchedule{}).Where("team_id = ?", teamId).Pluck("id", &scheduleIds).Error; err != nil {
			return err
		}
		if len(scheduleIds) > 0 {
			if err := tx.Where("schedule_id IN ?", scheduleIds).Delete(&XjAgentScheduleRun{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("team_id = ?", teamId).Delete(&XjAgentSchedule{}).Error; err != nil {
			return err
		}
		if err := tx.Where("team_id = ?", teamId).Delete(&XjAgentCIToken{}).Error; err != nil {
			return err
		}
		var hookIds []int
		if err := tx.Model(&XjAgentGitHook{}).Where("team_id = ?", teamId).Pluck("id", &hookIds).Error; err != nil {
			return err
		}
		if len(hookIds) > 0 {
			if err := tx.Where("hook_id IN ?", hookIds).Delete(&XjAgentGitEvent{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("team_id = ? OR hook_id IN ?", teamId, hookIds).Delete(&XjAgentReview{}).Error; err != nil {
			if len(hookIds) == 0 {
				if err2 := tx.Where("team_id = ?", teamId).Delete(&XjAgentReview{}).Error; err2 != nil {
					return err2
				}
			} else {
				return err
			}
		}
		if err := tx.Where("team_id = ?", teamId).Delete(&XjAgentGitHook{}).Error; err != nil {
			return err
		}
		if err := tx.Where("team_id = ?", teamId).Delete(&XjAgentTeamMember{}).Error; err != nil {
			return err
		}
		if err := tx.Where("team_id = ?", teamId).Delete(&XjAgentTeamAudit{}).Error; err != nil {
			return err
		}
		if err := tx.Where("id = ?", teamId).Delete(&XjAgentTeam{}).Error; err != nil {
			return err
		}
		return nil
	})
}

func GetXjAgentTeamRole(teamId, userId int) string {
	if DB == nil || teamId <= 0 || userId <= 0 {
		return ""
	}
	var m XjAgentTeamMember
	err := DB.Where("team_id = ? AND user_id = ?", teamId, userId).First(&m).Error
	if err != nil {
		return ""
	}
	role := strings.ToLower(strings.TrimSpace(m.Role))
	if !XjAgentTeamRoleValid(role) {
		return ""
	}
	return role
}

func CountXjAgentTeamMembers(teamId int) int64 {
	if DB == nil || teamId <= 0 {
		return 0
	}
	var n int64
	_ = DB.Model(&XjAgentTeamMember{}).Where("team_id = ?", teamId).Count(&n).Error
	return n
}

func CountXjAgentTeamProjects(teamId int) int64 {
	if DB == nil || teamId <= 0 {
		return 0
	}
	var n int64
	_ = DB.Model(&XjAgentProject{}).Where("team_id = ?", teamId).Count(&n).Error
	return n
}

func ListXjAgentTeamProjects(teamId int) ([]*XjAgentProject, error) {
	if DB == nil || teamId <= 0 {
		return nil, nil
	}
	var list []*XjAgentProject
	err := DB.Where("team_id = ?", teamId).Order("id ASC").Find(&list).Error
	return list, err
}

func CountXjAgentTeamsOwned(userId int) int64 {
	if DB == nil || userId <= 0 {
		return 0
	}
	var n int64
	_ = DB.Model(&XjAgentTeam{}).Where("owner_id = ?", userId).Count(&n).Error
	return n
}

func CreateXjAgentTeamMember(m *XjAgentTeamMember) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Create(m).Error
}

func GetXjAgentTeamMember(id int) (*XjAgentTeamMember, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var m XjAgentTeamMember
	err := DB.First(&m, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func GetXjAgentTeamMemberByUser(teamId, userId int) (*XjAgentTeamMember, error) {
	if DB == nil || teamId <= 0 || userId <= 0 {
		return nil, nil
	}
	var m XjAgentTeamMember
	err := DB.Where("team_id = ? AND user_id = ?", teamId, userId).First(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func ListXjAgentTeamMembers(teamId int) ([]*XjAgentTeamMember, error) {
	if DB == nil || teamId <= 0 {
		return nil, nil
	}
	var list []*XjAgentTeamMember
	err := DB.Where("team_id = ?", teamId).Order("CASE role WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 WHEN 'member' THEN 2 ELSE 3 END, id ASC").Find(&list).Error
	return list, err
}

func UpdateXjAgentTeamMemberFields(id int, fields map[string]any) error {
	if DB == nil || id <= 0 {
		return nil
	}
	return DB.Model(&XjAgentTeamMember{}).Where("id = ?", id).Updates(fields).Error
}

func DeleteXjAgentTeamMember(id int) error {
	if DB == nil || id <= 0 {
		return nil
	}
	return DB.Where("id = ?", id).Delete(&XjAgentTeamMember{}).Error
}

func DisableXjAgentTeamResourcesByUser(teamId, userId int) error {
	if DB == nil || teamId <= 0 || userId <= 0 {
		return nil
	}
	if err := DB.Model(&XjAgentCIToken{}).Where("team_id = ? AND user_id = ?", teamId, userId).Update("enabled", false).Error; err != nil {
		return err
	}
	if err := DB.Model(&XjAgentSchedule{}).Where("team_id = ? AND user_id = ?", teamId, userId).
		Updates(map[string]any{"enabled": false, "next_run_at": 0}).Error; err != nil {
		return err
	}
	return DB.Model(&XjAgentGitHook{}).Where("team_id = ? AND user_id = ?", teamId, userId).Update("enabled", false).Error
}

func CreateXjAgentTeamAudit(a *XjAgentTeamAudit) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Create(a).Error
}

func ListXjAgentTeamAudits(teamId int, action, resourceType string, limit int) ([]*XjAgentTeamAudit, error) {
	if DB == nil || teamId <= 0 {
		return nil, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var list []*XjAgentTeamAudit
	q := DB.Where("team_id = ?", teamId)
	if strings.TrimSpace(action) != "" {
		q = q.Where("action = ?", strings.TrimSpace(action))
	}
	if strings.TrimSpace(resourceType) != "" {
		q = q.Where("resource_type = ?", strings.TrimSpace(resourceType))
	}
	err := q.Order("id DESC").Limit(limit).Find(&list).Error
	return list, err
}

// XjAgentTeamUsageBucket 是团队用量聚合的一行（按成员或按项目）。
type XjAgentTeamUsageBucket struct {
	UserId    int
	ProjectId int
	TaskCount int64
	CostQuota int64
}

func SumXjAgentTeamQuota(teamId int, startTs, endTs int64) (costQuota int64, taskCount int64, err error) {
	if DB == nil || teamId <= 0 {
		return 0, 0, nil
	}
	row := struct {
		CostQuota int64
		TaskCount int64
	}{}
	err = DB.Raw(`SELECT COALESCE(SUM(t.cost_quota),0) AS cost_quota, COUNT(t.id) AS task_count
		FROM xj_agent_tasks t JOIN xj_agent_projects p ON p.id = t.project_id
		WHERE p.team_id = ? AND t.created_at >= ? AND t.created_at < ?`, teamId, startTs, endTs).Scan(&row).Error
	return row.CostQuota, row.TaskCount, err
}

func XjAgentTeamUsageByMember(teamId int, startTs, endTs int64) ([]XjAgentTeamUsageBucket, error) {
	if DB == nil || teamId <= 0 {
		return nil, nil
	}
	var out []XjAgentTeamUsageBucket
	err := DB.Raw(`SELECT t.user_id AS user_id, COUNT(t.id) AS task_count, COALESCE(SUM(t.cost_quota),0) AS cost_quota
		FROM xj_agent_tasks t JOIN xj_agent_projects p ON p.id = t.project_id
		WHERE p.team_id = ? AND t.created_at >= ? AND t.created_at < ?
		GROUP BY t.user_id ORDER BY cost_quota DESC, task_count DESC`, teamId, startTs, endTs).Scan(&out).Error
	return out, err
}

func XjAgentTeamUsageByProject(teamId int, startTs, endTs int64) ([]XjAgentTeamUsageBucket, error) {
	if DB == nil || teamId <= 0 {
		return nil, nil
	}
	var out []XjAgentTeamUsageBucket
	err := DB.Raw(`SELECT t.project_id AS project_id, COUNT(t.id) AS task_count, COALESCE(SUM(t.cost_quota),0) AS cost_quota
		FROM xj_agent_tasks t JOIN xj_agent_projects p ON p.id = t.project_id
		WHERE p.team_id = ? AND t.created_at >= ? AND t.created_at < ?
		GROUP BY t.project_id ORDER BY cost_quota DESC, task_count DESC`, teamId, startTs, endTs).Scan(&out).Error
	return out, err
}

// FindActiveUserByAccount 按用户名或邮箱查找启用中的用户（用于团队添加成员）。
func FindActiveUserByAccount(account string) (*User, error) {
	if DB == nil {
		return nil, nil
	}
	account = strings.TrimSpace(account)
	if account == "" {
		return nil, nil
	}
	var u User
	err := DB.Where("username = ? OR LOWER(email) = ?", account, strings.ToLower(account)).First(&u).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if u.Status != 1 {
		return nil, nil
	}
	return &u, nil
}

// ---- 团队项目、任务访问辅助 ----

func GetXjAgentProjectById(id int) (*XjAgentProject, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var p XjAgentProject
	err := DB.First(&p, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func GetXjAgentProjectAccess(projectId, userId int) (*XjAgentProject, string) {
	p, _ := GetXjAgentProjectById(projectId)
	if p == nil {
		return nil, ""
	}
	if p.TeamId > 0 {
		return p, GetXjAgentTeamRole(p.TeamId, userId)
	}
	if p.UserId == userId {
		return p, XjTeamRoleOwner
	}
	return p, ""
}

func ListXjAgentProjectsAccessible(userId int) ([]*XjAgentProject, map[int]string, error) {
	roles := map[int]string{}
	if DB == nil || userId <= 0 {
		return nil, roles, nil
	}
	var rows []*XjAgentProject
	err := DB.Raw(`SELECT DISTINCT p.* FROM xj_agent_projects p
		WHERE p.user_id = ? OR p.team_id IN (SELECT team_id FROM xj_agent_team_members WHERE user_id = ?)
		ORDER BY p.updated_at DESC, p.id DESC LIMIT 200`, userId, userId).Scan(&rows).Error
	if err != nil {
		return nil, roles, err
	}
	out := make([]*XjAgentProject, 0, len(rows))
	for _, p := range rows {
		var role string
		if p.TeamId > 0 {
			role = GetXjAgentTeamRole(p.TeamId, userId)
		} else if p.UserId == userId {
			role = XjTeamRoleOwner
		}
		if role == "" {
			continue
		}
		roles[p.Id] = role
		out = append(out, p)
	}
	return out, roles, nil
}

func UpdateXjAgentProjectById(id int, fields map[string]any) error {
	if DB == nil || id <= 0 {
		return nil
	}
	return DB.Model(&XjAgentProject{}).Where("id = ?", id).Updates(fields).Error
}

func DeleteXjAgentProjectById(id int) error {
	if DB == nil || id <= 0 {
		return nil
	}
	return DB.Where("id = ?", id).Delete(&XjAgentProject{}).Error
}

func ListXjAgentTasksByProjectAny(projectId, limit int) ([]*XjAgentTask, error) {
	if DB == nil || projectId <= 0 {
		return nil, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 60
	}
	var list []*XjAgentTask
	err := DB.Where("project_id = ?", projectId).Order("id DESC").Limit(limit).Find(&list).Error
	return list, err
}

func CountActiveXjAgentTasksByProjectAny(projectId int) (int64, error) {
	if DB == nil || projectId <= 0 {
		return 0, nil
	}
	var n int64
	err := DB.Model(&XjAgentTask{}).Where("project_id = ? AND status IN ?", projectId, []string{"queued", "running", "waiting_approval"}).Count(&n).Error
	return n, err
}

func CountXjAgentTasksByProjectAny(projectId int) int64 {
	if DB == nil || projectId <= 0 {
		return 0
	}
	var n int64
	_ = DB.Model(&XjAgentTask{}).Where("project_id = ?", projectId).Count(&n).Error
	return n
}

func ClearProjectFromXjAgentTasksAny(projectId int) error {
	if DB == nil || projectId <= 0 {
		return nil
	}
	return DB.Model(&XjAgentTask{}).Where("project_id = ?", projectId).Update("project_id", 0).Error
}

func ListXjAgentTasksAccessible(userId, limit int) ([]*XjAgentTask, error) {
	if DB == nil || userId <= 0 {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	var list []*XjAgentTask
	err := DB.Raw(`SELECT DISTINCT t.* FROM xj_agent_tasks t
		WHERE t.user_id = ? OR t.project_id IN (
			SELECT p.id FROM xj_agent_projects p JOIN xj_agent_team_members m ON m.team_id = p.team_id WHERE m.user_id = ?
		) ORDER BY t.id DESC LIMIT ?`, userId, userId, limit).Scan(&list).Error
	return list, err
}

func XjAgentTaskAccessRole(t *XjAgentTask, userId int) string {
	if t == nil {
		return ""
	}
	if t.ProjectId > 0 {
		_, role := GetXjAgentProjectAccess(t.ProjectId, userId)
		if role != "" {
			return role
		}
		if t.UserId == userId {
			return XjTeamRoleOwner
		}
		return ""
	}
	if t.UserId == userId {
		return XjTeamRoleOwner
	}
	return ""
}

// getXjAgentTaskVisible 供 GetXjAgentTask 使用：本人的任务始终可见；团队项目任务对本团队成员可见。
func getXjAgentTaskVisible(id, userId int) (*XjAgentTask, error) {
	if DB == nil || id <= 0 || userId <= 0 {
		return nil, nil
	}
	t, err := GetXjAgentTaskById(id)
	if err != nil || t == nil {
		return nil, err
	}
	if t.UserId == userId {
		return t, nil
	}
	if t.ProjectId > 0 {
		if role := GetXjAgentProjectAccessRole(t.ProjectId, userId); role != "" {
			return t, nil
		}
	}
	return nil, nil
}

func GetXjAgentProjectAccessRole(projectId, userId int) string {
	p, _ := GetXjAgentProjectById(projectId)
	if p == nil {
		return ""
	}
	if p.TeamId > 0 {
		return GetXjAgentTeamRole(p.TeamId, userId)
	}
	if p.UserId == userId {
		return XjTeamRoleOwner
	}
	return ""
}

func GetXjAgentCITokenById(id int) (*XjAgentCIToken, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var t XjAgentCIToken
	err := DB.First(&t, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func ListXjAgentCITokensAccessible(userId int) ([]*XjAgentCIToken, error) {
	if DB == nil || userId <= 0 {
		return nil, nil
	}
	var list []*XjAgentCIToken
	err := DB.Raw(`SELECT DISTINCT t.* FROM xj_agent_ci_tokens t
		WHERE t.user_id = ? OR t.team_id IN (SELECT team_id FROM xj_agent_team_members WHERE user_id = ?)
		ORDER BY t.id DESC LIMIT 100`, userId, userId).Scan(&list).Error
	return list, err
}

func GetXjAgentScheduleById(id int) (*XjAgentSchedule, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var s XjAgentSchedule
	err := DB.First(&s, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func ListXjAgentSchedulesAccessible(userId, projectId int) ([]*XjAgentSchedule, error) {
	if DB == nil || userId <= 0 {
		return nil, nil
	}
	q := DB.Raw(`SELECT DISTINCT s.* FROM xj_agent_schedules s
		WHERE (s.user_id = ? OR s.team_id IN (SELECT team_id FROM xj_agent_team_members WHERE user_id = ?))
		`+(func() string {
		if projectId > 0 {
			return "AND s.project_id = ? "
		}
		return ""
	})()+`ORDER BY s.id DESC LIMIT 100`, func() []any {
		if projectId > 0 {
			return []any{userId, userId, projectId}
		}
		return []any{userId, userId}
	}()...)
	var list []*XjAgentSchedule
	err := q.Scan(&list).Error
	return list, err
}

// ---- 团队任务写操作：鉴权由 controller 通过团队角色完成，这里只按任务 ID 做状态机更新 ----

func UpdateXjAgentTaskIfStatusAny(id int, statuses []string, fields map[string]any) (bool, error) {
	if DB == nil || id <= 0 {
		return false, errors.New("任务不存在")
	}
	res := DB.Model(&XjAgentTask{}).Where("id = ? AND status IN ?", id, statuses).Updates(fields)
	return res.RowsAffected == 1, res.Error
}

func UpdateXjAgentTaskIfActiveAny(id int, fields map[string]any) (bool, error) {
	return UpdateXjAgentTaskIfStatusAny(id, []string{"queued", "running", "waiting_approval"}, fields)
}

func UpdateXjAgentTaskIfStatusWithActiveLimitAny(id, actingUserId int, statuses []string, fields map[string]any, limit int) (updated bool, limitHit bool, err error) {
	if limit <= 0 {
		limit = XjAgentUserMaxActiveTasks(actingUserId)
	}
	xjAgentActiveCreateMu.Lock()
	defer xjAgentActiveCreateMu.Unlock()
	var n int64
	if err := DB.Model(&XjAgentTask{}).
		Where("user_id = ? AND id <> ? AND status IN ?", actingUserId, id, []string{"queued", "running", "waiting_approval"}).
		Count(&n).Error; err != nil {
		return false, false, err
	}
	if n >= int64(limit) {
		return false, true, nil
	}
	ok, err := UpdateXjAgentTaskIfStatusAny(id, statuses, fields)
	if err != nil {
		return false, false, err
	}
	return ok, false, nil
}

func ListXjAgentScheduleRunsAccessible(userId, scheduleId, limit int) ([]*XjAgentScheduleRun, error) {
	if DB == nil || userId <= 0 {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	args := []any{userId, userId}
	sql := `SELECT DISTINCT r.* FROM xj_agent_schedule_runs r
		WHERE (r.user_id = ? OR r.schedule_id IN (
			SELECT s.id FROM xj_agent_schedules s
			WHERE s.team_id IN (SELECT team_id FROM xj_agent_team_members WHERE user_id = ?)
		))`
	if scheduleId > 0 {
		sql += " AND r.schedule_id = ?"
		args = append(args, scheduleId)
	}
	sql += " ORDER BY r.id DESC LIMIT ?"
	args = append(args, limit)
	var list []*XjAgentScheduleRun
	err := DB.Raw(sql, args...).Scan(&list).Error
	return list, err
}
