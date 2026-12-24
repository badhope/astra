package middleware

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/constant"
	"github.com/badhope/astra/model"
	"github.com/badhope/astra/setting"
	"github.com/badhope/astra/setting/ratio_setting"
)

// 每日免费额度用完后，可用签到/贡献积分继续调用免费模型；1 积分 = 1 次。
const freeModelPointCost = 1.0

// 积分加量同样有每日上限，防止高积分账号无限刷免费模型；默认每天最多再加 100 条。
const freeModelPointMaxExtraPerDay = 100

// FreeModelDailyLimit 给「真正免费」的模型加每日额度：
// 每用户 / 每模型 / 每天 N 次，全站 / 每模型 / 每天 M 次。
// 判定依据是定价本身（模型倍率与按次价格都为 0），与分组无关——
// 这样即使有人把付费模型错配成 0 倍率，也会被这道闸拦住，不会白刷。
func FreeModelDailyLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !setting.FreeModelDailyLimitEnabled {
			c.Next()
			return
		}
		modelName := common.GetContextKeyString(c, constant.ContextKeyOriginalModel)
		if modelName == "" {
			modelName = c.GetString("original_model")
		}
		userId := c.GetInt("id")
		if modelName == "" || userId == 0 {
			c.Next()
			return
		}
		// 管理员（role >= 10）不受免费模型每日额度约束；
		// TokenAuth 不一定把 role 写入 gin.Context，因此直接查用户缓存。
		if userCache, err := model.GetUserCache(userId); err == nil && userCache.Role >= common.RoleAdminUser {
			c.Next()
			return
		}
		ratio, _, _ := ratio_setting.GetModelRatio(modelName)
		price, _ := ratio_setting.GetModelPrice(modelName, false)
		if ratio > 0 || price > 0 {
			c.Next()
			return
		}
		day := model.FreeModelUsageDay(time.Now())
		isGuest := c.GetBool("xj_guest")
		userLimit := setting.FreeModelUserDailyLimit
		pointCharged := false
		if isGuest {
			// 游客共用一个游客账号，不能按账号限次；游客只受 IP 每天上限（GuestGuard）约束
			userLimit = 0
		} else if setting.FreeModelUserTotalDailyLimit > 0 {
			if total, terr := model.GetFreeModelUserDayUsage(userId, day); terr == nil && total >= int64(setting.FreeModelUserTotalDailyLimit) {
				if total >= int64(setting.FreeModelUserTotalDailyLimit+freeModelPointMaxExtraPerDay) {
					msg := "今天的免费额度与积分加量上限已用完（每天最多 " + strconv.Itoa(setting.FreeModelUserTotalDailyLimit+freeModelPointMaxExtraPerDay) + " 条），明天再来；付费模型不受影响。"
					c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
						"error": gin.H{
							"message": msg,
							"type":    "user_daily_limit",
							"code":    "user_daily_limit",
						},
					})
					return
				}
				paid, pts, cerr := model.ConsumeFreeModelPoints(userId, freeModelPointCost)
				if cerr != nil {
					common.SysError("free model point consume failed: " + cerr.Error())
				}
				if !paid {
					msg := "今天的免费对话额度已用完（每人每天 " + strconv.Itoa(setting.FreeModelUserTotalDailyLimit) + " 条）。可用积分继续调用免费模型：" +
						strconv.FormatFloat(freeModelPointCost, 'f', 0, 64) + " 积分/次，当前积分 " +
						strconv.FormatFloat(pts, 'f', 1, 64) + "；每日签到可领积分。付费模型不受影响。"
					c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
						"error": gin.H{
							"message": msg,
							"type":    "user_daily_limit",
							"code":    "user_daily_limit",
						},
					})
					return
				}
				pointCharged = true
			}
		}
		allowed, reason, err := model.ReserveFreeModelUsage(userId, modelName, day, userLimit, setting.FreeModelSiteDailyLimit)
		if err != nil {
			common.SysError("free model quota check failed: " + err.Error())
			c.Next()
			if pointCharged && c.Writer.Status() >= http.StatusBadRequest {
				model.RefundFreeModelPoints(userId, freeModelPointCost)
			}
			return
		}
		if !allowed {
			if pointCharged {
				model.RefundFreeModelPoints(userId, freeModelPointCost)
			}
			msg := "该模型今日个人免费额度已用完，换个免费模型或明天再试；付费模型不受此限制。"
			if reason == "site_daily_limit" {
				msg = "该免费模型今日全站额度已用完，换其他免费模型或明天再试。"
			}
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"error": gin.H{
					"message": msg,
					"type":    reason,
					"code":    reason,
				},
			})
			return
		}
		c.Next()
		// 请求失败不计次，把刚占用的额度和预扣积分还回去
		if c.Writer.Status() >= http.StatusBadRequest {
			if pointCharged {
				model.RefundFreeModelPoints(userId, freeModelPointCost)
			}
			model.ReleaseFreeModelUsage(userId, modelName, day)
		}
	}
}
