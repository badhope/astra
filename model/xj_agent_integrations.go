package model

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
)

// XjAgentMCPServer 是管理员在后台维护的 MCP 服务配置。
// 可能包含密钥的 env / headers / oauth 以加密形式落库（复用 Token 的 AES-GCM 密钥）。
type XjAgentMCPServer struct {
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

func (XjAgentMCPServer) TableName() string { return "xj_agent_mcp_servers" }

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

func (s *XjAgentMCPServer) BeforeSave(_ *gorm.DB) error {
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

func (s *XjAgentMCPServer) AfterFind(_ *gorm.DB) error {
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

func ListXjAgentMCPServers() ([]*XjAgentMCPServer, error) {
	if DB == nil {
		return nil, nil
	}
	var list []*XjAgentMCPServer
	err := DB.Order("name ASC").Find(&list).Error
	return list, err
}

func GetXjAgentMCPServerByName(name string) (*XjAgentMCPServer, error) {
	if DB == nil {
		return nil, nil
	}
	var srv XjAgentMCPServer
	err := DB.Where("LOWER(name) = ?", strings.ToLower(strings.TrimSpace(name))).First(&srv).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &srv, nil
}

func SaveXjAgentMCPServer(row *XjAgentMCPServer) (*XjAgentMCPServer, error) {
	if DB == nil {
		return nil, errors.New("数据库未初始化")
	}
	now := time.Now().Unix()
	existing, err := GetXjAgentMCPServerByName(row.Name)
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

func DeleteXjAgentMCPServer(name string) (bool, error) {
	if DB == nil {
		return false, nil
	}
	res := DB.Where("LOWER(name) = ?", strings.ToLower(strings.TrimSpace(name))).Delete(&XjAgentMCPServer{})
	return res.RowsAffected > 0, res.Error
}

// XjAgentNotifyChannel 是管理员配置的审批通知通道；secret 加密落库。
type XjAgentNotifyChannel struct {
	Id        int    `gorm:"primaryKey" json:"id"`
	Name      string `gorm:"size:80" json:"name"`
	Type      string `gorm:"size:20;not null" json:"type"`
	URL       string `gorm:"size:800;not null" json:"url"`
	Secret    string `gorm:"size:500" json:"-"`
	Enabled   bool   `gorm:"default:true" json:"enabled"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

func (XjAgentNotifyChannel) TableName() string { return "xj_agent_notify_channels" }

func (c *XjAgentNotifyChannel) BeforeSave(_ *gorm.DB) error {
	var err error
	if c.Secret, err = encryptAgentConfigField(c.Secret); err != nil {
		return err
	}
	return nil
}

func (c *XjAgentNotifyChannel) AfterFind(_ *gorm.DB) error {
	var err error
	if c.Secret, err = decryptAgentConfigField(c.Secret); err != nil {
		return err
	}
	return nil
}

func ListXjAgentNotifyChannels() ([]*XjAgentNotifyChannel, error) {
	if DB == nil {
		return nil, nil
	}
	var list []*XjAgentNotifyChannel
	err := DB.Order("id ASC").Find(&list).Error
	return list, err
}

func GetXjAgentNotifyChannel(id int) (*XjAgentNotifyChannel, error) {
	if DB == nil {
		return nil, nil
	}
	var ch XjAgentNotifyChannel
	err := DB.First(&ch, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &ch, nil
}

func SaveXjAgentNotifyChannel(ch *XjAgentNotifyChannel) (*XjAgentNotifyChannel, error) {
	if DB == nil {
		return nil, errors.New("数据库未初始化")
	}
	now := time.Now().Unix()
	if ch.Id > 0 {
		existing, err := GetXjAgentNotifyChannel(ch.Id)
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

func DeleteXjAgentNotifyChannel(id int) (bool, error) {
	if DB == nil {
		return false, nil
	}
	res := DB.Delete(&XjAgentNotifyChannel{}, id)
	return res.RowsAffected > 0, res.Error
}
