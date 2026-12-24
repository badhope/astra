package model

import (
	"errors"
	"strings"

	"gorm.io/gorm"
)

// XjAgentGitHook 是用户为项目配置的 Git 平台入站 Webhook：
// Issue/PR 评论 @ 或打标签后自动创建 Agent 任务，并可把结果回评到 Issue/PR。
type XjAgentGitHook struct {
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

func (XjAgentGitHook) TableName() string { return "xj_agent_git_hooks" }

func (h *XjAgentGitHook) BeforeSave(_ *gorm.DB) error {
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

func (h *XjAgentGitHook) AfterFind(_ *gorm.DB) error {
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

func ListXjAgentGitHooks(userId, projectId int) ([]*XjAgentGitHook, error) {
	if DB == nil {
		return nil, nil
	}
	var list []*XjAgentGitHook
	q := DB.Where("user_id = ?", userId)
	if projectId > 0 {
		q = q.Where("project_id = ?", projectId)
	}
	err := q.Order("id DESC").Limit(100).Find(&list).Error
	return list, err
}

// ListXjAgentGitHooksByProject 返回项目下启用的仓库自动化配置，供团队项目统一选择 PR/MR 目标仓库。
func ListXjAgentGitHooksByProject(projectId int) ([]*XjAgentGitHook, error) {
	if DB == nil || projectId <= 0 {
		return nil, nil
	}
	var list []*XjAgentGitHook
	err := DB.Where("project_id = ? AND enabled = ?", projectId, true).Order("id ASC").Limit(20).Find(&list).Error
	return list, err
}

func GetXjAgentGitHook(id int) (*XjAgentGitHook, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var h XjAgentGitHook
	err := DB.First(&h, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &h, nil
}

func GetXjAgentGitHookOwned(id, userId int) (*XjAgentGitHook, error) {
	h, err := GetXjAgentGitHook(id)
	if err != nil || h == nil {
		return h, err
	}
	if h.UserId != userId {
		return nil, nil
	}
	return h, nil
}

func CreateXjAgentGitHook(h *XjAgentGitHook) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Create(h).Error
}

func UpdateXjAgentGitHook(h *XjAgentGitHook) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Save(h).Error
}

func DeleteXjAgentGitHook(id, userId int) (bool, error) {
	if DB == nil {
		return false, nil
	}
	res := DB.Where("id = ? AND user_id = ?", id, userId).Delete(&XjAgentGitHook{})
	if res.Error == nil && res.RowsAffected > 0 {
		_ = DB.Where("hook_id = ?", id).Delete(&XjAgentGitEvent{}).Error
	}
	return res.RowsAffected > 0, res.Error
}

// XjAgentGitEvent 记录每次入站 Webhook 的处理结果与回评状态，便于排查和审计。
type XjAgentGitEvent struct {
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

func (XjAgentGitEvent) TableName() string { return "xj_agent_git_events" }

func CreateXjAgentGitEvent(ev *XjAgentGitEvent) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Create(ev).Error
}

func UpdateXjAgentGitEvent(id int, fields map[string]any) error {
	if DB == nil || id <= 0 {
		return nil
	}
	return DB.Model(&XjAgentGitEvent{}).Where("id = ?", id).Updates(fields).Error
}

func GetXjAgentGitEvent(id int) (*XjAgentGitEvent, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var ev XjAgentGitEvent
	err := DB.First(&ev, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &ev, nil
}

func FindRecentXjAgentGitEvent(hookId int, deliveryId string, since int64) (*XjAgentGitEvent, error) {
	if DB == nil || strings.TrimSpace(deliveryId) == "" {
		return nil, nil
	}
	var ev XjAgentGitEvent
	err := DB.Where("hook_id = ? AND delivery_id = ? AND created_at >= ?", hookId, deliveryId, since).Order("id DESC").First(&ev).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &ev, nil
}

func ListXjAgentGitEvents(userId, projectId, hookId, limit int) ([]*XjAgentGitEvent, error) {
	if DB == nil {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	var list []*XjAgentGitEvent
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

func ListTriggeredGitEventsForWriteback() ([]*XjAgentGitEvent, error) {
	if DB == nil {
		return nil, nil
	}
	var list []*XjAgentGitEvent
	err := DB.Where("status = ? AND task_id > 0 AND comment_checked = ?", "triggered", false).Order("id ASC").Limit(200).Find(&list).Error
	return list, err
}

// XjAgentWebhook 是用户自己的任务事件回调地址（出站 Webhook）。
type XjAgentWebhook struct {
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

func (XjAgentWebhook) TableName() string { return "xj_agent_webhooks" }

func (w *XjAgentWebhook) BeforeSave(_ *gorm.DB) error {
	var err error
	if w.Secret, err = encryptAgentConfigField(w.Secret); err != nil {
		return err
	}
	return nil
}

func (w *XjAgentWebhook) AfterFind(_ *gorm.DB) error {
	var err error
	if w.Secret, err = decryptAgentConfigField(w.Secret); err != nil {
		return err
	}
	return nil
}

func ListXjAgentWebhooks(userId int) ([]*XjAgentWebhook, error) {
	if DB == nil {
		return nil, nil
	}
	var list []*XjAgentWebhook
	err := DB.Where("user_id = ?", userId).Order("id DESC").Limit(100).Find(&list).Error
	return list, err
}

func ListEnabledXjAgentWebhooksForUser(userId int) ([]*XjAgentWebhook, error) {
	if DB == nil {
		return nil, nil
	}
	var list []*XjAgentWebhook
	err := DB.Where("user_id = ? AND enabled = ?", userId, true).Order("id ASC").Find(&list).Error
	return list, err
}

func GetXjAgentWebhookOwned(id, userId int) (*XjAgentWebhook, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var w XjAgentWebhook
	err := DB.Where("id = ? AND user_id = ?", id, userId).First(&w).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &w, nil
}

func CreateXjAgentWebhook(w *XjAgentWebhook) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Create(w).Error
}

func UpdateXjAgentWebhook(w *XjAgentWebhook) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Save(w).Error
}

func DeleteXjAgentWebhook(id, userId int) (bool, error) {
	if DB == nil {
		return false, nil
	}
	res := DB.Where("id = ? AND user_id = ?", id, userId).Delete(&XjAgentWebhook{})
	return res.RowsAffected > 0, res.Error
}

// XjAgentWebhookDelivery 记录出站回调的投递结果，支持失败重试和页面审计。
type XjAgentWebhookDelivery struct {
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

func (XjAgentWebhookDelivery) TableName() string { return "xj_agent_webhook_deliveries" }

func CreateXjAgentWebhookDelivery(d *XjAgentWebhookDelivery) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	return DB.Create(d).Error
}

func UpdateXjAgentWebhookDelivery(id int, fields map[string]any) error {
	if DB == nil || id <= 0 {
		return nil
	}
	return DB.Model(&XjAgentWebhookDelivery{}).Where("id = ?", id).Updates(fields).Error
}

func GetXjAgentWebhookDelivery(id int) (*XjAgentWebhookDelivery, error) {
	if DB == nil || id <= 0 {
		return nil, nil
	}
	var d XjAgentWebhookDelivery
	err := DB.First(&d, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func ListXjAgentWebhookDeliveries(userId, webhookId, limit int) ([]*XjAgentWebhookDelivery, error) {
	if DB == nil {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	var list []*XjAgentWebhookDelivery
	q := DB.Where("user_id = ?", userId)
	if webhookId > 0 {
		q = q.Where("webhook_id = ?", webhookId)
	}
	err := q.Order("id DESC").Limit(limit).Find(&list).Error
	return list, err
}

func ListRetryableWebhookDeliveries() ([]*XjAgentWebhookDelivery, error) {
	if DB == nil {
		return nil, nil
	}
	var list []*XjAgentWebhookDelivery
	err := DB.Where("status IN ? AND attempts < ?", []string{"pending", "retrying"}, 4).Order("id ASC").Limit(100).Find(&list).Error
	return list, err
}
