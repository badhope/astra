package model

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// XjConversation 登录用户的云端对话快照：每个用户每条会话一行，完整内容保存在 data 中。
type XjConversation struct {
	Id        int    `gorm:"primaryKey" json:"-"`
	UserId    int    `gorm:"not null;uniqueIndex:idx_xj_conv_user_conv" json:"-"`
	ConvId    string `gorm:"size:64;not null;uniqueIndex:idx_xj_conv_user_conv" json:"-"`
	Title     string `gorm:"size:120" json:"-"`
	CreatedMs int64  `gorm:"index" json:"-"`
	UpdatedMs int64  `gorm:"index" json:"-"`
	Data      string `gorm:"type:text;not null" json:"-"`
}

func (XjConversation) TableName() string {
	return "xj_conversations"
}

func ListXjConversations(userId int) ([]*XjConversation, error) {
	var list []*XjConversation
	err := DB.Where("user_id = ?", userId).Order("updated_ms DESC").Find(&list).Error
	return list, err
}

func GetXjConversation(userId int, convId string) (*XjConversation, error) {
	var rec XjConversation
	err := DB.Where("user_id = ? AND conv_id = ?", userId, convId).First(&rec).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func CountXjConversations(userId int) (int64, error) {
	var n int64
	err := DB.Model(&XjConversation{}).Where("user_id = ?", userId).Count(&n).Error
	return n, err
}

func UpsertXjConversation(rec *XjConversation) error {
	return DB.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "user_id"}, {Name: "conv_id"}},
		DoUpdates: clause.Assignments(map[string]interface{}{
			"title":      rec.Title,
			"created_ms": rec.CreatedMs,
			"updated_ms": rec.UpdatedMs,
			"data":       rec.Data,
		}),
	}).Create(rec).Error
}

func DeleteXjConversation(userId int, convId string) error {
	return DB.Where("user_id = ? AND conv_id = ?", userId, convId).Delete(&XjConversation{}).Error
}
