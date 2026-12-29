package model

import (
	"errors"
	"strings"

	"gorm.io/gorm"
)

// AstraAgentGitHook 是用户为项目配置的 Git 平台入站 Webhook：
// Issue/PR 评论 @ 或打标签后自动创建 Agent 任务，并可把结果回评到 Issue/PR。
type AstraAgentGitHook struct {
	Id                   int    `gorm:"primaryKey" json:"id"`
	UserId               int    `gorm:"index;not null" json:"user_id"`
	TeamId               int    `gorm:"index;default:0" json:"team_id"`
	ProjectId            int    `gorm:"index;not null" json:"project_id"`
	Name                 string `gorm:"size:120" json:"name"`
	Provider             string `gorm:"size:20;not null" json:"provider"`
	Repo                 string `gorm:"size:200;not null" json:"repo"`
	APIBase              string `gorm:"size:300" json:"api_base"`
	Secret               string `gorm:"size:500" json:"secret"`
	AccessToken          string `gorm:"size:1600" json:"-"`
	GitHubAppId          int64  `gorm:"default:0" json:"github_app_id"`
	GitHubInstallationId int64  `gorm:"default:0" json:"github_installation_id"`
	GitHubAppPrivateKey  string `gorm:"type:text" json:"-"`
	GateMode             string `gorm:"size:20;default:status" json:"gate_mode"`
	TriggerLabel         string `gorm:"size:80" json:"trigger_label"`
	TriggerMention       string `gorm:"size:80" json:"trigger_mention"`
	Instructions         string `gorm:"type:text" json:"instructions"`
	Model                string `gorm:"size:160" json:"model"`
	Group                string `gorm:"size:80" json:"group"`
	PermissionMode       string `gorm:"size:20" json:"permission_mode"`
	AutoComment          bool   `json:"auto_comment"`
	AutoReview           bool   `json:"auto_review"`
	ReviewBlockOn        string `gorm:"size:20" json:"review_block_on"`
	Enabled              bool   `json:"enabled"`
	CreatedAt            int64  `json:"created_at"`
	UpdatedAt            int64  `json:"updated_at"`
}

func (AstraAgentGitHook) TableName() string { return "astra_agent_git_hooks" }

func (h *AstraAgentGitHook) BeforeSave(_ *gorm.DB) error {
	var err error
	if h.Secret, err = encryptAgentConfigField(h.Secret); err != nil {
		return err
	}
	if h.AccessToken, err = encryptAgentConfigField(h.AccessToken); err != nil {
		return err
	}
	if h.GitHubAppPrivateKey, err = encryptAgentConfigField(h.GitHubAppPrivateKey); err != nil {
		return err
	}
	return nil
}

func (h *AstraAgentGitHook) AfterFind(_ *gorm.DB) error {
	var err error
	if h.Secret, err = decryptAgentConfigField(h.Secret); err != nil {
		return err
	}
	if h.AccessToken, err = decryptAgentConfigField(h.AccessToken); err != nil {
		return err
	}
	if h.GitHubAppPrivateKey, err = decryptAgentConfigField(h.GitHubAppPrivateKey); err != nil {
		return err
	}
	return nil
}

func ListAstraAgentGitHooks(userId, projectId int) ([]*AstraAgentGitHook, error) {
	if DB == nil {
		return nil, nil
	}
	var list []*AstraAgentGitHook
	q := DB.Where("user_id = ?", userId)
	if projectId > 0 {
		q = q.Where("project_id = ?", projectId)
	}
	err := q.Order("id DESC").Limit(100).Find(&list).Error
	return list, err
}

// ListAstraAgentGitHooksByProject 返回项目下启用的仓库自动化配置，供团队项目统一选择 PR/MR 目标仓库。
func ListAstraAgentGitHooksByProject(projectId int) ([]*AstraAgentGitHook, error) {
	if DB == nil || projectId <= 0 {
		return nil, nil
	}
	var list []*AstraAgentGitHook
	err := DB.Where("project_id = ? AND enabled = ?", projectId, true).Order("id ASC").Limit(20).Find(&list).Error
	return list, err
}

func GetAstraAgentGitHook(id int) (*AstraAgentGitHook, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var h AstraAgentGitHook
	err := DB.First(&h, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &h, nil
}

func GetAstraAgentGitHookOwned(id, userId int) (*AstraAgentGitHook, error) {
	h, err := GetAstraAgentGitHook(id)
	if err != nil || h == nil {
		return h, err
	}
	if h.UserId != userId {
		return nil, nil
	}
	return h, nil
}

func CreateAstraAgentGitHook(h *AstraAgentGitHook) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Create(h).Error
}

