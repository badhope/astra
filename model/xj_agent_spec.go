package model

import "gorm.io/gorm"

// XjAgentSpec 是项目中的需求规格说明书：把“问题背景 → 需求 → 验收标准”固化为可复用、
// 可审批的文档，任务通过 spec_id 关联后，Agent 会自动把 Spec 注入 Goal 与验收约束。
type XjAgentSpec struct {
	Id           int    `gorm:"primaryKey;autoIncrement" json:"id"`
	ProjectId    int    `gorm:"index;not null" json:"project_id"`
	UserId       int    `gorm:"index;not null" json:"user_id"`
	Title        string `gorm:"size:200;not null" json:"title"`
	Problem      string `gorm:"type:text" json:"problem"`
	Requirements string `gorm:"type:text" json:"requirements"`
	Acceptance   string `gorm:"type:text" json:"acceptance"`
	Status       string `gorm:"size:20;index;default:'draft'" json:"status"` // draft / approved / archived
	SourceTaskId int    `gorm:"index;default:0" json:"source_task_id"`       // 从任务提炼时的来源任务
	TaskCount    int    `gorm:"default:0" json:"task_count"`
	ApprovedAt   int64  `gorm:"default:0" json:"approved_at"`
	CreatedAt    int64  `json:"created_at"`
	UpdatedAt    int64  `json:"updated_at"`
}

func (XjAgentSpec) TableName() string { return "xj_agent_specs" }

func CreateXjAgentSpec(s *XjAgentSpec) error {
	return DB.Create(s).Error
}

func GetXjAgentSpec(id int) (*XjAgentSpec, error) {
	var s XjAgentSpec
	if err := DB.First(&s, id).Error; err != nil {
		return nil, err
	}
	return &s, nil
}

func ListXjAgentSpecsByProject(projectId, limit int) ([]*XjAgentSpec, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var items []*XjAgentSpec
	err := DB.Where("project_id = ?", projectId).Order("updated_at DESC, id DESC").Limit(limit).Find(&items).Error
	return items, err
}

func CountXjAgentSpecsByProject(projectId int) int64 {
	var n int64
	_ = DB.Model(&XjAgentSpec{}).Where("project_id = ?", projectId).Count(&n).Error
	return n
}

func UpdateXjAgentSpec(id int, fields map[string]any) error {
	return DB.Model(&XjAgentSpec{}).Where("id = ?", id).Updates(fields).Error
}

func DeleteXjAgentSpec(id int) error {
	return DB.Where("id = ?", id).Delete(&XjAgentSpec{}).Error
}

func IncrementXjAgentSpecTaskCount(id int) {
	if DB == nil || id <= 0 {
		return
	}
	_ = DB.Model(&XjAgentSpec{}).Where("id = ?", id).UpdateColumn("task_count", gorm.Expr("task_count + 1")).Error
}

func ListXjAgentTasksBySpec(specId, projectId, limit int) ([]*XjAgentTask, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var items []*XjAgentTask
	err := DB.Where("spec_id = ? AND project_id = ?", specId, projectId).Order("id DESC").Limit(limit).Find(&items).Error
	return items, err
}
