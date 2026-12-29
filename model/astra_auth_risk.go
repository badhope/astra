package model

import (
	"fmt"
	"strings"
)

// Astra 登录 / 注册异常风控：事件表 + 自动频控 + 管理员手动封禁。
// 轻量落库，不依赖外部服务；密码等敏感信息绝不入表。

type AstraAuthEvent struct {
	ID        int    `gorm:"primaryKey" json:"id"`
	CreatedAt int64  `gorm:"index" json:"createdAt"`
	Event     string `gorm:"size:32;index" json:"event"`
	Username  string `gorm:"size:80;index" json:"username"`
	UserID    int    `json:"userId"`
	IP        string `gorm:"size:64;index" json:"ip"`
	UA        string `gorm:"size:255" json:"ua"`
	Detail    string `gorm:"size:255" json:"detail"`
}

type AstraAuthBlock struct {
	ID        int    `gorm:"primaryKey" json:"id"`
	Scope     string `gorm:"size:16;index" json:"scope"` // ip | username
	Key       string `gorm:"size:100;index" json:"key"`
	Reason    string `gorm:"size:255" json:"reason"`
	Until     int64  `gorm:"index" json:"until"`
	CreatedBy string `gorm:"size:64" json:"createdBy"`
	CreatedAt int64  `json:"createdAt"`
}

const (
	AstraLoginWindowSec int64 = 15 * 60
	AstraLoginUserMax         = 8
	AstraLoginIPMax           = 30
	AstraRegisterWindow int64 = 3600
	AstraRegisterIPMax        = 8
)

func AstraRecordAuthEvent(event, username string, userID int, ip, ua, detail string) {
	if DB == nil {
		return
	}
	if len(username) > 80 {
		username = username[:80]
	}
	if len(ua) > 250 {
		ua = ua[:250]
	}
	if len(detail) > 250 {
		detail = detail[:250]
	}
	_ = DB.Create(&AstraAuthEvent{
		CreatedAt: astraNow(), Event: event, Username: strings.TrimSpace(username),
		UserID: userID, IP: strings.TrimSpace(ip), UA: ua, Detail: detail,
	}).Error
}

func astraActiveManualBlocks(scope, key string, now int64) []AstraAuthBlock {
	var blocks []AstraAuthBlock
	if DB == nil || key == "" {
		return blocks
	}
	_ = DB.Where("scope = ? AND key = ? AND until > ?", scope, key, now).Order("until desc").Find(&blocks).Error
	return blocks
}

func astraLastSuccess(event, username, ip string, since int64) int64 {
	var row AstraAuthEvent
	q := DB.Where("event = ? AND created_at >= ?", event, since)
	if username != "" {
		q = q.Where("username = ?", username)
	} else if ip != "" {
		q = q.Where("ip = ?", ip)
	} else {
		return 0
	}
	if err := q.Order("created_at desc").First(&row).Error; err == nil {
		return row.CreatedAt
	}
	return 0
}

// AstraCheckLoginRisk 返回是否允许登录；触发阈值时返回中文提示与剩余秒数。
func AstraCheckLoginRisk(ip, username string) (bool, string, int64) {
	if DB == nil {
		return true, "", 0
	}
	now := astraNow()
	username = strings.TrimSpace(username)
	ip = strings.TrimSpace(ip)
	if blocks := astraActiveManualBlocks("username", strings.ToLower(username), now); len(blocks) > 0 {
		b := blocks[0]
		return false, "该账号已被限制登录：" + b.Reason, b.Until - now
	}
	if blocks := astraActiveManualBlocks("ip", ip, now); len(blocks) > 0 {
		b := blocks[0]
		return false, "当前网络已被限制登录：" + b.Reason, b.Until - now
	}
	winStart := now - AstraLoginWindowSec
	if username != "" {
		cut := winStart
		if s := astraLastSuccess("login_success", username, "", winStart); s > cut {
			cut = s
		}
		var n int64
		_ = DB.Model(&AstraAuthEvent{}).Where(
			"event = ? AND username = ? AND created_at >= ?", "login_failed", username, cut,
		).Count(&n).Error
		if n >= AstraLoginUserMax {
			// 以该用户名最近一次失败时间 + 窗口作为解封时间。
			var last AstraAuthEvent
			_ = DB.Where("event = ? AND username = ? AND created_at >= ?", "login_failed", username, cut).
				Order("created_at desc").First(&last).Error
			until := last.CreatedAt + AstraLoginWindowSec
			if until <= now {
				until = now + 60
			}
			return false, fmt.Sprintf("密码错误次数过多，请 %d 分钟后再试", int((until-now+59)/60)), until - now
		}
	}
	if ip != "" {
		cut := winStart
		if s := astraLastSuccess("login_success", "", ip, winStart); s > cut {
			cut = s
		}
		var n int64
		_ = DB.Model(&AstraAuthEvent{}).Where(
			"event = ? AND ip = ? AND created_at >= ?", "login_failed", ip, cut,
		).Count(&n).Error
		if n >= AstraLoginIPMax {
			return false, "当前网络登录失败次数过多，请稍后再试", AstraLoginWindowSec
		}
	}
	return true, "", 0
}

func AstraCheckRegisterRisk(ip string) (bool, string) {
	if DB == nil {
		return true, ""
	}
	now := astraNow()
	ip = strings.TrimSpace(ip)
	if blocks := astraActiveManualBlocks("ip", ip, now); len(blocks) > 0 {
		return false, "当前网络已被限制注册：" + blocks[0].Reason
	}
	var n int64
	_ = DB.Model(&AstraAuthEvent{}).Where(
		"ip = ? AND event IN ? AND created_at >= ?",
		ip, []string{"register_failed", "register_success"}, now-AstraRegisterWindow,
	).Count(&n).Error
	if n >= AstraRegisterIPMax {
		return false, "当前网络注册过于频繁，请 1 小时后再试"
	}
	return true, ""
}
