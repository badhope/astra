package model

import "gorm.io/gorm/clause"

// AstraAgentBlackboardEntry 是任务级共享黑板：主 Agent、子 Agent 与并行步骤可读写同一任务的结构化笔记，
// 用 key 幂等覆盖，避免上下文互相看不到。数据按任务隔离，任务结束后保留用于审计。
type AstraAgentBlackboardEntry struct {
	Id        int64  `gorm:"primaryKey;autoIncrement" json:"id"`
	TaskId    int    `gorm:"not null;uniqueIndex:idx_astra_bb_task_key" json:"task_id"`
	Key       string `gorm:"size:80;not null;uniqueIndex:idx_astra_bb_task_key" json:"key"`
	Author    string `gorm:"size:40;default:'main'" json:"author"`
	Content   string `gorm:"type:text" json:"content"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

func (AstraAgentBlackboardEntry) TableName() string { return "astra_agent_blackboard_entries" }

func UpsertAstraAgentBlackboardEntry(taskId int, key, author, content string, now int64) error {
	row := &AstraAgentBlackboardEntry{TaskId: taskId, Key: key, Author: author, Content: content, CreatedAt: now, UpdatedAt: now}
	return DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "task_id"}, {Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"author", "content", "updated_at"}),
	}).Create(row).Error
}

func ListAstraAgentBlackboardEntries(taskId int, limit int) ([]*AstraAgentBlackboardEntry, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var rows []*AstraAgentBlackboardEntry
	err := DB.Where("task_id = ?", taskId).Order("updated_at DESC, id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

func GetAstraAgentBlackboardEntry(taskId int, key string) (*AstraAgentBlackboardEntry, error) {
	var row AstraAgentBlackboardEntry
	if err := DB.Where("task_id = ? AND key = ?", taskId, key).First(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}
