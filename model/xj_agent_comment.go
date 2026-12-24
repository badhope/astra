package model

import (
	"errors"
	"strings"

	"github.com/badhope/astra/common"
	"gorm.io/gorm"
)

// XjAgentTaskComment 是任务详情里的团队协作评论。评论归属于任务所在项目/团队，
// 团队成员（含只读角色）可查看，写权限成员可发表；@提醒用于通知被点名的成员。
type XjAgentTaskComment struct {
	Id        int    `gorm:"primaryKey" json:"id"`
	TaskId    int    `gorm:"index;not null" json:"task_id"`
	ProjectId int    `gorm:"index;default:0" json:"project_id"`
	TeamId    int    `gorm:"index;default:0" json:"team_id"`
	UserId    int    `gorm:"index;not null" json:"user_id"`
	UserName  string `gorm:"size:120" json:"user_name"`
	Content   string `gorm:"type:text;not null" json:"content"`
	Mentions  string `gorm:"size:500" json:"-"` // JSON 数组：被 @ 的用户 ID
	CreatedAt int64  `gorm:"index" json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

func (XjAgentTaskComment) TableName() string { return "xj_agent_task_comments" }

func CreateXjAgentTaskComment(comment *XjAgentTaskComment) error {
	if DB == nil || comment == nil {
		return errors.New("数据库未初始化")
	}
	comment.Content = strings.TrimSpace(comment.Content)
	if comment.Content == "" {
		return errors.New("评论内容不能为空")
	}
	now := common.GetTimestamp()
	if comment.CreatedAt <= 0 {
		comment.CreatedAt = now
	}
	comment.UpdatedAt = now
	return DB.Create(comment).Error
}

func GetXjAgentTaskCommentById(id int) (*XjAgentTaskComment, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var c XjAgentTaskComment
	err := DB.First(&c, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// ListXjAgentTaskComments 按时间倒序取一页再反转，返回时按时间正序展示；beforeId 用于加载更早评论。
func ListXjAgentTaskComments(taskId, beforeId, limit int) ([]*XjAgentTaskComment, int64, bool, error) {
	if DB == nil || taskId <= 0 {
		return nil, 0, false, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	q := DB.Model(&XjAgentTaskComment{}).Where("task_id = ?", taskId)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, false, err
	}
	query := DB.Where("task_id = ?", taskId)
	if beforeId > 0 {
		query = query.Where("id < ?", beforeId)
	}
	var desc []*XjAgentTaskComment
	if err := query.Order("id DESC").Limit(limit + 1).Find(&desc).Error; err != nil {
		return nil, 0, false, err
	}
	hasMore := len(desc) > limit
	if hasMore {
		desc = desc[:limit]
	}
	list := make([]*XjAgentTaskComment, len(desc))
	for i := range desc {
		list[len(desc)-1-i] = desc[i]
	}
	return list, total, hasMore, nil
}

func CountXjAgentTaskComments(taskId int) int64 {
	if DB == nil || taskId <= 0 {
		return 0
	}
	var n int64
	_ = DB.Model(&XjAgentTaskComment{}).Where("task_id = ?", taskId).Count(&n).Error
	return n
}

func DeleteXjAgentTaskComment(id int) (bool, error) {
	if DB == nil || id <= 0 {
		return false, nil
	}
	res := DB.Where("id = ?", id).Delete(&XjAgentTaskComment{})
	return res.RowsAffected > 0, res.Error
}

func DeleteXjAgentTaskCommentsByTaskId(taskId int) error {
	if DB == nil || taskId <= 0 {
		return nil
	}
	return DB.Where("task_id = ?", taskId).Delete(&XjAgentTaskComment{}).Error
}