func UpdateAstraAgentGitHook(h *AstraAgentGitHook) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Save(h).Error
}

func DeleteAstraAgentGitHook(id, userId int) (bool, error) {
	if DB == nil {
		return false, nil
	}
	res := DB.Where("id = ? AND user_id = ?", id, userId).Delete(&AstraAgentGitHook{})
	if res.Error == nil && res.RowsAffected > 0 {
		_ = DB.Where("hook_id = ?", id).Delete(&AstraAgentGitEvent{}).Error
	}
	return res.RowsAffected > 0, res.Error
}

// AstraAgentGitEvent 记录每次入站 Webhook 的处理结果与回评状态，便于排查和审计。
type AstraAgentGitEvent struct {
	Id             int    `gorm:"primaryKey" json:"id"`
	HookId         int    `gorm:"index;not null" json:"hook_id"`
	UserId         int    `gorm:"index;not null" json:"user_id"`
	ProjectId      int    `gorm:"index" json:"project_id"`
	TaskId         int    `gorm:"index" json:"task_id"`
	Provider       string `gorm:"size:20" json:"provider"`
	Event          string `gorm:"size:40" json:"event"`
	Action         string `gorm:"size:40" json:"action"`
	Repo           string `gorm:"size:200" json:"repo"`
	IssueNumber    int    `json:"issue_number"`
	IsPR           bool   `json:"is_pr"`
	Actor          string `gorm:"size:100" json:"actor"`
	Title          string `gorm:"size:300" json:"title"`
	DeliveryId     string `gorm:"size:160;index" json:"delivery_id"`
	Status         string `gorm:"size:30;index" json:"status"`
	Message        string `gorm:"type:text" json:"message"`
	CommentPosted  bool   `json:"comment_posted"`
	CommentChecked bool   `json:"comment_checked"`
	CreatedAt      int64  `json:"created_at"`
	UpdatedAt      int64  `json:"updated_at"`
}

func (AstraAgentGitEvent) TableName() string { return "astra_agent_git_events" }

func CreateAstraAgentGitEvent(ev *AstraAgentGitEvent) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Create(ev).Error
}

func UpdateAstraAgentGitEvent(id int, fields map[string]any) error {
	if DB == nil || id <= 0 {
		return nil
	}
	return DB.Model(&AstraAgentGitEvent{}).Where("id = ?", id).Updates(fields).Error
}

