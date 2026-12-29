package model

import "strings"

// P16：队列告警状态与通知去重（多实例原子抢占、冷却、恢复）。

// AstraAgentAlertState 记录每类队列告警的当前状态与最近通知时间，用于多实例防重复推送。
type AstraAgentAlertState struct {
	AlertKey       string `gorm:"primaryKey;size:64" json:"alert_key"`
	Active         bool   `json:"active"`
	Message        string `gorm:"size:500" json:"message"`
	Since          int64  `json:"since"`
	LastNotifiedAt int64  `json:"last_notified_at"`
	ResolvedAt     int64  `json:"resolved_at"`
	UpdatedAt      int64  `json:"updated_at"`
}

func (AstraAgentAlertState) TableName() string {
	return "astra_agent_alert_states"
}

func ensureAstraAgentAlertStateRow(key string, now int64) error {
	if DB == nil {
		return nil
	}
	return DB.Exec(
		"INSERT OR IGNORE INTO astra_agent_alert_states (alert_key, active, message, since, last_notified_at, resolved_at, updated_at) VALUES (?, 0, '', 0, 0, 0, ?)",
		key, now,
	).Error
}

// ClaimAstraAgentAlertNotify 原子抢占一条告警的通知资格：
// - 从非活跃变为活跃：立即抢占成功；
// - 持续活跃：仅当距上次通知超过 cooldown 秒才抢占成功；
// - 多个实例同时评估时，SQLite 条件 UPDATE 只有一行成功（RowsAffected==1）。
func ClaimAstraAgentAlertNotify(key, message string, now, cooldown int64) (bool, error) {
	key = strings.TrimSpace(key)
	if DB == nil || key == "" {
		return false, nil
	}
	if cooldown < 0 {
		cooldown = 0
	}
	if err := ensureAstraAgentAlertStateRow(key, now); err != nil {
		return false, err
	}
	res := DB.Exec(
		`UPDATE astra_agent_alert_states
		 SET active = 1,
		     message = ?,
		     since = CASE WHEN active = 1 THEN since ELSE ? END,
		     last_notified_at = ?,
		     resolved_at = 0,
		     updated_at = ?
		 WHERE alert_key = ? AND (active = 0 OR last_notified_at <= ?)`,
		message, now, now, now, key, now-cooldown,
	)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// TouchAstraAgentAlertMessage 在告警持续活跃但处于通知冷却期时，刷新管理台看到的最新文案。
func TouchAstraAgentAlertMessage(key, message string, now int64) error {
	if DB == nil {
		return nil
	}
	return DB.Exec(
		"UPDATE astra_agent_alert_states SET message = ?, updated_at = ? WHERE alert_key = ? AND active = 1",
		message, now, strings.TrimSpace(key),
	).Error
}

// ResolveAstraAgentAlert 将活跃告警原子标记为已恢复；仅当确实由活跃变为已恢复时返回 true 与旧文案。
func ResolveAstraAgentAlert(key string, now int64) (bool, string, error) {
	key = strings.TrimSpace(key)
	if DB == nil || key == "" {
		return false, "", nil
	}
	var prev AstraAgentAlertState
	lookup := DB.Where("alert_key = ?", key).Limit(1).Find(&prev)
	if lookup.Error != nil {
		return false, "", lookup.Error
	}
	if lookup.RowsAffected == 0 || !prev.Active {
		return false, "", nil
	}
	res := DB.Exec(
		"UPDATE astra_agent_alert_states SET active = 0, resolved_at = ?, updated_at = ? WHERE alert_key = ? AND active = 1",
		now, now, key,
	)
	if res.Error != nil {
		return false, "", res.Error
	}
	if res.RowsAffected != 1 {
		return false, "", nil
	}
	return true, prev.Message, nil
}

// ListAstraAgentAlertStates 返回最近的告警状态，活跃与最近更新优先。
func ListAstraAgentAlertStates(limit int) ([]AstraAgentAlertState, error) {
	out := make([]AstraAgentAlertState, 0, 8)
	if DB == nil {
		return out, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	err := DB.Order("active DESC, updated_at DESC, alert_key ASC").Limit(limit).Find(&out).Error
	return out, err
}
