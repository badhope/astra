package model

import (
	"fmt"
	"strings"
	"time"

	"github.com/badhope/astra/common"
	"gorm.io/gorm/clause"
)

// AstraNotification 是站内通知中心的一条消息，按用户隔离并支持幂等去重。
type AstraNotification struct {
	Id        int    `gorm:"primaryKey;autoIncrement" json:"id"`
	UserId    int    `gorm:"not null;index:idx_astra_notif_user_read;uniqueIndex:idx_astra_notif_user_dedupe" json:"user_id"`
	Kind      string `gorm:"size:40;index;not null" json:"kind"`
	Title     string `gorm:"size:200;not null" json:"title"`
	Content   string `gorm:"type:text" json:"content"`
	Link      string `gorm:"size:500" json:"link"`
	TaskId    int    `gorm:"default:0;index" json:"task_id"`
	DedupeKey string `gorm:"size:180;not null;uniqueIndex:idx_astra_notif_user_dedupe" json:"-"`
	ReadAt    int64  `gorm:"default:0;index" json:"read_at"`
	CreatedAt int64  `gorm:"index" json:"created_at"`
}

func (AstraNotification) TableName() string { return "astra_notifications" }

func clampNotificationRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 {
		return s
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return strings.TrimSpace(string(r[:max])) + "…"
}

// CreateAstraNotification 创建一条站内通知；命中 (user_id, dedupe_key) 唯一约束时静默忽略。
func CreateAstraNotification(n *AstraNotification) (bool, error) {
	if DB == nil || n == nil || n.UserId <= 0 {
		return false, nil
	}
	n.Kind = clampNotificationRunes(n.Kind, 40)
	n.Title = clampNotificationRunes(n.Title, 160)
	if n.Kind == "" || n.Title == "" {
		return false, nil
	}
	n.Content = clampNotificationRunes(n.Content, 2000)
	n.Link = clampNotificationRunes(n.Link, 480)
	if n.CreatedAt <= 0 {
		n.CreatedAt = common.GetTimestamp()
	}
	n.DedupeKey = strings.TrimSpace(n.DedupeKey)
	if n.DedupeKey == "" {
		n.DedupeKey = fmt.Sprintf("auto:%d:%d", n.UserId, time.Now().UnixNano())
	}
	n.DedupeKey = clampNotificationRunes(n.DedupeKey, 180)
	res := DB.Clauses(clause.OnConflict{DoNothing: true}).Create(n)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

// ListAstraNotifications 返回用户的站内通知，按 id 倒序分页。
func ListAstraNotifications(userId, beforeId, limit int, unreadOnly bool) ([]*AstraNotification, error) {
	out := make([]*AstraNotification, 0, 12)
	if DB == nil || userId <= 0 {
		return out, nil
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	q := DB.Where("user_id = ?", userId)
	if unreadOnly {
		q = q.Where("read_at = 0")
	}
	if beforeId > 0 {
		q = q.Where("id < ?", beforeId)
	}
	err := q.Order("id DESC").Limit(limit).Find(&out).Error
	return out, err
}

// CountUnreadAstraNotifications 返回用户未读站内通知数量。
func CountUnreadAstraNotifications(userId int) (int64, error) {
	if DB == nil || userId <= 0 {
		return 0, nil
	}
	var n int64
	err := DB.Model(&AstraNotification{}).Where("user_id = ? AND read_at = 0", userId).Count(&n).Error
	return n, err
}

// MarkAstraNotificationRead 将单条通知标记为已读；只允许操作本人的通知。
func MarkAstraNotificationRead(id, userId int) (bool, error) {
	if DB == nil || id <= 0 || userId <= 0 {
		return false, nil
	}
	res := DB.Model(&AstraNotification{}).
		Where("id = ? AND user_id = ? AND read_at = 0", id, userId).
		Update("read_at", common.GetTimestamp())
	return res.RowsAffected > 0, res.Error
}

// MarkAllAstraNotificationsRead 将用户全部未读通知标记为已读。
func MarkAllAstraNotificationsRead(userId int) (int64, error) {
	if DB == nil || userId <= 0 {
		return 0, nil
	}
	res := DB.Model(&AstraNotification{}).
		Where("user_id = ? AND read_at = 0", userId).
		Update("read_at", common.GetTimestamp())
	return res.RowsAffected, res.Error
}

// DeleteAstraNotification 删除本人的一条通知。
func DeleteAstraNotification(id, userId int) (bool, error) {
	if DB == nil || id <= 0 || userId <= 0 {
		return false, nil
	}
	res := DB.Where("id = ? AND user_id = ?", id, userId).Delete(&AstraNotification{})
	return res.RowsAffected > 0, res.Error
}

// ListAstraNotificationAdminUserIds 返回启用中的管理员/超管账号 id，用于站内告警通知。
func ListAstraNotificationAdminUserIds() ([]int, error) {
	if DB == nil {
		return nil, nil
	}
	var ids []int
	err := DB.Model(&User{}).
		Where("role >= ? AND status = ?", common.RoleAdminUser, common.UserStatusEnabled).
		Order("id ASC").
		Pluck("id", &ids).Error
	return ids, err
}

// GetAstraAgentAlertState 读取单条告警状态；记录不存在时返回 nil。
func GetAstraAgentAlertState(key string) (*AstraAgentAlertState, error) {
	if DB == nil {
		return nil, nil
	}
	var st AstraAgentAlertState
	res := DB.Where("alert_key = ?", strings.TrimSpace(key)).Limit(1).Find(&st)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, nil
	}
	return &st, nil
}
