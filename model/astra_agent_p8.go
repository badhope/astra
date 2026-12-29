package model

import (
	"errors"

	"gorm.io/gorm"
)

// AstraAgentCIToken 是项目级的 CI/CD / 远程 MCP 访问令牌。
// 数据库只保存 SHA-256 哈希与前缀，明文只在创建或轮换时返回一次。
type AstraAgentCIToken struct {
	Id             int    `gorm:"primaryKey" json:"id"`
	UserId         int    `gorm:"index;not null" json:"user_id"`
	TeamId         int    `gorm:"index;default:0" json:"team_id"`
	ProjectId      int    `gorm:"index;not null" json:"project_id"`
	Name           string `gorm:"size:120" json:"name"`
	TokenHash      string `gorm:"size:64;uniqueIndex;not null" json:"-"`
	TokenPrefix    string `gorm:"size:24" json:"token_prefix"`
	Model          string `gorm:"size:160" json:"model"`
	Group          string `gorm:"size:80" json:"group"`
	PermissionMode string `gorm:"size:20" json:"permission_mode"`
	MaxCostQuota   int64  `json:"max_cost_quota"`
	Enabled        bool   `json:"enabled"`
	LastUsedAt     int64  `json:"last_used_at"`
	CreatedAt      int64  `json:"created_at"`
	UpdatedAt      int64  `json:"updated_at"`
}

func (AstraAgentCIToken) TableName() string { return "astra_agent_ci_tokens" }

func CreateAstraAgentCIToken(t *AstraAgentCIToken) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Create(t).Error
}

func GetAstraAgentCITokenOwned(id, userId int) (*AstraAgentCIToken, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var t AstraAgentCIToken
	err := DB.Where("id = ? AND user_id = ?", id, userId).First(&t).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func GetAstraAgentCITokenByHash(hash string) (*AstraAgentCIToken, error) {
	if DB == nil || hash == "" {
		return nil, nil
	}
	var t AstraAgentCIToken
	err := DB.Where("token_hash = ?", hash).First(&t).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func ListAstraAgentCITokens(userId int) ([]*AstraAgentCIToken, error) {
	if DB == nil {
		return nil, nil
	}
	var list []*AstraAgentCIToken
	err := DB.Where("user_id = ?", userId).Order("id DESC").Limit(100).Find(&list).Error
	return list, err
}

func UpdateAstraAgentCIToken(t *AstraAgentCIToken) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Save(t).Error
}

func DeleteAstraAgentCIToken(id, userId int) (bool, error) {
	if DB == nil {
		return false, nil
	}
	res := DB.Where("id = ? AND user_id = ?", id, userId).Delete(&AstraAgentCIToken{})
	return res.RowsAffected > 0, res.Error
}

func TouchAstraAgentCIToken(id int, now int64) {
	if DB == nil || id <= 0 {
		return
	}
	_ = DB.Model(&AstraAgentCIToken{}).Where("id = ?", id).Update("last_used_at", now).Error
}

// AstraAgentSchedule 是项目级定时任务：按 cron 表达式周期创建 Agent 任务。
type AstraAgentSchedule struct {
	Id             int    `gorm:"primaryKey" json:"id"`
	UserId         int    `gorm:"index;not null" json:"user_id"`
	TeamId         int    `gorm:"index;default:0" json:"team_id"`
	ProjectId      int    `gorm:"index;not null" json:"project_id"`
	Name           string `gorm:"size:120" json:"name"`
	CronExpr       string `gorm:"size:120;not null" json:"cron_expr"`
	Prompt         string `gorm:"type:text" json:"prompt"`
	Model          string `gorm:"size:160" json:"model"`
	Group          string `gorm:"size:80" json:"group"`
	PermissionMode string `gorm:"size:20" json:"permission_mode"`
	MaxCostQuota   int64  `json:"max_cost_quota"`
	Enabled        bool   `json:"enabled"`
	LastRunAt      int64  `json:"last_run_at"`
	NextRunAt      int64  `gorm:"index" json:"next_run_at"`
	LastTaskId     int    `json:"last_task_id"`
	LastStatus     string `gorm:"size:30" json:"last_status"`
	LastError      string `gorm:"size:500" json:"last_error"`
	CreatedAt      int64  `json:"created_at"`
	UpdatedAt      int64  `json:"updated_at"`
}

func (AstraAgentSchedule) TableName() string { return "astra_agent_schedules" }

func CreateAstraAgentSchedule(s *AstraAgentSchedule) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Create(s).Error
}

