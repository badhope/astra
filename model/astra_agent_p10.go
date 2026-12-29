package model

import (
	"errors"
	"strings"

	"gorm.io/gorm"
)

// AstraAgentReview 是一次 PR/MR 自动代码审查记录。
// FindingsJson 保存结构化问题列表；Verdict 由服务端按严重级别与阻断阈值计算，避免模型自行判定。
type AstraAgentReview struct {
	Id           int    `gorm:"primaryKey" json:"id"`
	UserId       int    `gorm:"index;not null" json:"user_id"`
	TeamId       int    `gorm:"index;default:0" json:"team_id"`
	ProjectId    int    `gorm:"index;not null" json:"project_id"`
	HookId       int    `gorm:"index;default:0" json:"hook_id"`
	GitEventId   int    `gorm:"index;default:0" json:"git_event_id"`
	TaskId       int    `gorm:"index;default:0" json:"task_id"`
	FixTaskId    int    `gorm:"index;default:0" json:"fix_task_id"`
	FixBranch    string `gorm:"size:160;default:''" json:"fix_branch"`
	FixRemoteUrl string `gorm:"size:500;default:''" json:"-"`
	FixRemoteRef string `gorm:"size:200;default:''" json:"fix_remote_ref"`
	FixRemoteSha string `gorm:"size:64;default:''" json:"fix_remote_sha"`
	FixCommit    string `gorm:"size:64;default:''" json:"fix_commit"`
	FixPushed    bool   `json:"fix_pushed"`
	FixPushError string `gorm:"size:600;default:''" json:"fix_push_error"`
	Provider     string `gorm:"size:20" json:"provider"`
	Repo         string `gorm:"size:200" json:"repo"`
	Number       int    `gorm:"index" json:"number"`
	Title        string `gorm:"size:300" json:"title"`
	Action       string `gorm:"size:40" json:"action"`
	Status       string `gorm:"size:20;index" json:"status"` // queued / running / done / failed / skipped
	Verdict      string `gorm:"size:20" json:"verdict"`      // pass / warn / block
	BlockOn      string `gorm:"size:20" json:"block_on"`
	Summary      string `gorm:"type:text" json:"summary"`
	FindingsJson string `gorm:"type:text" json:"-"`
	RulesJson    string `gorm:"type:text" json:"-"`
	RuleSource   string `gorm:"size:30" json:"rule_source"`
	DiffJson     string `gorm:"type:text" json:"-"`
	Posted       bool   `json:"posted"`
	PostError    string `gorm:"size:600" json:"post_error"`
	GateContext  string `gorm:"size:60;default:''" json:"gate_context"`
	GateState    string `gorm:"size:20;default:''" json:"gate_state"`
	GateSha      string `gorm:"size:64;default:''" json:"gate_sha"`
	GatePosted   bool   `json:"gate_posted"`
	GateError    string `gorm:"size:600;default:''" json:"gate_error"`
	CostQuota    int64  `json:"cost_quota"`
	CreatedAt    int64  `json:"created_at"`
	UpdatedAt    int64  `json:"updated_at"`
	FinishedAt   int64  `json:"finished_at"`
}

func (AstraAgentReview) TableName() string { return "astra_agent_reviews" }

func CreateAstraAgentReview(r *AstraAgentReview) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Create(r).Error
}

func UpdateAstraAgentReviewFields(id int, fields map[string]any) error {
	if DB == nil || id <= 0 {
		return nil
	}
	return DB.Model(&AstraAgentReview{}).Where("id = ?", id).Updates(fields).Error
}

