package model

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/badhope/astra/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	astraAgentPushVAPIDPublicOption  = "astra.agent.push.vapid_public_key"
	astraAgentPushVAPIDPrivateOption = "astra.agent.push.vapid_private_key"
)

// AstraAgentPushSubscription 保存浏览器 PushSubscription。Endpoint 是浏览器推送服务的私有地址，
// 列表接口只返回脱敏后的 host；P256dh / Auth 为订阅密钥，仅在服务端加密发送时使用。
type AstraAgentPushSubscription struct {
	Id            int    `gorm:"primaryKey" json:"id"`
	UserId        int    `gorm:"index;not null" json:"user_id"`
	EndpointHash  string `gorm:"size:64;not null;uniqueIndex" json:"-"`
	Endpoint      string `gorm:"type:text;not null" json:"-"`
	P256dh        string `gorm:"size:255;not null" json:"-"`
	Auth          string `gorm:"size:128;not null" json:"-"`
	UserAgent     string `gorm:"size:255" json:"user_agent"`
	FailureCount  int    `gorm:"default:0" json:"failure_count"`
	LastError     string `gorm:"size:500" json:"last_error"`
	LastSuccessAt int64  `gorm:"default:0" json:"last_success_at"`
	CreatedAt     int64  `json:"created_at"`
	UpdatedAt     int64  `json:"updated_at"`
}

func (AstraAgentPushSubscription) TableName() string { return "astra_agent_push_subscriptions" }

func astraAgentPushEndpointHash(endpoint string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(endpoint)))
	return hex.EncodeToString(sum[:])
}

func SaveAstraAgentPushSubscription(userId int, endpoint, p256dh, auth, userAgent string) (*AstraAgentPushSubscription, error) {
	if DB == nil {
		return nil, errors.New("数据库未初始化")
	}
	if userId <= 0 {
		return nil, errors.New("invalid user")
	}
	endpoint = strings.TrimSpace(endpoint)
	p256dh = strings.TrimSpace(p256dh)
	auth = strings.TrimSpace(auth)
	userAgent = strings.TrimSpace(userAgent)
	if len(userAgent) > 250 {
		userAgent = userAgent[:250]
	}
	now := common.GetTimestamp()
	hash := astraAgentPushEndpointHash(endpoint)
	var existing AstraAgentPushSubscription
	err := DB.Where("endpoint_hash = ?", hash).First(&existing).Error
	if err == nil {
		// 同一浏览器切换账号时，把订阅归属迁移到当前用户，避免继续收到上一个账号的通知。
		updates := map[string]any{
			"user_id": userId, "endpoint": endpoint, "p256dh": p256dh, "auth": auth,
			"user_agent": userAgent, "failure_count": 0, "last_error": "", "updated_at": now,
		}
		if err := DB.Model(&AstraAgentPushSubscription{}).Where("id = ?", existing.Id).Updates(updates).Error; err != nil {
			return nil, err
		}
		existing.UserId, existing.Endpoint, existing.P256dh, existing.Auth = userId, endpoint, p256dh, auth
		existing.UserAgent, existing.FailureCount, existing.LastError, existing.UpdatedAt = userAgent, 0, "", now
		return &existing, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	row := &AstraAgentPushSubscription{
		UserId: userId, EndpointHash: hash, Endpoint: endpoint, P256dh: p256dh, Auth: auth,
		UserAgent: userAgent, CreatedAt: now, UpdatedAt: now,
	}
	if err := DB.Create(row).Error; err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") || strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			// 并发订阅同一 endpoint：回读并更新归属。
			var again AstraAgentPushSubscription
			if e := DB.Where("endpoint_hash = ?", hash).First(&again).Error; e == nil {
				return SaveAstraAgentPushSubscription(userId, endpoint, p256dh, auth, userAgent)
			}
		}
		return nil, err
	}
	return row, nil
}

func ListAstraAgentPushSubscriptionsByUser(userId int) ([]*AstraAgentPushSubscription, error) {
	if DB == nil || userId <= 0 {
		return nil, nil
	}
	var list []*AstraAgentPushSubscription
	err := DB.Where("user_id = ?", userId).Order("updated_at DESC, id DESC").Limit(20).Find(&list).Error
	return list, err
}

func CountAstraAgentPushSubscriptionsByUser(userId int) int64 {
	if DB == nil || userId <= 0 {
		return 0
	}
	var n int64
	DB.Model(&AstraAgentPushSubscription{}).Where("user_id = ?", userId).Count(&n)
	return n
}

