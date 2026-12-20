package model

import (
	"strconv"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/QuantumNous/new-api/common"
)

// FreeModelDailyUsage 记录免费模型「每用户 / 每模型 / 每天」的调用次数。
type FreeModelDailyUsage struct {
	Id        int    `gorm:"primaryKey"`
	UserId    int    `gorm:"not null;uniqueIndex:idx_free_model_usage"`
	ModelName string `gorm:"size:128;not null;uniqueIndex:idx_free_model_usage"`
	Day       string `gorm:"size:10;not null;uniqueIndex:idx_free_model_usage"`
	CallCount int    `gorm:"not null;default:0"`
	UpdatedAt int64  `gorm:"not null;default:0"`
}

func (FreeModelDailyUsage) TableName() string {
	return "free_model_daily_usage"
}

func FreeModelUsageDay(t time.Time) string {
	return t.Format("2006-01-02")
}

func freeUsageWhere(tx *gorm.DB, userId int, modelName, day string) *gorm.DB {
	return tx.Where("user_id = ? AND model_name = ? AND day = ?", userId, modelName, day)
}

// ReserveFreeModelUsage 先占用一次额度再校验上限。
func ReserveFreeModelUsage(userId int, modelName, day string, userLimit, siteLimit int) (bool, string, error) {
	if modelName == "" || userId == 0 {
		return true, "", nil
	}
	allowed := true
	reason := ""
	err := DB.Transaction(func(tx *gorm.DB) error {
		row := FreeModelDailyUsage{
			UserId:    userId,
			ModelName: modelName,
			Day:       day,
			CallCount: 1,
			UpdatedAt: common.GetTimestamp(),
		}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}, {Name: "model_name"}, {Name: "day"}},
			DoUpdates: clause.Assignments(map[string]any{"call_count": gorm.Expr("call_count + 1"), "updated_at": common.GetTimestamp()}),
		}).Create(&row).Error; err != nil {
			return err
		}
		var userCount int64
		if err := freeUsageWhere(tx.Model(&FreeModelDailyUsage{}), userId, modelName, day).
			Select("COALESCE(call_count, 0) as c").Row().Scan(&userCount); err != nil {
			return err
		}
		var siteCount int64
		if err := tx.Model(&FreeModelDailyUsage{}).Where("model_name = ? AND day = ?", modelName, day).
			Select("COALESCE(SUM(call_count), 0) as c").Row().Scan(&siteCount); err != nil {
			return err
		}
		if userLimit > 0 && userCount > int64(userLimit) {
			allowed, reason = false, "user_daily_limit"
		} else if siteLimit > 0 && siteCount > int64(siteLimit) {
			allowed, reason = false, "site_daily_limit"
		}
		if !allowed {
			if err := freeUsageWhere(tx.Model(&FreeModelDailyUsage{}), userId, modelName, day).
				Update("call_count", gorm.Expr("call_count - 1")).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return false, "", err
	}
	if !allowed {
		common.SysLog("free model daily limit hit: user=" + strconv.Itoa(userId) + " model=" + modelName + " reason=" + reason)
	}
	return allowed, reason, nil
}

func ReleaseFreeModelUsage(userId int, modelName, day string) {
	if modelName == "" || userId == 0 {
		return
	}
	err := freeUsageWhere(DB.Model(&FreeModelDailyUsage{}), userId, modelName, day).
		Update("call_count", gorm.Expr("CASE WHEN call_count > 0 THEN call_count - 1 ELSE 0 END")).Error
	if err != nil {
		common.SysError("release free model usage failed: " + err.Error())
	}
}

func GetFreeModelUsage(userId int, modelName, day string) (int64, int64, error) {
	var userCount, siteCount int64
	if err := freeUsageWhere(DB.Model(&FreeModelDailyUsage{}), userId, modelName, day).
		Select("COALESCE(call_count, 0) as c").Row().Scan(&userCount); err != nil {
		return 0, 0, err
	}
	if err := DB.Model(&FreeModelDailyUsage{}).Where("model_name = ? AND day = ?", modelName, day).
		Select("COALESCE(SUM(call_count), 0) as c").Row().Scan(&siteCount); err != nil {
		return 0, 0, err
	}
	return userCount, siteCount, nil
}

// GetFreeModelUserDayUsage 返回某用户当天所有免费模型合计调用次数。
func GetFreeModelUserDayUsage(userId int, day string) (int64, error) {
	var total int64
	err := DB.Model(&FreeModelDailyUsage{}).Where("user_id = ? AND day = ?", userId, day).
		Select("COALESCE(SUM(call_count), 0) as c").Row().Scan(&total)
	return total, err
}
