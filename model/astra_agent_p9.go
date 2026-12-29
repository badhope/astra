package model

import (
	"errors"
	"strings"

	"gorm.io/gorm"
)

const (
	AstraTeamRoleOwner  = "owner"
	AstraTeamRoleAdmin  = "admin"
	AstraTeamRoleMember = "member"
	AstraTeamRoleViewer = "viewer"
)

func AstraAgentTeamRoleRank(role string) int {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case AstraTeamRoleOwner:
		return 4
	case AstraTeamRoleAdmin:
		return 3
	case AstraTeamRoleMember:
		return 2
	case AstraTeamRoleViewer:
		return 1
	default:
		return 0
	}
}

func AstraAgentTeamRoleValid(role string) bool {
	return AstraAgentTeamRoleRank(role) > 0
}

// AstraAgentTeam 是团队/组织空间：项目、CI 令牌、定时任务与审计可归属团队共享。
type AstraAgentTeam struct {
	Id                int    `gorm:"primaryKey" json:"id"`
	Name              string `gorm:"size:120;not null" json:"name"`
	Description       string `gorm:"type:text" json:"description"`
	OwnerId           int    `gorm:"index;not null" json:"owner_id"`
	MonthlyQuotaQuota int64  `gorm:"default:0" json:"monthly_quota_quota"`
	CreatedAt         int64  `json:"created_at"`
	UpdatedAt         int64  `json:"updated_at"`
}

func (AstraAgentTeam) TableName() string { return "astra_agent_teams" }

