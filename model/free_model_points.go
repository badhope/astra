package model

import (
	"database/sql"
	"errors"

	"github.com/QuantumNous/new-api/common"
)

// GetFreeModelPoints 返回用户的贡献积分余额（user_points.points）。
// 该表由共建服务维护；不存在该表或没有记录时按 0 处理。
func GetFreeModelPoints(userId int) (float64, error) {
	if userId == 0 {
		return 0, nil
	}
	var pts sql.NullFloat64
	err := DB.Raw("SELECT points FROM user_points WHERE user_id = ?", userId).Row().Scan(&pts)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if !pts.Valid {
		return 0, nil
	}
	return pts.Float64, nil
}

// ConsumeFreeModelPoints 原子扣减积分；余额不足时返回 false 和当前余额。
func ConsumeFreeModelPoints(userId int, cost float64) (bool, float64, error) {
	if userId == 0 || cost <= 0 {
		return false, 0, nil
	}
	res := DB.Exec("UPDATE user_points SET points = points - ?, updated_at = ? WHERE user_id = ? AND points >= ?",
		cost, common.GetTimestamp(), userId, cost)
	if res.Error != nil {
		return false, 0, res.Error
	}
	pts, _ := GetFreeModelPoints(userId)
	return res.RowsAffected > 0, pts, nil
}

// RefundFreeModelPoints 上游失败时把预扣的积分退回。
func RefundFreeModelPoints(userId int, cost float64) {
	if userId == 0 || cost <= 0 {
		return
	}
	err := DB.Exec("UPDATE user_points SET points = points + ?, updated_at = ? WHERE user_id = ?",
		cost, common.GetTimestamp(), userId).Error
	if err != nil {
		common.SysError("refund free model points failed: " + err.Error())
	}
}