func GetAstraAgentReviewById(id int) (*AstraAgentReview, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var r AstraAgentReview
	err := DB.First(&r, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func FindActiveAstraAgentReview(hookId, number int) (*AstraAgentReview, error) {
	if DB == nil || hookId <= 0 || number <= 0 {
		return nil, nil
	}
	var r AstraAgentReview
	err := DB.Where("hook_id = ? AND number = ? AND status IN ?", hookId, number, []string{"queued", "running"}).
		Order("id DESC").First(&r).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// ListAstraAgentReviewsAccessible 返回用户本人或可访问团队项目的审查记录。
func ListAstraAgentReviewsAccessible(userId, projectId, hookId, limit int) ([]*AstraAgentReview, error) {
	if DB == nil || userId <= 0 {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	q := DB.Where(`user_id = ? OR project_id IN (
		SELECT id FROM astra_agent_projects WHERE team_id IN (
			SELECT team_id FROM astra_agent_team_members WHERE user_id = ?
		)
	)`, userId, userId)
	if projectId > 0 {
		q = q.Where("project_id = ?", projectId)
	}
	if hookId > 0 {
		q = q.Where("hook_id = ?", hookId)
	}
	var list []*AstraAgentReview
	err := q.Order("id DESC").Limit(limit).Find(&list).Error
	return list, err
}

// ListAstraAgentGitHooksAccessible 让团队成员可以共同看到团队项目的仓库自动化配置。
func ListAstraAgentGitHooksAccessible(userId, projectId int) ([]*AstraAgentGitHook, error) {
	if DB == nil || userId <= 0 {
		return nil, nil
	}
	var list []*AstraAgentGitHook
	q := DB.Where(`user_id = ? OR project_id IN (
		SELECT p.id FROM astra_agent_projects p
		JOIN astra_agent_team_members m ON m.team_id = p.team_id
		WHERE m.user_id = ?
	)`, userId, userId)
	if projectId > 0 {
		q = q.Where("project_id = ?", projectId)
	}
	err := q.Order("id DESC").Limit(100).Find(&list).Error
	return list, err
}

// AstraAgentGitHookTeamId 取仓库自动化所属团队（以项目归属为准，兼容 P9 之前的记录）。
func AstraAgentGitHookTeamId(h *AstraAgentGitHook) int {
	if h == nil {
		return 0
	}
	if h.TeamId > 0 {
		return h.TeamId
	}
	if h.ProjectId > 0 {
		if p, _ := GetAstraAgentProjectById(h.ProjectId); p != nil {
			return p.TeamId
		}
	}
	return 0
}

// AstraAgentCanManageGitHook：创建者本人可管理；团队所有者/管理员可管理团队项目的全部仓库自动化。
func AstraAgentCanManageGitHook(h *AstraAgentGitHook, userId int) bool {
	if h == nil || userId <= 0 {
		return false
	}
	if h.UserId == userId {
		return true
	}
	teamId := AstraAgentGitHookTeamId(h)
	if teamId > 0 {
		role := GetAstraAgentTeamRole(teamId, userId)
		return AstraAgentTeamRoleRank(role) >= AstraAgentTeamRoleRank(AstraTeamRoleAdmin)
	}
	return false
}

func DeleteAstraAgentGitHookCascade(id int) error {
	if DB == nil || id <= 0 {
		return nil
	}
	if err := DB.Where("hook_id = ?", id).Delete(&AstraAgentGitEvent{}).Error; err != nil {
		return err
	}
	if err := DB.Where("hook_id = ?", id).Delete(&AstraAgentReview{}).Error; err != nil {
		return err
	}
	return DB.Delete(&AstraAgentGitHook{}, id).Error
}

// ListAstraAgentReviewsByStatus 用于后台补偿：服务重启后继续等待仍在执行中的审查任务。
func ListAstraAgentReviewsByStatus(statuses []string, limit int) ([]*AstraAgentReview, error) {
	if DB == nil || len(statuses) == 0 {
		return nil, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var list []*AstraAgentReview
	err := DB.Where("status IN ? AND task_id > 0", statuses).Order("id ASC").Limit(limit).Find(&list).Error
	return list, err
}

func AstraAgentReviewFindingCounts(r *AstraAgentReview) (total int) {
	if r == nil {
		return 0
	}
	return strings.Count(r.FindingsJson, `"severity"`)
}

// ListAstraAgentGitEventsAccessible 返回本人或团队项目的 Webhook 记录。
func ListAstraAgentGitEventsAccessible(userId, projectId, hookId, limit int) ([]*AstraAgentGitEvent, error) {
	if DB == nil || userId <= 0 {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	q := DB.Where(`user_id = ? OR project_id IN (
		SELECT id FROM astra_agent_projects WHERE team_id IN (
			SELECT team_id FROM astra_agent_team_members WHERE user_id = ?
		)
	)`, userId, userId)
	if projectId > 0 {
		q = q.Where("project_id = ?", projectId)
	}
	if hookId > 0 {
		q = q.Where("hook_id = ?", hookId)
	}
	var list []*AstraAgentGitEvent
	err := q.Order("id DESC").Limit(limit).Find(&list).Error
	return list, err
}

// DeleteAstraAgentProjectAutomationCascade 删除项目时一并清理绑定的 Git 自动化、Webhook 记录与审查记录。
func DeleteAstraAgentProjectAutomationCascade(projectId int) error {
	if DB == nil || projectId <= 0 {
		return nil
	}
	var hookIds []int
	if err := DB.Model(&AstraAgentGitHook{}).Where("project_id = ?", projectId).Pluck("id", &hookIds).Error; err != nil {
		return err
	}
	if len(hookIds) > 0 {
		if err := DB.Where("hook_id IN ?", hookIds).Delete(&AstraAgentGitEvent{}).Error; err != nil {
			return err
		}
	}
	if err := DB.Where("project_id = ?", projectId).Delete(&AstraAgentReview{}).Error; err != nil {
		return err
	}
	return DB.Where("project_id = ?", projectId).Delete(&AstraAgentGitHook{}).Error
}
