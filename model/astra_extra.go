package model

import (
	"os"
	"path/filepath"
	"strconv"
	"time"

	"gorm.io/gorm"
)

// AstraUserMemory 跨对话长期记忆：用户希望所有对话都记住的内容。
type AstraUserMemory struct {
	Id        int    `gorm:"primaryKey" json:"id"`
	UserId    int    `gorm:"index;not null" json:"user_id"`
	Content   string `gorm:"type:text" json:"content"`
	CreatedAt int64  `gorm:"index" json:"created_at"`
}

func (AstraUserMemory) TableName() string {
	return "astra_user_memories"
}

func ListAstraMemories(userId int) ([]*AstraUserMemory, error) {
	var list []*AstraUserMemory
	err := DB.Where("user_id = ?", userId).Order("id DESC").Limit(100).Find(&list).Error
	return list, err
}

func AddAstraMemory(m *AstraUserMemory) error {
	return DB.Create(m).Error
}

func DeleteAstraMemory(id, userId int) error {
	return DB.Where("id = ? AND user_id = ?", id, userId).Delete(&AstraUserMemory{}).Error
}

func CountAstraMemories(userId int) (int64, error) {
	var n int64
	err := DB.Model(&AstraUserMemory{}).Where("user_id = ?", userId).Count(&n).Error
	return n, err
}

// AstraShare 对话只读分享快照。
type AstraShare struct {
	Id        int    `gorm:"primaryKey" json:"id"`
	Slug      string `gorm:"size:24;uniqueIndex" json:"slug"`
	UserId    int    `gorm:"index;not null" json:"user_id"`
	Title     string `gorm:"size:255" json:"title"`
	Data      string `gorm:"type:text" json:"-"`
	CreatedAt int64  `gorm:"index" json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

func (AstraShare) TableName() string {
	return "astra_shares"
}

func CreateAstraShare(s *AstraShare) error {
	return DB.Create(s).Error
}

func GetAstraShareBySlug(slug string) (*AstraShare, error) {
	var s AstraShare
	err := DB.Where("slug = ?", slug).First(&s).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// CleanupAstraRetention 对话站 30 天保留：清理过期的 Agent 任务记录与产物文件。
func CleanupAstraRetention() {
	cutoff := time.Now().AddDate(0, 0, -30).Unix()
	// 免费任务保留 30 天；付费任务与产物长期保留（按新方案：付费长期、免费 30 天）
	DB.Where("priority = 0 AND updated_at < ?", cutoff).Delete(&AstraAgentTask{})
	DB.Where("created_at < ?", cutoff).Delete(&AstraShare{})
	root := "/opt/astra/agent_artifacts"
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if id, err := strconv.Atoi(e.Name()); err == nil {
			var cnt int64
			DB.Model(&AstraAgentTask{}).Where("id = ?", id).Count(&cnt)
			if cnt > 0 {
				continue
			}
			// 已无对应任务记录，删除过期目录
		}
		full := filepath.Join(root, e.Name())
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Unix() < cutoff {
			_ = os.RemoveAll(full)
		}
	}
}
