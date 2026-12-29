package model

import (
	"time"

	"gorm.io/gorm"
)

// AstraAgentProvider 保存用户自行配置的中转接口（BYOK）。与站内分组、价格和余额完全独立。
type AstraAgentProvider struct {
	Id         int    `json:"id" gorm:"primaryKey"`
	UserId     int    `json:"user_id" gorm:"uniqueIndex"`
	BaseURL    string `json:"base_url" gorm:"type:text"`
	APIKeyEnc  string `json:"-" gorm:"column:api_key_enc;type:text"`
	Model      string `json:"model" gorm:"type:varchar(255)"`
	ModelsJson string `json:"models_json" gorm:"type:text"`
	UpdatedAt  int64  `json:"updated_at"`
}

func GetAstraAgentProvider(userId int) (*AstraAgentProvider, error) {
	if userId == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	var p AstraAgentProvider
	err := DB.Where("user_id = ?", userId).First(&p).Error
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func SaveAstraAgentProvider(p *AstraAgentProvider) error {
	var existing AstraAgentProvider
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

func EncryptAstraAgentProviderField(v string) (string, error) { return encryptAgentConfigField(v) }

func DecryptAstraAgentProviderField(v string) (string, error) { return decryptAgentConfigField(v) }

func DeleteAstraAgentProvider(userId int) error {
	return DB.Where("user_id = ?", userId).Delete(&AstraAgentProvider{}).Error
}
