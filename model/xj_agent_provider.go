package model

import (
	"time"

	"gorm.io/gorm"
)

// XjAgentProvider 保存用户自行配置的中转接口（BYOK）。与站内分组、价格和余额完全独立。
type XjAgentProvider struct {
	Id         int    `json:"id" gorm:"primaryKey"`
	UserId     int    `json:"user_id" gorm:"uniqueIndex"`
	BaseURL    string `json:"base_url" gorm:"type:text"`
	APIKeyEnc  string `json:"-" gorm:"column:api_key_enc;type:text"`
	Model      string `json:"model" gorm:"type:varchar(255)"`
	ModelsJson string `json:"models_json" gorm:"type:text"`
	UpdatedAt  int64  `json:"updated_at"`
}

func GetXjAgentProvider(userId int) (*XjAgentProvider, error) {
	if userId == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	var p XjAgentProvider
	err := DB.Where("user_id = ?", userId).First(&p).Error
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func SaveXjAgentProvider(p *XjAgentProvider) error {
	var existing XjAgentProvider
	err := DB.Where("user_id = ?", p.UserId).First(&existing).Error
	if err == nil {
		p.Id = existing.Id
		p.UpdatedAt = time.Now().Unix()
		return DB.Save(p).Error
	}
	if err == gorm.ErrRecordNotFound {
		p.UpdatedAt = time.Now().Unix()
		return DB.Create(p).Error
	}
	return err
}

func EncryptXjAgentProviderField(v string) (string, error) { return encryptAgentConfigField(v) }

func DecryptXjAgentProviderField(v string) (string, error) { return decryptAgentConfigField(v) }

func DeleteXjAgentProvider(userId int) error {
	return DB.Where("user_id = ?", userId).Delete(&XjAgentProvider{}).Error
}
