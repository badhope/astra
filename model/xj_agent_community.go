package model

import (
	"errors"
	"strings"

	"github.com/badhope/astra/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	XjAgentCommunitySkillStatusHidden    = 0
	XjAgentCommunitySkillStatusPublished = 1
)

var ErrXjAgentCommunitySkillNameTaken = errors.New("community skill name already taken")

// XjAgentCommunitySkill 是用户主动分享到技能市场的技能快照。发布后与个人技能库解耦，
// 个人技能后续修改不会自动影响已分享版本，需要重新发布覆盖。
type XjAgentCommunitySkill struct {
	Id           int    `gorm:"primaryKey" json:"id"`
	UserId       int    `gorm:"index;not null" json:"user_id"`
	AuthorName   string `gorm:"size:80" json:"author_name"`
	Name         string `gorm:"size:80;not null;uniqueIndex" json:"name"`
	Description  string `gorm:"size:300" json:"description"`
	Category     string `gorm:"size:40;index;default:'general'" json:"category"`
	Content      string `gorm:"type:text" json:"content"`
	FilesJson    string `gorm:"type:text" json:"-"`
	InstallCount int64  `gorm:"default:0" json:"install_count"`
	Status       int    `gorm:"index;default:1" json:"status"`
	CreatedAt    int64  `json:"created_at"`
	UpdatedAt    int64  `json:"updated_at"`
}

func (XjAgentCommunitySkill) TableName() string { return "xj_agent_community_skills" }

// XjAgentCommunitySkillInstall 记录用户与分享技能的唯一安装关系，用于幂等累计安装量。
type XjAgentCommunitySkillInstall struct {
	Id          int   `gorm:"primaryKey" json:"id"`
	ShareId     int   `gorm:"not null;uniqueIndex:idx_xj_comm_share_user" json:"share_id"`
	UserId      int   `gorm:"not null;uniqueIndex:idx_xj_comm_share_user" json:"user_id"`
	InstalledAt int64 `json:"installed_at"`
}

func (XjAgentCommunitySkillInstall) TableName() string { return "xj_agent_community_skill_installs" }

func GetXjAgentSkillById(id, userId int) (*XjAgentSkill, error) {
	if DB == nil || id <= 0 || userId <= 0 {
		return nil, nil
	}
	var sk XjAgentSkill
	err := DB.Where("id = ? AND user_id = ?", id, userId).First(&sk).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &sk, nil
}

func ListPublishedXjAgentCommunitySkills(limit int) ([]*XjAgentCommunitySkill, error) {
	if DB == nil {
		return nil, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var list []*XjAgentCommunitySkill
	err := DB.Where("status = ?", XjAgentCommunitySkillStatusPublished).
		Order("install_count DESC, updated_at DESC, id DESC").Limit(limit).Find(&list).Error
	return list, err
}

func GetXjAgentCommunitySkillById(id int) (*XjAgentCommunitySkill, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var row XjAgentCommunitySkill
	err := DB.First(&row, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// SaveXjAgentCommunitySkill 由作者发布或更新自己的分享；技能名称全局唯一，避免安装时同名覆盖无法区分来源。
func SaveXjAgentCommunitySkill(userId int, authorName, name, description, category, content, filesJSON string) (*XjAgentCommunitySkill, error) {
	if DB == nil {
		return nil, errors.New("数据库未初始化")
	}
	name = strings.TrimSpace(name)
	now := common.GetTimestamp()
	var existing XjAgentCommunitySkill
	err := DB.Where("LOWER(name) = ?", strings.ToLower(name)).First(&existing).Error
	if err == nil {
		if existing.UserId != userId {
			return nil, ErrXjAgentCommunitySkillNameTaken
		}
		if err := DB.Model(&XjAgentCommunitySkill{}).Where("id = ? AND user_id = ?", existing.Id, userId).Updates(map[string]any{
			"author_name": authorName, "description": description, "category": category, "content": content,
			"files_json": filesJSON, "status": XjAgentCommunitySkillStatusPublished, "updated_at": now,
		}).Error; err != nil {
			return nil, err
		}
		existing.AuthorName, existing.Description, existing.Category, existing.Content = authorName, description, category, content
		existing.FilesJson, existing.Status, existing.UpdatedAt = filesJSON, XjAgentCommunitySkillStatusPublished, now
		return &existing, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	row := &XjAgentCommunitySkill{
		UserId: userId, AuthorName: authorName, Name: name, Description: description, Category: category,
		Content: content, FilesJson: filesJSON, Status: XjAgentCommunitySkillStatusPublished, CreatedAt: now, UpdatedAt: now,
	}
	if err := DB.Create(row).Error; err != nil {
		// 并发发布同名技能时由唯一索引兜底，统一按名称冲突返回。
		if strings.Contains(strings.ToLower(err.Error()), "unique") || strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			return nil, ErrXjAgentCommunitySkillNameTaken
		}
		return nil, err
	}
	return row, nil
}

func SetXjAgentCommunitySkillStatus(id, status int) error {
	if DB == nil || id <= 0 {
		return errors.New("invalid community skill id")
	}
	return DB.Model(&XjAgentCommunitySkill{}).Where("id = ?", id).Updates(map[string]any{
		"status": status, "updated_at": common.GetTimestamp(),
	}).Error
}

// RecordXjAgentCommunitySkillInstall 幂等记录安装关系，仅首次安装时累加安装量。
func RecordXjAgentCommunitySkillInstall(shareId, userId int) (bool, error) {
	if DB == nil || shareId <= 0 || userId <= 0 {
		return false, nil
	}
	now := common.GetTimestamp()
	row := &XjAgentCommunitySkillInstall{ShareId: shareId, UserId: userId, InstalledAt: now}
	res := DB.Clauses(clause.OnConflict{DoNothing: true}).Create(row)
	if res.Error != nil {
		return false, res.Error
	}
	if res.RowsAffected <= 0 {
		return false, nil
	}
	if err := DB.Model(&XjAgentCommunitySkill{}).Where("id = ?", shareId).
		UpdateColumn("install_count", gorm.Expr("install_count + 1")).Error; err != nil {
		return true, err
	}
	return true, nil
}