type AstraAgentTeamMember struct {
	Id        int    `gorm:"primaryKey" json:"id"`
	TeamId    int    `gorm:"not null;uniqueIndex:idx_astra_agent_team_member" json:"team_id"`
	UserId    int    `gorm:"not null;uniqueIndex:idx_astra_agent_team_member" json:"user_id"`
	Role      string `gorm:"size:20;not null" json:"role"`
	InvitedBy int    `gorm:"default:0" json:"invited_by"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

func (AstraAgentTeamMember) TableName() string { return "astra_agent_team_members" }

type AstraAgentTeamAudit struct {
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

func (AstraAgentTeamAudit) TableName() string { return "astra_agent_team_audits" }

func CreateAstraAgentTeam(t *AstraAgentTeam) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Create(t).Error
}

func GetAstraAgentTeam(id int) (*AstraAgentTeam, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var t AstraAgentTeam
	err := DB.First(&t, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func ListAstraAgentTeamsByUser(userId int) ([]*AstraAgentTeam, error) {
	if DB == nil || userId <= 0 {
		return nil, nil
	}
	var list []*AstraAgentTeam
	err := DB.Raw(`SELECT t.* FROM astra_agent_teams t JOIN astra_agent_team_members m ON m.team_id = t.id WHERE m.user_id = ? ORDER BY t.updated_at DESC, t.id DESC LIMIT 100`, userId).Scan(&list).Error
	return list, err
}

func UpdateAstraAgentTeamFields(id int, fields map[string]any) error {
	if DB == nil || id <= 0 {
		return nil
	}
	return DB.Model(&AstraAgentTeam{}).Where("id = ?", id).Updates(fields).Error
}

func DeleteAstraAgentTeamCascade(teamId int) error {
	if DB == nil || teamId <= 0 {
		return nil
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var scheduleIds []int
		if err := tx.Model(&AstraAgentSchedule{}).Where("team_id = ?", teamId).Pluck("id", &scheduleIds).Error; err != nil {
			return err
		}
		if len(scheduleIds) > 0 {
			if err := tx.Where("schedule_id IN ?", scheduleIds).Delete(&AstraAgentScheduleRun{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("team_id = ?", teamId).Delete(&AstraAgentSchedule{}).Error; err != nil {
			return err
		}
		if err := tx.Where("team_id = ?", teamId).Delete(&AstraAgentCIToken{}).Error; err != nil {
			return err
		}
		var hookIds []int
		if err := tx.Model(&AstraAgentGitHook{}).Where("team_id = ?", teamId).Pluck("id", &hookIds).Error; err != nil {
			return err
		}
		if len(hookIds) > 0 {
			if err := tx.Where("hook_id IN ?", hookIds).Delete(&AstraAgentGitEvent{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("team_id = ? OR hook_id IN ?", teamId, hookIds).Delete(&AstraAgentReview{}).Error; err != nil {
			if len(hookIds) == 0 {
				if err2 := tx.Where("team_id = ?", teamId).Delete(&AstraAgentReview{}).Error; err2 != nil {
					return err2
				}
			} else {
				return err
			}
		}
		if err := tx.Where("team_id = ?", teamId).Delete(&AstraAgentGitHook{}).Error; err != nil {
			return err
		}
		if err := tx.Where("team_id = ?", teamId).Delete(&AstraAgentTeamMember{}).Error; err != nil {
			return err
		}
		if err := tx.Where("team_id = ?", teamId).Delete(&AstraAgentTeamAudit{}).Error; err != nil {
			return err
		}
		if err := tx.Where("id = ?", teamId).Delete(&AstraAgentTeam{}).Error; err != nil {
			return err
		}
		return nil
	})
}

func GetAstraAgentTeamRole(teamId, userId int) string {
	if DB == nil || teamId <= 0 || userId <= 0 {
		return ""
	}
	var m AstraAgentTeamMember
	err := DB.Where("team_id = ? AND user_id = ?", teamId, userId).First(&m).Error
	if err != nil {
		return ""
	}
	role := strings.ToLower(strings.TrimSpace(m.Role))
	if !AstraAgentTeamRoleValid(role) {
		return ""
	}
	return role
}

func CountAstraAgentTeamMembers(teamId int) int64 {
	if DB == nil || teamId <= 0 {
		return 0
	}
	var n int64
	_ = DB.Model(&AstraAgentTeamMember{}).Where("team_id = ?", teamId).Count(&n).Error
	return n
}

func CountAstraAgentTeamProjects(teamId int) int64 {
	if DB == nil || teamId <= 0 {
		return 0
	}
	var n int64
	_ = DB.Model(&AstraAgentProject{}).Where("team_id = ?", teamId).Count(&n).Error
	return n
}

func ListAstraAgentTeamProjects(teamId int) ([]*AstraAgentProject, error) {
	if DB == nil || teamId <= 0 {
		return nil, nil
	}
	var list []*AstraAgentProject
	err := DB.Where("team_id = ?", teamId).Order("id ASC").Find(&list).Error
	return list, err
}

func CountAstraAgentTeamsOwned(userId int) int64 {
	if DB == nil || userId <= 0 {
		return 0
	}
	var n int64
	_ = DB.Model(&AstraAgentTeam{}).Where("owner_id = ?", userId).Count(&n).Error
	return n
}

func CreateAstraAgentTeamMember(m *AstraAgentTeamMember) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Create(m).Error
}

func GetAstraAgentTeamMember(id int) (*AstraAgentTeamMember, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var m AstraAgentTeamMember
	err := DB.First(&m, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func GetAstraAgentTeamMemberByUser(teamId, userId int) (*AstraAgentTeamMember, error) {
	if DB == nil || teamId <= 0 || userId <= 0 {
		return nil, nil
	}
	var m AstraAgentTeamMember
	err := DB.Where("team_id = ? AND user_id = ?", teamId, userId).First(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func ListAstraAgentTeamMembers(teamId int) ([]*AstraAgentTeamMember, error) {
	if DB == nil || teamId <= 0 {
		return nil, nil
	}
	var list []*AstraAgentTeamMember
	err := DB.Where("team_id = ?", teamId).Order("CASE role WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 WHEN 'member' THEN 2 ELSE 3 END, id ASC").Find(&list).Error
	return list, err
}

func UpdateAstraAgentTeamMemberFields(id int, fields map[string]any) error {
	if DB == nil || id <= 0 {
		return nil
	}
	return DB.Model(&AstraAgentTeamMember{}).Where("id = ?", id).Updates(fields).Error
}

func DeleteAstraAgentTeamMember(id int) error {
	if DB == nil || id <= 0 {
		return nil
	}
	return DB.Where("id = ?", id).Delete(&AstraAgentTeamMember{}).Error
}

func DisableAstraAgentTeamResourcesByUser(teamId, userId int) error {
	if DB == nil || teamId <= 0 || userId <= 0 {
		return nil
	}
	if err := DB.Model(&AstraAgentCIToken{}).Where("team_id = ? AND user_id = ?", teamId, userId).Update("enabled", false).Error; err != nil {
		return err
	}
	if err := DB.Model(&AstraAgentSchedule{}).Where("team_id = ? AND user_id = ?", teamId, userId).
		Updates(map[string]any{"enabled": false, "next_run_at": 0}).Error; err != nil {
		return err
	}
	return DB.Model(&AstraAgentGitHook{}).Where("team_id = ? AND user_id = ?", teamId, userId).Update("enabled", false).Error
}

func CreateAstraAgentTeamAudit(a *AstraAgentTeamAudit) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Create(a).Error
}

func ListAstraAgentTeamAudits(teamId int, action, resourceType string, limit int) ([]*AstraAgentTeamAudit, error) {
	if DB == nil || teamId <= 0 {
		return nil, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var list []*AstraAgentTeamAudit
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

// AstraAgentTeamUsageBucket 是团队用量聚合的一行（按成员或按项目）。
type AstraAgentTeamUsageBucket struct {
	UserId    int
	ProjectId int
	TaskCount int64
	CostQuota int64
}

func SumAstraAgentTeamQuota(teamId int, startTs, endTs int64) (costQuota int64, taskCount int64, err error) {
	if DB == nil || teamId <= 0 {
		return 0, 0, nil
	}
	row := struct {
		CostQuota int64
		TaskCount int64
	}{}
	err = DB.Raw(`SELECT COALESCE(SUM(t.cost_quota),0) AS cost_quota, COUNT(t.id) AS task_count
		FROM astra_agent_tasks t JOIN astra_agent_projects p ON p.id = t.project_id
		WHERE p.team_id = ? AND t.created_at >= ? AND t.created_at < ?`, teamId, startTs, endTs).Scan(&row).Error
	return row.CostQuota, row.TaskCount, err
}

func AstraAgentTeamUsageByMember(teamId int, startTs, endTs int64) ([]AstraAgentTeamUsageBucket, error) {
	if DB == nil || teamId <= 0 {
		return nil, nil
	}
	var out []AstraAgentTeamUsageBucket
	err := DB.Raw(`SELECT t.user_id AS user_id, COUNT(t.id) AS task_count, COALESCE(SUM(t.cost_quota),0) AS cost_quota
		FROM astra_agent_tasks t JOIN astra_agent_projects p ON p.id = t.project_id
		WHERE p.team_id = ? AND t.created_at >= ? AND t.created_at < ?
		GROUP BY t.user_id ORDER BY cost_quota DESC, task_count DESC`, teamId, startTs, endTs).Scan(&out).Error
	return out, err
}

func AstraAgentTeamUsageByProject(teamId int, startTs, endTs int64) ([]AstraAgentTeamUsageBucket, error) {
	if DB == nil || teamId <= 0 {
		return nil, nil
	}
	var out []AstraAgentTeamUsageBucket
	err := DB.Raw(`SELECT t.project_id AS project_id, COUNT(t.id) AS task_count, COALESCE(SUM(t.cost_quota),0) AS cost_quota
		FROM astra_agent_tasks t JOIN astra_agent_projects p ON p.id = t.project_id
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

func GetAstraAgentProjectById(id int) (*AstraAgentProject, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var p AstraAgentProject
	err := DB.First(&p, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func GetAstraAgentProjectAccess(projectId, userId int) (*AstraAgentProject, string) {
	p, _ := GetAstraAgentProjectById(projectId)
	if p == nil {
		return nil, ""
	}
	if p.TeamId > 0 {
		return p, GetAstraAgentTeamRole(p.TeamId, userId)
	}
	if p.UserId == userId {
		return p, AstraTeamRoleOwner
	}
	return p, ""
}

func ListAstraAgentProjectsAccessible(userId int) ([]*AstraAgentProject, map[int]string, error) {
	roles := map[int]string{}
	if DB == nil || userId <= 0 {
		return nil, roles, nil
	}
	var rows []*AstraAgentProject
	err := DB.Raw(`SELECT DISTINCT p.* FROM astra_agent_projects p
		WHERE p.user_id = ? OR p.team_id IN (SELECT team_id FROM astra_agent_team_members WHERE user_id = ?)
		ORDER BY p.updated_at DESC, p.id DESC LIMIT 200`, userId, userId).Scan(&rows).Error
	if err != nil {
		return nil, roles, err
	}
	out := make([]*AstraAgentProject, 0, len(rows))
	for _, p := range rows {
		var role string
		if p.TeamId > 0 {
			role = GetAstraAgentTeamRole(p.TeamId, userId)
		} else if p.UserId == userId {
			role = AstraTeamRoleOwner
		}
		if role == "" {
			continue
		}
		roles[p.Id] = role
		out = append(out, p)
	}
	return out, roles, nil
}

func UpdateAstraAgentProjectById(id int, fields map[string]any) error {
	if DB == nil || id <= 0 {
		return nil
	}
	return DB.Model(&AstraAgentProject{}).Where("id = ?", id).Updates(fields).Error
}

func DeleteAstraAgentProjectById(id int) error {
	if DB == nil || id <= 0 {
		return nil
	}
	return DB.Where("id = ?", id).Delete(&AstraAgentProject{}).Error
}

func ListAstraAgentTasksByProjectAny(projectId, limit int) ([]*AstraAgentTask, error) {
	if DB == nil || projectId <= 0 {
		return nil, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 60
	}
	var list []*AstraAgentTask
	err := DB.Where("project_id = ?", projectId).Order("id DESC").Limit(limit).Find(&list).Error
	return list, err
}

func CountActiveAstraAgentTasksByProjectAny(projectId int) (int64, error) {
	if DB == nil || projectId <= 0 {
		return 0, nil
	}
	var n int64
	err := DB.Model(&AstraAgentTask{}).Where("project_id = ? AND status IN ?", projectId, []string{"queued", "running", "waiting_approval"}).Count(&n).Error
	return n, err
}

func CountAstraAgentTasksByProjectAny(projectId int) int64 {
	if DB == nil || projectId <= 0 {
		return 0
	}
	var n int64
	_ = DB.Model(&AstraAgentTask{}).Where("project_id = ?", projectId).Count(&n).Error
	return n
}

func ClearProjectFromAstraAgentTasksAny(projectId int) error {
	if DB == nil || projectId <= 0 {
		return nil
	}
	return DB.Model(&AstraAgentTask{}).Where("project_id = ?", projectId).Update("project_id", 0).Error
}

func ListAstraAgentTasksAccessible(userId, limit int) ([]*AstraAgentTask, error) {
	if DB == nil || userId <= 0 {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	var list []*AstraAgentTask
	err := DB.Raw(`SELECT DISTINCT t.* FROM astra_agent_tasks t
		WHERE t.user_id = ? OR t.project_id IN (
			SELECT p.id FROM astra_agent_projects p JOIN astra_agent_team_members m ON m.team_id = p.team_id WHERE m.user_id = ?
		) ORDER BY t.id DESC LIMIT ?`, userId, userId, limit).Scan(&list).Error
	return list, err
}

func AstraAgentTaskAccessRole(t *AstraAgentTask, userId int) string {
	if t == nil {
		return ""
	}
	if t.ProjectId > 0 {
		_, role := GetAstraAgentProjectAccess(t.ProjectId, userId)
		if role != "" {
			return role
		}
		if t.UserId == userId {
			return AstraTeamRoleOwner
		}
		return ""
	}
	if t.UserId == userId {
		return AstraTeamRoleOwner
	}
	return ""
}

// getAstraAgentTaskVisible 供 GetAstraAgentTask 使用：本人的任务始终可见；团队项目任务对本团队成员可见。
func getAstraAgentTaskVisible(id, userId int) (*AstraAgentTask, error) {
	if DB == nil || id <= 0 || userId <= 0 {
		return nil, nil
	}
	t, err := GetAstraAgentTaskById(id)
	if err != nil || t == nil {
		return nil, err
	}
	if t.UserId == userId {
		return t, nil
	}
	if t.ProjectId > 0 {
		if role := GetAstraAgentProjectAccessRole(t.ProjectId, userId); role != "" {
			return t, nil
		}
	}
	return nil, nil
}

func GetAstraAgentProjectAccessRole(projectId, userId int) string {
	p, _ := GetAstraAgentProjectById(projectId)
	if p == nil {
		return ""
	}
	if p.TeamId > 0 {
		return GetAstraAgentTeamRole(p.TeamId, userId)
	}
	if p.UserId == userId {
		return AstraTeamRoleOwner
	}
	return ""
}

func GetAstraAgentCITokenById(id int) (*AstraAgentCIToken, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var t AstraAgentCIToken
	err := DB.First(&t, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func ListAstraAgentCITokensAccessible(userId int) ([]*AstraAgentCIToken, error) {
	if DB == nil || userId <= 0 {
		return nil, nil
	}
	var list []*AstraAgentCIToken
	err := DB.Raw(`SELECT DISTINCT t.* FROM astra_agent_ci_tokens t
		WHERE t.user_id = ? OR t.team_id IN (SELECT team_id FROM astra_agent_team_members WHERE user_id = ?)
		ORDER BY t.id DESC LIMIT 100`, userId, userId).Scan(&list).Error
	return list, err
}

func GetAstraAgentScheduleById(id int) (*AstraAgentSchedule, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var s AstraAgentSchedule
	err := DB.First(&s, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func ListAstraAgentSchedulesAccessible(userId, projectId int) ([]*AstraAgentSchedule, error) {
	if DB == nil || userId <= 0 {
		return nil, nil
	}
	q := DB.Raw(`SELECT DISTINCT s.* FROM astra_agent_schedules s
		WHERE (s.user_id = ? OR s.team_id IN (SELECT team_id FROM astra_agent_team_members WHERE user_id = ?))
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
	var list []*AstraAgentSchedule
	err := q.Scan(&list).Error
	return list, err
}

// ---- 团队任务写操作：鉴权由 controller 通过团队角色完成，这里只按任务 ID 做状态机更新 ----

func UpdateAstraAgentTaskIfStatusAny(id int, statuses []string, fields map[string]any) (bool, error) {
	if DB == nil || id <= 0 {
		return false, errors.New("任务不存在")
	}
	res := DB.Model(&AstraAgentTask{}).Where("id = ? AND status IN ?", id, statuses).Updates(fields)
	return res.RowsAffected == 1, res.Error
}

func UpdateAstraAgentTaskIfActiveAny(id int, fields map[string]any) (bool, error) {
	return UpdateAstraAgentTaskIfStatusAny(id, []string{"queued", "running", "waiting_approval"}, fields)
}

func UpdateAstraAgentTaskIfStatusWithActiveLimitAny(id, ownerUserId int, statuses []string, fields map[string]any, limit int) (updated bool, limitHit bool, err error) {
	return updateAstraAgentTaskIfStatusWithActiveLimitDB(id, ownerUserId, statuses, fields, limit, true)
}

func ListAstraAgentScheduleRunsAccessible(userId, scheduleId, limit int) ([]*AstraAgentScheduleRun, error) {
	if DB == nil || userId <= 0 {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	args := []any{userId, userId}
	sql := `SELECT DISTINCT r.* FROM astra_agent_schedule_runs r
		WHERE (r.user_id = ? OR r.schedule_id IN (
			SELECT s.id FROM astra_agent_schedules s
			WHERE s.team_id IN (SELECT team_id FROM astra_agent_team_members WHERE user_id = ?)
		))`
	if scheduleId > 0 {
		sql += " AND r.schedule_id = ?"
		args = append(args, scheduleId)
	}
	sql += " ORDER BY r.id DESC LIMIT ?"
	args = append(args, limit)
	var list []*AstraAgentScheduleRun
	err := DB.Raw(sql, args...).Scan(&list).Error
	return list, err
}
