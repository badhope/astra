package model

// AstraAgentProject 是用户级持久化项目工作区：跨任务复用同一份目录与 Git 仓库，
// 让 Agent 能在同一个工程上持续修改、查看历史提交与文件，而不是每次任务从空工作区开始。
type AstraAgentProject struct {
	Id          int    `gorm:"primaryKey" json:"id"`
	UserId      int    `gorm:"index;not null" json:"user_id"`
	TeamId      int    `gorm:"index;default:0" json:"team_id"`
	Name        string `gorm:"size:120;not null" json:"name"`
	Description string `gorm:"type:text" json:"description"`
	Memory      string `gorm:"type:text" json:"memory"` // 用户维护的项目长期约定与笔记，任务开始时自动注入系统提示
	RepoUrl     string `gorm:"size:500" json:"repo_url"`
	Branch      string `gorm:"size:120" json:"branch"`
	Workspace   string `gorm:"size:255" json:"-"` // project-<id>-<16hex>，位于沙箱根目录下，不随任务结束清理
	TaskCount   int64  `gorm:"-" json:"task_count"`
	LastTaskAt  int64  `gorm:"default:0" json:"last_task_at"`
	CreatedAt   int64  `gorm:"index" json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

func (AstraAgentProject) TableName() string {
	return "astra_agent_projects"
}

func CreateAstraAgentProject(p *AstraAgentProject) error {
	return DB.Create(p).Error
}

func GetAstraAgentProject(id, userId int) (*AstraAgentProject, error) {
	if id <= 0 || userId <= 0 {
		return nil, nil
	}
	var p AstraAgentProject
	if err := DB.Where("id = ? AND user_id = ?", id, userId).First(&p).Error; err != nil {
		return nil, nil
	}
	return &p, nil
}

func ListAstraAgentProjectsByUser(userId int) ([]*AstraAgentProject, error) {
	var list []*AstraAgentProject
	if err := DB.Where("user_id = ?", userId).Order("updated_at DESC, id DESC").Limit(100).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func UpdateAstraAgentProject(id, userId int, fields map[string]any) error {
	if id <= 0 || userId <= 0 {
		return nil
	}
	return DB.Model(&AstraAgentProject{}).Where("id = ? AND user_id = ?", id, userId).Updates(fields).Error
}

func DeleteAstraAgentProject(id, userId int) error {
	if id <= 0 || userId <= 0 {
		return nil
	}
	return DB.Where("id = ? AND user_id = ?", id, userId).Delete(&AstraAgentProject{}).Error
}

func CountActiveAstraAgentTasksByProject(userId, projectId int) (int64, error) {
	if userId <= 0 || projectId <= 0 {
		return 0, nil
	}
	var n int64
	err := DB.Model(&AstraAgentTask{}).
		Where("user_id = ? AND project_id = ? AND status IN ?", userId, projectId, []string{"queued", "running", "waiting_approval"}).
		Count(&n).Error
	return n, err
}

func CountAstraAgentTasksByProject(userId, projectId int) int64 {
	if userId <= 0 || projectId <= 0 {
		return 0
	}
	var n int64
	_ = DB.Model(&AstraAgentTask{}).Where("user_id = ? AND project_id = ?", userId, projectId).Count(&n).Error
	return n
}

func ListAstraAgentTasksByProject(userId, projectId, limit int) ([]*AstraAgentTask, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var list []*AstraAgentTask
	err := DB.Where("user_id = ? AND project_id = ?", userId, projectId).Order("id DESC").Limit(limit).Find(&list).Error
	return list, err
}

// ClearProjectFromAstraAgentTasks 删除项目时保留历史任务记录，但解除项目关联。
func ClearProjectFromAstraAgentTasks(userId, projectId int) error {
	if userId <= 0 || projectId <= 0 {
		return nil
	}
	return DB.Model(&AstraAgentTask{}).Where("user_id = ? AND project_id = ?", userId, projectId).Update("project_id", 0).Error
}
