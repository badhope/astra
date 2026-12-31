package model

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AstraAgentMCPServer 是管理员在后台维护的 MCP 服务配置。
// 可能包含密钥的 env / headers / oauth 以加密形式落库（复用 Token 的 AES-GCM 密钥）。
type AstraAgentMCPServer struct {
	Id          int    `gorm:"primaryKey" json:"id"`
	Name        string `gorm:"size:80;uniqueIndex;not null" json:"name"`
	Enabled     bool   `gorm:"default:true" json:"enabled"`
	URL         string `gorm:"size:600" json:"url"`
	Command     string `gorm:"size:300" json:"command"`
	ArgsJson    string `gorm:"type:text" json:"args_json"`
	EnvJson     string `gorm:"type:text" json:"env_json"`
	HeadersJson string `gorm:"type:text" json:"headers_json"`
	OAuthJson   string `gorm:"type:text" json:"oauth_json"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

func (AstraAgentMCPServer) TableName() string { return "astra_agent_mcp_servers" }

func encryptAgentConfigField(v string) (string, error) {
	if strings.TrimSpace(v) == "" || strings.HasPrefix(v, tokenKeyEncPrefix) {
		return v, nil
	}
	return encryptTokenKey(v)
}

func decryptAgentConfigField(v string) (string, error) {
	if strings.TrimSpace(v) == "" || !strings.HasPrefix(v, tokenKeyEncPrefix) {
		return v, nil
	}
	return decryptTokenKey(v)
}

func (s *AstraAgentMCPServer) BeforeSave(_ *gorm.DB) error {
	var err error
	if s.EnvJson, err = encryptAgentConfigField(s.EnvJson); err != nil {
		return err
	}
	if s.HeadersJson, err = encryptAgentConfigField(s.HeadersJson); err != nil {
		return err
	}
	if s.OAuthJson, err = encryptAgentConfigField(s.OAuthJson); err != nil {
		return err
	}
	return nil
}

func (s *AstraAgentMCPServer) AfterFind(_ *gorm.DB) error {
	var err error
	if s.EnvJson, err = decryptAgentConfigField(s.EnvJson); err != nil {
		return err
	}
	if s.HeadersJson, err = decryptAgentConfigField(s.HeadersJson); err != nil {
		return err
	}
	if s.OAuthJson, err = decryptAgentConfigField(s.OAuthJson); err != nil {
		return err
	}
	return nil
}

func ListAstraAgentMCPServers() ([]*AstraAgentMCPServer, error) {
	if DB == nil {
		return nil, nil
	}
	var list []*AstraAgentMCPServer
	err := DB.Order("name ASC").Find(&list).Error
	return list, err
}

func GetAstraAgentMCPServerByName(name string) (*AstraAgentMCPServer, error) {
	if DB == nil {
		return nil, nil
	}
	var srv AstraAgentMCPServer
	err := DB.Where("LOWER(name) = ?", strings.ToLower(strings.TrimSpace(name))).First(&srv).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &srv, nil
}

func SaveAstraAgentMCPServer(row *AstraAgentMCPServer) (*AstraAgentMCPServer, error) {
	if DB == nil {
		return nil, errors.New("数据库未初始化")
	}
	now := time.Now().Unix()
	existing, err := GetAstraAgentMCPServerByName(row.Name)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		row.Id = existing.Id
		row.CreatedAt = existing.CreatedAt
		row.UpdatedAt = now
		if err := DB.Save(row).Error; err != nil {
			return nil, err
		}
		return row, nil
	}
	row.CreatedAt = now
	row.UpdatedAt = now
	if err := DB.Create(row).Error; err != nil {
		return nil, err
	}
	return row, nil
}

func DeleteAstraAgentMCPServer(name string) (bool, error) {
	if DB == nil {
		return false, nil
	}
	res := DB.Where("LOWER(name) = ?", strings.ToLower(strings.TrimSpace(name))).Delete(&AstraAgentMCPServer{})
	return res.RowsAffected > 0, res.Error
}

// AstraAgentMCPDiscovery 缓存 MCP 服务最近一次健康探测/工具发现的结果。
// 不保存任何请求头、环境变量或 OAuth 密钥，仅保存工具元数据与探测状态。
type AstraAgentMCPDiscovery struct {
	ServerName      string `gorm:"primaryKey;size:80" json:"server_name"`
	ConfigHash      string `gorm:"size:64" json:"config_hash"`
	ProtocolVersion string `gorm:"size:40" json:"protocol_version"`
	ToolsJson       string `gorm:"type:text" json:"-"`
	ToolCount       int    `json:"tool_count"`
	Healthy         bool   `json:"healthy"`
	LatencyMs       int64  `json:"latency_ms"`
	LastError       string `gorm:"size:600" json:"last_error"`
	DiscoveredAt    int64  `json:"discovered_at"`
	CheckedAt       int64  `json:"checked_at"`
	ExpiresAt       int64  `json:"expires_at"`
}

func (AstraAgentMCPDiscovery) TableName() string { return "astra_agent_mcp_discoveries" }

func GetAstraAgentMCPDiscovery(serverName string) (*AstraAgentMCPDiscovery, error) {
	if DB == nil {
		return nil, nil
	}
	var row AstraAgentMCPDiscovery
	err := DB.Where("server_name = ?", strings.TrimSpace(serverName)).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func ListAstraAgentMCPDiscoveries() ([]*AstraAgentMCPDiscovery, error) {
	if DB == nil {
		return nil, nil
	}
	var rows []*AstraAgentMCPDiscovery
	err := DB.Order("server_name ASC").Find(&rows).Error
	return rows, err
}

func SaveAstraAgentMCPDiscovery(row *AstraAgentMCPDiscovery) error {
	if DB == nil {
		return errors.New("数据库未初始化")
	}
	if row == nil || strings.TrimSpace(row.ServerName) == "" {
		return errors.New("缺少 MCP 服务名称")
	}
	row.ServerName = strings.TrimSpace(row.ServerName)
	return DB.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "server_name"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"config_hash", "protocol_version", "tools_json", "tool_count",
			"healthy", "latency_ms", "last_error", "discovered_at", "checked_at", "expires_at",
		}),
	}).Create(row).Error
}

func DeleteAstraAgentMCPDiscovery(serverName string) (bool, error) {
	if DB == nil {
		return false, nil
	}
	res := DB.Where("server_name = ?", strings.TrimSpace(serverName)).Delete(&AstraAgentMCPDiscovery{})
	return res.RowsAffected > 0, res.Error
}

// AstraAgentNotifyChannel 是管理员配置的审批通知通道；secret 加密落库。
type AstraAgentNotifyChannel struct {
	Id        int    `gorm:"primaryKey" json:"id"`
	Name      string `gorm:"size:80" json:"name"`
	Type      string `gorm:"size:20;not null" json:"type"`
	URL       string `gorm:"size:800;not null" json:"url"`
	Secret    string `gorm:"size:500" json:"-"`
	Enabled   bool   `gorm:"default:true" json:"enabled"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

func (AstraAgentNotifyChannel) TableName() string { return "astra_agent_notify_channels" }

func (c *AstraAgentNotifyChannel) BeforeSave(_ *gorm.DB) error {
	var err error
	if c.Secret, err = encryptAgentConfigField(c.Secret); err != nil {
		return err
	}
	return nil
}

func (c *AstraAgentNotifyChannel) AfterFind(_ *gorm.DB) error {
	var err error
	if c.Secret, err = decryptAgentConfigField(c.Secret); err != nil {
		return err
	}
	return nil
}

func ListAstraAgentNotifyChannels() ([]*AstraAgentNotifyChannel, error) {
	if DB == nil {
		return nil, nil
	}
	var list []*AstraAgentNotifyChannel
	err := DB.Order("id ASC").Find(&list).Error
	return list, err
}

func GetAstraAgentNotifyChannel(id int) (*AstraAgentNotifyChannel, error) {
	if DB == nil {
		return nil, nil
	}
	var ch AstraAgentNotifyChannel
	err := DB.First(&ch, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &ch, nil
}

func SaveAstraAgentNotifyChannel(ch *AstraAgentNotifyChannel) (*AstraAgentNotifyChannel, error) {
	if DB == nil {
		return nil, errors.New("数据库未初始化")
	}
	now := time.Now().Unix()
	if ch.Id > 0 {
		existing, err := GetAstraAgentNotifyChannel(ch.Id)
		if err != nil {
			return nil, err
		}
		if existing == nil {
			return nil, errors.New("通知通道不存在")
		}
		ch.CreatedAt = existing.CreatedAt
		ch.UpdatedAt = now
		if err := DB.Save(ch).Error; err != nil {
			return nil, err
		}
		return ch, nil
	}
	ch.CreatedAt = now
	ch.UpdatedAt = now
	if err := DB.Create(ch).Error; err != nil {
		return nil, err
	}
	return ch, nil
}

func DeleteAstraAgentNotifyChannel(id int) (bool, error) {
	if DB == nil {
		return false, nil
	}
	res := DB.Delete(&AstraAgentNotifyChannel{}, id)
	return res.RowsAffected > 0, res.Error
}