func GetAstraAgentScheduleOwned(id, userId int) (*AstraAgentSchedule, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var s AstraAgentSchedule
	err := DB.Where("id = ? AND user_id = ?", id, userId).First(&s).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func GetAstraAgentSchedule(id int) (*AstraAgentSchedule, error) {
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

func ListAstraAgentSchedules(userId, projectId int) ([]*AstraAgentSchedule, error) {
	if DB == nil {
		return nil, nil
	}
	var list []*AstraAgentSchedule
	q := DB.Where("user_id = ?", userId)
	if projectId > 0 {
		q = q.Where("project_id = ?", projectId)
	}
	err := q.Order("id DESC").Limit(100).Find(&list).Error
	return list, err
}

func UpdateAstraAgentSchedule(s *AstraAgentSchedule) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Save(s).Error
}

func UpdateAstraAgentScheduleFields(id int, fields map[string]any) error {
	if DB == nil || id <= 0 {
		return nil
	}
	return DB.Model(&AstraAgentSchedule{}).Where("id = ?", id).Updates(fields).Error
}

func DeleteAstraAgentSchedule(id, userId int) (bool, error) {
	if DB == nil {
		return false, nil
	}
	res := DB.Where("id = ? AND user_id = ?", id, userId).Delete(&AstraAgentSchedule{})
	if res.Error == nil && res.RowsAffected > 0 {
		_ = DB.Where("schedule_id = ?", id).Delete(&AstraAgentScheduleRun{}).Error
	}
	return res.RowsAffected > 0, res.Error
}

func ListDueAstraAgentSchedules(now int64, limit int) ([]*AstraAgentSchedule, error) {
	if DB == nil {
		return nil, nil
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	var list []*AstraAgentSchedule
	err := DB.Where("enabled = ? AND next_run_at > 0 AND next_run_at <= ?", true, now).Order("next_run_at ASC").Limit(limit).Find(&list).Error
	return list, err
}

// ClaimAstraAgentSchedule 用 CAS 把下一次执行时间往前推，避免同一周期被重复触发。
func ClaimAstraAgentSchedule(id int, oldNext, newNext int64) (bool, error) {
	if DB == nil {
		return false, nil
	}
	res := DB.Model(&AstraAgentSchedule{}).Where("id = ? AND enabled = ? AND next_run_at = ?", id, true, oldNext).
		Updates(map[string]any{"next_run_at": newNext, "updated_at": newNext})
	return res.RowsAffected > 0, res.Error
}

// AstraAgentScheduleRun 记录每次定时触发结果，方便审计和重启恢复。
type AstraAgentScheduleRun struct {
	Id         int    `gorm:"primaryKey" json:"id"`
	ScheduleId int    `gorm:"index;not null" json:"schedule_id"`
	UserId     int    `gorm:"index;not null" json:"user_id"`
	ProjectId  int    `gorm:"index" json:"project_id"`
	TaskId     int    `gorm:"index" json:"task_id"`
	Trigger    string `gorm:"size:20" json:"trigger"`
	Status     string `gorm:"size:30;index" json:"status"`
	Message    string `gorm:"type:text" json:"message"`
	CreatedAt  int64  `json:"created_at"`
	UpdatedAt  int64  `json:"updated_at"`
}

func (AstraAgentScheduleRun) TableName() string { return "astra_agent_schedule_runs" }

func CreateAstraAgentScheduleRun(r *AstraAgentScheduleRun) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Create(r).Error
}

func GetAstraAgentScheduleRun(id int) (*AstraAgentScheduleRun, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var r AstraAgentScheduleRun
	err := DB.First(&r, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func UpdateAstraAgentScheduleRun(id int, fields map[string]any) error {
	if DB == nil || id <= 0 {
		return nil
	}
	return DB.Model(&AstraAgentScheduleRun{}).Where("id = ?", id).Updates(fields).Error
}

func ListAstraAgentScheduleRuns(userId, scheduleId, limit int) ([]*AstraAgentScheduleRun, error) {
	if DB == nil {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	var list []*AstraAgentScheduleRun
	q := DB.Where("user_id = ?", userId)
	if scheduleId > 0 {
		q = q.Where("schedule_id = ?", scheduleId)
	}
	err := q.Order("id DESC").Limit(limit).Find(&list).Error
	return list, err
}

func ListTriggeredScheduleRuns() ([]*AstraAgentScheduleRun, error) {
	if DB == nil {
		return nil, nil
	}
	var list []*AstraAgentScheduleRun
	err := DB.Where("status = ? AND task_id > 0", "triggered").Order("id ASC").Limit(200).Find(&list).Error
	return list, err
}
