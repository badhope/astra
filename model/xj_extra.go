package model

import (
	"os"
	"path/filepath"
	"strconv"
	"time"

	"gorm.io/gorm"
)

// XjUserMemory 跨对话长期记忆：用户希望所有对话都记住的内容。
type XjUserMemory struct {
	Id        int    `gorm:"primaryKey" json:"id"`
	UserId    int    `gorm:"index;not null" json:"user_id"`
	Content   string `gorm:"type:text" json:"content"`
	CreatedAt int64  `gorm:"index" json:"created_at"`
}

func (XjUserMemory) TableName() string {
	return "xj_user_memories"
}

func ListXjMemories(userId int) ([]*XjUserMemory, error) {
	var list []*XjUserMemory
	err := DB.Where("user_id = ?", userId).Order("id DESC").Limit(100).Find(&list).Error
	return list, err
}

func AddXjMemory(m *XjUserMemory) error {
	return DB.Create(m).Error
}

func DeleteXjMemory(id, userId int) error {
	return DB.Where("id = ? AND user_id = ?", id, userId).Delete(&XjUserMemory{}).Error
}

func CountXjMemories(userId int) (int64, error) {
	var n int64
	err := DB.Model(&XjUserMemory{}).Where("user_id = ?", userId).Count(&n).Error
	return n, err
}

// XjShare 对话只读分享快照。
type XjShare struct {
	Id        int    `gorm:"primaryKey" json:"id"`
	Slug      string `gorm:"size:24;uniqueIndex" json:"slug"`
	UserId    int    `gorm:"index;not null" json:"user_id"`
	Title     string `gorm:"size:255" json:"title"`
	Data      string `gorm:"type:text" json:"-"`
	CreatedAt int64  `gorm:"index" json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

func (XjShare) TableName() string {
	return "xj_shares"
}

func CreateXjShare(s *XjShare) error {
	return DB.Create(s).Error
}

func GetXjShareBySlug(slug string) (*XjShare, error) {
	var s XjShare
	err := DB.Where("slug = ?", slug).First(&s).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// CleanupXjRetention 对话站 30 天保留：清理过期的 Agent 任务记录与产物文件。
func CleanupXjRetention() {
	cutoff := time.Now().AddDate(0, 0, -30).Unix()
	// 免费任务保留 30 天；付费任务与产物长期保留（按新方案：付费长期、免费 30 天）
	DB.Where("priority = 0 AND updated_at < ?", cutoff).Delete(&XjAgentTask{})
	DB.Where("created_at < ?", cutoff).Delete(&XjShare{})
	root := "/opt/xingji/agent_artifacts"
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
			DB.Model(&XjAgentTask{}).Where("id = ?", id).Count(&cnt)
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