func GetAstraAgentGitEvent(id int) (*AstraAgentGitEvent, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var ev AstraAgentGitEvent
	err := DB.First(&ev, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &ev, nil
}

func FindRecentAstraAgentGitEvent(hookId int, deliveryId string, since int64) (*AstraAgentGitEvent, error) {
	if DB == nil || strings.TrimSpace(deliveryId) == "" {
		return nil, nil
	}
	var ev AstraAgentGitEvent
	err := DB.Where("hook_id = ? AND delivery_id = ? AND created_at >= ?", hookId, deliveryId, since).Order("id DESC").First(&ev).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &ev, nil
}

func ListAstraAgentGitEvents(userId, projectId, hookId, limit int) ([]*AstraAgentGitEvent, error) {
	if DB == nil {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	var list []*AstraAgentGitEvent
	q := DB.Where("user_id = ?", userId)
	if projectId > 0 {
		q = q.Where("project_id = ?", projectId)
	}
	if hookId > 0 {
		q = q.Where("hook_id = ?", hookId)
	}
	err := q.Order("id DESC").Limit(limit).Find(&list).Error
	return list, err
}

func ListTriggeredGitEventsForWriteback() ([]*AstraAgentGitEvent, error) {
	if DB == nil {
		return nil, nil
	}
	var list []*AstraAgentGitEvent
	err := DB.Where("status = ? AND task_id > 0 AND comment_checked = ?", "triggered", false).Order("id ASC").Limit(200).Find(&list).Error
	return list, err
}

// AstraAgentWebhook 是用户自己的任务事件回调地址（出站 Webhook）。
type AstraAgentWebhook struct {
	Id        int    `gorm:"primaryKey" json:"id"`
	UserId    int    `gorm:"index;not null" json:"user_id"`
	Name      string `gorm:"size:120" json:"name"`
	URL       string `gorm:"size:800;not null" json:"url"`
	Secret    string `gorm:"size:500" json:"secret"`
	Events    string `gorm:"size:300" json:"events"`
	Enabled   bool   `json:"enabled"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

func (AstraAgentWebhook) TableName() string { return "astra_agent_webhooks" }

func (w *AstraAgentWebhook) BeforeSave(_ *gorm.DB) error {
	var err error
	if w.Secret, err = encryptAgentConfigField(w.Secret); err != nil {
		return err
	}
	return nil
}

func (w *AstraAgentWebhook) AfterFind(_ *gorm.DB) error {
	var err error
	if w.Secret, err = decryptAgentConfigField(w.Secret); err != nil {
		return err
	}
	return nil
}

func ListAstraAgentWebhooks(userId int) ([]*AstraAgentWebhook, error) {
	if DB == nil {
		return nil, nil
	}
	var list []*AstraAgentWebhook
	err := DB.Where("user_id = ?", userId).Order("id DESC").Limit(100).Find(&list).Error
	return list, err
}

func ListEnabledAstraAgentWebhooksForUser(userId int) ([]*AstraAgentWebhook, error) {
	if DB == nil {
		return nil, nil
	}
	var list []*AstraAgentWebhook
	err := DB.Where("user_id = ? AND enabled = ?", userId, true).Order("id ASC").Find(&list).Error
	return list, err
}

func GetAstraAgentWebhookOwned(id, userId int) (*AstraAgentWebhook, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var w AstraAgentWebhook
	err := DB.Where("id = ? AND user_id = ?", id, userId).First(&w).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &w, nil
}

func CreateAstraAgentWebhook(w *AstraAgentWebhook) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Create(w).Error
}

func UpdateAstraAgentWebhook(w *AstraAgentWebhook) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Save(w).Error
}

func DeleteAstraAgentWebhook(id, userId int) (bool, error) {
	if DB == nil {
		return false, nil
	}
	res := DB.Where("id = ? AND user_id = ?", id, userId).Delete(&AstraAgentWebhook{})
	return res.RowsAffected > 0, res.Error
}

// AstraAgentWebhookDelivery 记录出站回调的投递结果，支持失败重试和页面审计。
type AstraAgentWebhookDelivery struct {
	Id           int    `gorm:"primaryKey" json:"id"`
	WebhookId    int    `gorm:"index;not null" json:"webhook_id"`
	UserId       int    `gorm:"index;not null" json:"user_id"`
	TaskId       int    `gorm:"index" json:"task_id"`
	Event        string `gorm:"size:60;index" json:"event"`
	PayloadJson  string `gorm:"type:text" json:"payload_json"`
	Status       string `gorm:"size:20;index" json:"status"`
	Attempts     int    `json:"attempts"`
	ResponseCode int    `json:"response_code"`
	ResponseBody string `gorm:"size:500" json:"response_body"`
	Error        string `gorm:"size:500" json:"error"`
	CreatedAt    int64  `json:"created_at"`
	UpdatedAt    int64  `json:"updated_at"`
}

func (AstraAgentWebhookDelivery) TableName() string { return "astra_agent_webhook_deliveries" }

func CreateAstraAgentWebhookDelivery(d *AstraAgentWebhookDelivery) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Create(d).Error
}

func UpdateAstraAgentWebhookDelivery(id int, fields map[string]any) error {
	if DB == nil || id <= 0 {
		return nil
	}
	return DB.Model(&AstraAgentWebhookDelivery{}).Where("id = ?", id).Updates(fields).Error
}

func GetAstraAgentWebhookDelivery(id int) (*AstraAgentWebhookDelivery, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var d AstraAgentWebhookDelivery
	err := DB.First(&d, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func ListAstraAgentWebhookDeliveries(userId, webhookId, limit int) ([]*AstraAgentWebhookDelivery, error) {
	if DB == nil {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	var list []*AstraAgentWebhookDelivery
	q := DB.Where("user_id = ?", userId)
	if webhookId > 0 {
		q = q.Where("webhook_id = ?", webhookId)
	}
	err := q.Order("id DESC").Limit(limit).Find(&list).Error
	return list, err
}

func ListRetryableWebhookDeliveries() ([]*AstraAgentWebhookDelivery, error) {
	if DB == nil {
		return nil, nil
	}
	var list []*AstraAgentWebhookDelivery
	err := DB.Where("status IN ? AND attempts < ?", []string{"pending", "retrying"}, 4).Order("id ASC").Limit(100).Find(&list).Error
	return list, err
}
