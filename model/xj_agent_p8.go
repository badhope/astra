package model

import (
	"errors"

	"gorm.io/gorm"
)

// XjAgentCIToken 是项目级的 CI/CD / 远程 MCP 访问令牌。
// 数据库只保存 SHA-256 哈希与前缀，明文只在创建或轮换时返回一次。
type XjAgentCIToken struct {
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

func (XjAgentCIToken) TableName() string { return "xj_agent_ci_tokens" }

func CreateXjAgentCIToken(t *XjAgentCIToken) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Create(t).Error
}

func GetXjAgentCITokenOwned(id, userId int) (*XjAgentCIToken, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var t XjAgentCIToken
	err := DB.Where("id = ? AND user_id = ?", id, userId).First(&t).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func GetXjAgentCITokenByHash(hash string) (*XjAgentCIToken, error) {
	if DB == nil || hash == "" {
		return nil, nil
	}
	var t XjAgentCIToken
	err := DB.Where("token_hash = ?", hash).First(&t).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func ListXjAgentCITokens(userId int) ([]*XjAgentCIToken, error) {
	if DB == nil {
		return nil, nil
	}
	var list []*XjAgentCIToken
	err := DB.Where("user_id = ?", userId).Order("id DESC").Limit(100).Find(&list).Error
	return list, err
}

func UpdateXjAgentCIToken(t *XjAgentCIToken) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Save(t).Error
}

func DeleteXjAgentCIToken(id, userId int) (bool, error) {
	if DB == nil {
		return false, nil
	}
	res := DB.Where("id = ? AND user_id = ?", id, userId).Delete(&XjAgentCIToken{})
	return res.RowsAffected > 0, res.Error
}

func TouchXjAgentCIToken(id int, now int64) {
	if DB == nil || id <= 0 {
		return
	}
	_ = DB.Model(&XjAgentCIToken{}).Where("id = ?", id).Update("last_used_at", now).Error
}

// XjAgentSchedule 是项目级定时任务：按 cron 表达式周期创建 Agent 任务。
type XjAgentSchedule struct {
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

func (XjAgentSchedule) TableName() string { return "xj_agent_schedules" }

func CreateXjAgentSchedule(s *XjAgentSchedule) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Create(s).Error
}

func GetXjAgentScheduleOwned(id, userId int) (*XjAgentSchedule, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var s XjAgentSchedule
	err := DB.Where("id = ? AND user_id = ?", id, userId).First(&s).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func GetXjAgentSchedule(id int) (*XjAgentSchedule, error) {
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

func ListXjAgentSchedules(userId, projectId int) ([]*XjAgentSchedule, error) {
	if DB == nil {
		return nil, nil
	}
	var list []*XjAgentSchedule
	q := DB.Where("user_id = ?", userId)
	if projectId > 0 {
		q = q.Where("project_id = ?", projectId)
	}
	err := q.Order("id DESC").Limit(100).Find(&list).Error
	return list, err
}

func UpdateXjAgentSchedule(s *XjAgentSchedule) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Save(s).Error
}

func UpdateXjAgentScheduleFields(id int, fields map[string]any) error {
	if DB == nil || id <= 0 {
		return nil
	}
	return DB.Model(&XjAgentSchedule{}).Where("id = ?", id).Updates(fields).Error
}

func DeleteXjAgentSchedule(id, userId int) (bool, error) {
	if DB == nil {
		return false, nil
	}
	res := DB.Where("id = ? AND user_id = ?", id, userId).Delete(&XjAgentSchedule{})
	if res.Error == nil && res.RowsAffected > 0 {
		_ = DB.Where("schedule_id = ?", id).Delete(&XjAgentScheduleRun{}).Error
	}
	return res.RowsAffected > 0, res.Error
}

func ListDueXjAgentSchedules(now int64, limit int) ([]*XjAgentSchedule, error) {
	if DB == nil {
		return nil, nil
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	var list []*XjAgentSchedule
	err := DB.Where("enabled = ? AND next_run_at > 0 AND next_run_at <= ?", true, now).Order("next_run_at ASC").Limit(limit).Find(&list).Error
	return list, err
}

// ClaimXjAgentSchedule 用 CAS 把下一次执行时间往前推，避免同一周期被重复触发。
func ClaimXjAgentSchedule(id int, oldNext, newNext int64) (bool, error) {
	if DB == nil {
		return false, nil
	}
	res := DB.Model(&XjAgentSchedule{}).Where("id = ? AND enabled = ? AND next_run_at = ?", id, true, oldNext).
		Updates(map[string]any{"next_run_at": newNext, "updated_at": newNext})
	return res.RowsAffected > 0, res.Error
}

// XjAgentScheduleRun 记录每次定时触发结果，方便审计和重启恢复。
type XjAgentScheduleRun struct {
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

func (XjAgentScheduleRun) TableName() string { return "xj_agent_schedule_runs" }

func CreateXjAgentScheduleRun(r *XjAgentScheduleRun) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Create(r).Error
}

func GetXjAgentScheduleRun(id int) (*XjAgentScheduleRun, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var r XjAgentScheduleRun
	err := DB.First(&r, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func UpdateXjAgentScheduleRun(id int, fields map[string]any) error {
	if DB == nil || id <= 0 {
		return nil
	}
	return DB.Model(&XjAgentScheduleRun{}).Where("id = ?", id).Updates(fields).Error
}

func ListXjAgentScheduleRuns(userId, scheduleId, limit int) ([]*XjAgentScheduleRun, error) {
	if DB == nil {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	var list []*XjAgentScheduleRun
	q := DB.Where("user_id = ?", userId)
	if scheduleId > 0 {
		q = q.Where("schedule_id = ?", scheduleId)
	}
	err := q.Order("id DESC").Limit(limit).Find(&list).Error
	return list, err
}

func ListTriggeredScheduleRuns() ([]*XjAgentScheduleRun, error) {
	if DB == nil {
		return nil, nil
	}
	var list []*XjAgentScheduleRun
	err := DB.Where("status = ? AND task_id > 0", "triggered").Order("id ASC").Limit(200).Find(&list).Error
	return list, err
}
