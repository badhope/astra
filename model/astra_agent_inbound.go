package model

import "gorm.io/gorm"

// AstraAgentInboundChannel 是外部 IM/Webhook 触发 Agent 任务的入站通道。
// 每个通道绑定一个用户与可选项目，使用独立 token 与回调 URL，避免暴露用户登录态。
type AstraAgentInboundChannel struct {
	Id             int    `gorm:"primaryKey;autoIncrement" json:"id"`
	UserId         int    `gorm:"index;not null" json:"user_id"`
	ProjectId      int    `gorm:"index;default:0" json:"project_id"`
	Name           string `gorm:"size:120;not null" json:"name"`
	Platform       string `gorm:"size:20;not null;default:'generic'" json:"platform"` // generic / feishu / wecom / dingtalk
	Token          string `gorm:"size:80;uniqueIndex;not null" json:"token"`
	Secret         string `gorm:"size:120;default:''" json:"-"` // 可选验签密钥
	HasSecret      bool   `gorm:"-" json:"has_secret"`
	Model          string `gorm:"size:128;not null" json:"model"`
	Group          string `gorm:"size:64;not null" json:"group"`
	PermissionMode string `gorm:"size:20;default:'build'" json:"permission_mode"`
	GoalMode       bool   `gorm:"default:false" json:"goal_mode"`
	Enabled        bool   `gorm:"default:true" json:"enabled"`
	TaskCount      int64  `gorm:"default:0" json:"task_count"`
	LastUsedAt     int64  `gorm:"default:0" json:"last_used_at"`
	CreatedAt      int64  `json:"created_at"`
	UpdatedAt      int64  `json:"updated_at"`
}

func (AstraAgentInboundChannel) TableName() string { return "astra_agent_inbound_channels" }

type AstraAgentInboundEvent struct {
	Id        int64  `gorm:"primaryKey;autoIncrement" json:"id"`
	ChannelId int    `gorm:"index;not null" json:"channel_id"`
	EventKey  string `gorm:"size:128;uniqueIndex;not null" json:"event_key"`
	TaskId    int    `gorm:"default:0" json:"task_id"`
	CreatedAt int64  `json:"created_at"`
}

func (AstraAgentInboundEvent) TableName() string { return "astra_agent_inbound_events" }

func CreateAstraAgentInboundChannel(ch *AstraAgentInboundChannel) error { return DB.Create(ch).Error }

func GetAstraAgentInboundChannelById(id int) (*AstraAgentInboundChannel, error) {
	var ch AstraAgentInboundChannel
	if err := DB.First(&ch, id).Error; err != nil {
		return nil, err
	}
	return &ch, nil
}

func GetAstraAgentInboundChannelByToken(token string) (*AstraAgentInboundChannel, error) {
	var ch AstraAgentInboundChannel
	if err := DB.Where("token = ?", token).First(&ch).Error; err != nil {
		return nil, err
	}
	return &ch, nil
}

func ListAstraAgentInboundChannels(userId, limit int) ([]*AstraAgentInboundChannel, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var items []*AstraAgentInboundChannel
	err := DB.Where("user_id = ?", userId).Order("id DESC").Limit(limit).Find(&items).Error
	return items, err
}

func CountAstraAgentInboundChannels(userId int) int64 {
	var n int64
	_ = DB.Model(&AstraAgentInboundChannel{}).Where("user_id = ?", userId).Count(&n).Error
	return n
}

func UpdateAstraAgentInboundChannel(id, userId int, fields map[string]any) error {
	return DB.Model(&AstraAgentInboundChannel{}).Where("id = ? AND user_id = ?", id, userId).Updates(fields).Error
}

func DeleteAstraAgentInboundChannel(id, userId int) error {
	return DB.Where("id = ? AND user_id = ?", id, userId).Delete(&AstraAgentInboundChannel{}).Error
}

// ClaimAstraAgentInboundEvent 原子占用事件键；返回 false 表示重复事件。
func ClaimAstraAgentInboundEvent(channelId int, eventKey string, now int64) bool {
	if eventKey == "" {
		return true
	}
	ev := &AstraAgentInboundEvent{ChannelId: channelId, EventKey: eventKey, CreatedAt: now}
	res := DB.Create(ev)
	if res.Error != nil {
		return false
	}
	if now%300 == 0 {
		_ = DB.Where("created_at < ?", now-7*86400).Delete(&AstraAgentInboundEvent{}).Error
	}
	return true
}

func SetAstraAgentInboundEventTask(eventKey string, taskId int) {
	if eventKey == "" {
		return
	}
	_ = DB.Model(&AstraAgentInboundEvent{}).Where("event_key = ?", eventKey).Update("task_id", taskId).Error
}

func TouchAstraAgentInboundChannel(id int, now int64) {
	_ = DB.Model(&AstraAgentInboundChannel{}).Where("id = ?", id).
		Updates(map[string]any{"task_count": gorm.Expr("task_count + 1"), "last_used_at": now, "updated_at": now}).Error
}