func DeleteAstraAgentPushSubscriptionByEndpoint(userId int, endpoint string) (bool, error) {
	if DB == nil || userId <= 0 || strings.TrimSpace(endpoint) == "" {
		return false, nil
	}
	res := DB.Where("user_id = ? AND endpoint_hash = ?", userId, astraAgentPushEndpointHash(endpoint)).Delete(&AstraAgentPushSubscription{})
	return res.RowsAffected > 0, res.Error
}

func DeleteAstraAgentPushSubscriptionByID(id int) error {
	if DB == nil || id <= 0 {
		return nil
	}
	return DB.Where("id = ?", id).Delete(&AstraAgentPushSubscription{}).Error
}

func MarkAstraAgentPushSubscriptionResult(id int, success bool, errMsg string) {
	if DB == nil || id <= 0 {
		return
	}
	now := common.GetTimestamp()
	if success {
		DB.Model(&AstraAgentPushSubscription{}).Where("id = ?", id).Updates(map[string]any{
			"failure_count": 0, "last_error": "", "last_success_at": now, "updated_at": now,
		})
		return
	}
	if len(errMsg) > 480 {
		errMsg = errMsg[:480]
	}
	DB.Model(&AstraAgentPushSubscription{}).Where("id = ?", id).Updates(map[string]any{
		"failure_count": gorm.Expr("failure_count + 1"), "last_error": errMsg, "updated_at": now,
	})
}

var astraAgentPushVAPIDMu sync.Mutex

func astraAgentPushOptionValue(key string) (string, bool) {
	if DB == nil {
		return "", false
	}
	var opt Option
	if err := DB.Where("key = ?", key).Limit(1).Find(&opt).Error; err != nil || opt.Key == "" {
		return "", false
	}
	return opt.Value, true
}

func astraAgentPushSaveOption(key, value string) error {
	return DB.Clauses(clause.OnConflict{UpdateAll: true}).Create(&Option{Key: key, Value: value}).Error
}

// GetOrCreateAstraAgentPushVAPIDKeys 返回浏览器 Web Push 使用的 VAPID 公钥（base64url 未压缩点）
// 与私钥。首次调用生成 P-256 密钥并持久化；私钥以 Token 级 AES-GCM 密钥加密后落库。
func GetOrCreateAstraAgentPushVAPIDKeys() (string, *ecdsa.PrivateKey, error) {
	if DB == nil {
		return "", nil, errors.New("数据库未初始化")
	}
	astraAgentPushVAPIDMu.Lock()
	defer astraAgentPushVAPIDMu.Unlock()
	pubRaw, hasPub := astraAgentPushOptionValue(astraAgentPushVAPIDPublicOption)
	privRaw, hasPriv := astraAgentPushOptionValue(astraAgentPushVAPIDPrivateOption)
	if hasPub && hasPriv {
		plain, err := decryptAgentConfigField(privRaw)
		if err != nil {
			return "", nil, err
		}
		block, _ := pem.Decode([]byte(plain))
		if block == nil {
			return "", nil, errors.New("VAPID 私钥格式无效")
		}
		priv, err := x509.ParseECPrivateKey(block.Bytes)
		if err != nil {
			return "", nil, err
		}
		expected := base64.RawURLEncoding.EncodeToString(elliptic.Marshal(elliptic.P256(), priv.X, priv.Y))
		if pubRaw != expected {
			return "", nil, errors.New("VAPID 公私钥不匹配")
		}
		return pubRaw, priv, nil
	}
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", nil, err
	}
	der, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return "", nil, err
	}
	encPriv, err := encryptAgentConfigField(string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})))
	if err != nil {
		return "", nil, err
	}
	pub := base64.RawURLEncoding.EncodeToString(elliptic.Marshal(elliptic.P256(), priv.X, priv.Y))
	if err := astraAgentPushSaveOption(astraAgentPushVAPIDPrivateOption, encPriv); err != nil {
		return "", nil, err
	}
	if err := astraAgentPushSaveOption(astraAgentPushVAPIDPublicOption, pub); err != nil {
		return "", nil, err
	}
	return pub, priv, nil
}

// AstraAgentPushCleanupStale 清理长期失败的订阅，避免无限堆积。
func AstraAgentPushCleanupStale() {
	if DB == nil {
		return
	}
	cutoff := time.Now().AddDate(0, 0, -30).Unix()
	DB.Where("failure_count >= 10 AND updated_at < ?", cutoff).Delete(&AstraAgentPushSubscription{})
}
