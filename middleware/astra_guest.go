package middleware

import (
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/setting/ratio_setting"
)

// Astra对话页（v0.0.126）：/pg/chat/completions 支持游客。
// 游客统一映射到 DB 里的 astra_guest 账号（id=122），只能在 GuestGuard 放行的免费模型上使用。
const (
	astraGuestUserID     = 122
	astraGuestUsername   = "astra_guest"
	astraGuestGroup      = "free"
	astraGuestIPDailyCap = 20
)

var (
	astraGuestLimitMu   sync.Mutex
	astraGuestLimitDay  string
	astraGuestIPCounter = map[string]int{}
)

func astraAbortOpenAI(c *gin.Context, status int, code, message string) {
	c.AbortWithStatusJSON(status, gin.H{
		"error": gin.H{
			"message": message,
			"type":    code,
			"code":    code,
		},
	})
}

// PlaygroundAuth：/pg 对话接口的鉴权。
// 带了 Authorization 就按正常登录校验；什么都没带就按游客处理（GuestGuard 再限制只能用免费模型）。
func PlaygroundAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		if raw, ok := authorizationToken(c.GetHeader("Authorization")); !ok || raw == "" {
			c.Set("username", astraGuestUsername)
			c.Set("role", common.RoleCommonUser)
			c.Set("id", astraGuestUserID)
			c.Set("group", astraGuestGroup)
			c.Set("user_group", astraGuestGroup)
			c.Set("use_access_token", false)
			c.Set("astra_guest", true)
			c.Next()
			return
		}
		authHelper(c, common.RoleCommonUser)
	}
}

// GuestGuard 只拦游客：只允许免费模型（定价为 0），并按 IP 限制每天次数。
func GuestGuard() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !c.GetBool("astra_guest") {
			c.Next()
			return
		}
		var body struct {
			Model string `json:"model"`
		}
		if err := common.UnmarshalBodyReusable(c, &body); err != nil {
			astraAbortOpenAI(c, http.StatusBadRequest, "guest_bad_request", "请求格式不正确")
			return
		}
		ratio, _, _ := ratio_setting.GetModelRatio(body.Model)
		price, _ := ratio_setting.GetModelPrice(body.Model, false)
		if body.Model == "" || ratio > 0 || price > 0 {
			astraAbortOpenAI(c, http.StatusForbidden, "guest_model_forbidden", "游客只能用免费模型；登录后可以解锁全部模型。")
			return
		}
		if !astraAllowGuestIP(c.ClientIP()) {
			astraAbortOpenAI(c, http.StatusTooManyRequests, "guest_daily_limit", "今天的游客免费次数用完了，登录后还能继续免费聊。")
			return
		}
		c.Next()
	}
}

func astraAllowGuestIP(ip string) bool {
	day := time.Now().Format("2006-01-02")
	astraGuestLimitMu.Lock()
	defer astraGuestLimitMu.Unlock()
	if astraGuestLimitDay != day {
		astraGuestLimitDay = day
		astraGuestIPCounter = map[string]int{}
	}
	if astraGuestIPCounter[ip] >= astraGuestIPDailyCap {
		return false
	}
	astraGuestIPCounter[ip]++
	return true
}
