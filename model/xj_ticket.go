package model

import "gorm.io/gorm"

// XjTicket 用户提交的客服工单。
type XjTicket struct {
	Id          int    `gorm:"primaryKey" json:"id"`
	UserId      int    `gorm:"index;not null" json:"user_id"`
	Username    string `gorm:"size:64" json:"username"`
	Subject     string `gorm:"size:160" json:"subject"`
	Category    string `gorm:"size:32;index" json:"category"`
	Status      string `gorm:"size:20;index" json:"status"`
	Priority    string `gorm:"size:16" json:"priority"`
	CreatedAt   int64  `gorm:"index" json:"created_at"`
	UpdatedAt   int64  `gorm:"index" json:"updated_at"`
	LastReplyAt int64  `json:"last_reply_at"`
	LastReplyBy string `gorm:"size:16" json:"last_reply_by"`
	ClosedAt    int64  `json:"closed_at"`
}

func (XjTicket) TableName() string {
	return "xj_tickets"
}

// XjTicketMessage 工单内的用户/客服往来消息。
type XjTicketMessage struct {
	Id        int    `gorm:"primaryKey" json:"id"`
	TicketId  int    `gorm:"index;not null" json:"ticket_id"`
	UserId    int    `gorm:"index" json:"user_id"`
	Author    string `gorm:"size:16" json:"author"`
	Content   string `gorm:"type:text" json:"content"`
	CreatedAt int64  `gorm:"index" json:"created_at"`
}

func (XjTicketMessage) TableName() string {
	return "xj_ticket_messages"
}

func CreateXjTicket(t *XjTicket, msg *XjTicketMessage) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(t).Error; err != nil {
			return err
		}
		msg.TicketId = t.Id
		return tx.Create(msg).Error
	})
}

func GetXjTicket(id int) (*XjTicket, error) {
	var t XjTicket
	err := DB.Where("id = ?", id).First(&t).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func GetXjTicketForUser(id, userId int) (*XjTicket, error) {
	var t XjTicket
	err := DB.Where("id = ? AND user_id = ?", id, userId).First(&t).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func ListXjTickets(userId int, limit int) ([]*XjTicket, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var list []*XjTicket
	q := DB.Order("updated_at DESC, id DESC").Limit(limit)
	if userId > 0 {
		q = q.Where("user_id = ?", userId)
	}
	err := q.Find(&list).Error
	return list, err
}

func ListXjAdminTickets(status string, limit int) ([]*XjTicket, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var list []*XjTicket
	q := DB.Order("updated_at DESC, id DESC").Limit(limit)
	if status != "" {
		q = q.Where("status = ?", status)
	}
	err := q.Find(&list).Error
	return list, err
}

func ListXjTicketMessages(ticketId int) ([]*XjTicketMessage, error) {
	var list []*XjTicketMessage
	err := DB.Where("ticket_id = ?", ticketId).Order("id ASC").Limit(500).Find(&list).Error
	return list, err
}

func CountOpenXjTicketsByUser(userId int) (int64, error) {
	var n int64
	err := DB.Model(&XjTicket{}).Where("user_id = ? AND status IN ?", userId, []string{"open", "processing"}).Count(&n).Error
	return n, err
}

func AddXjTicketReply(t *XjTicket, msg *XjTicketMessage, newStatus string, lastBy string) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(msg).Error; err != nil {
			return err
		}
		now := msg.CreatedAt
		updates := map[string]any{
			"updated_at":    now,
			"last_reply_at": now,
			"last_reply_by": lastBy,
		}
		if newStatus != "" {
			updates["status"] = newStatus
			if newStatus == "closed" {
				updates["closed_at"] = now
			}
		}
		return tx.Model(&XjTicket{}).Where("id = ?", t.Id).Updates(updates).Error
	})
}

func UpdateXjTicketStatus(id int, status string, now int64) error {
	updates := map[string]any{"status": status, "updated_at": now}
	if status == "closed" {
		updates["closed_at"] = now
	} else if status == "open" || status == "processing" {
		updates["closed_at"] = 0
	}
	return DB.Model(&XjTicket{}).Where("id = ?", id).Updates(updates).Error
}
