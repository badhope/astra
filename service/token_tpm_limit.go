package service

import (
	"net/http"
	"strconv"
	"time"

	"github.com/badhope/astra/model"
	"github.com/badhope/astra/setting/operation_setting"
	"github.com/gin-gonic/gin"
)

const (
	ginKeyTokenTPMLimit     = "astra_token_tpm_limit"
	ginKeyTokenTPMRemaining = "astra_token_tpm_remaining"
	ginKeyTokenTPMReset     = "astra_token_tpm_reset"
)

func tokenTPMUsedLastMinute(tokenId int) int64 {
	if model.LOG_DB == nil || tokenId <= 0 {
		return 0
	}
	var used int64
	_ = model.LOG_DB.Model(&model.Log{}).
		Where("token_id = ? AND type = ? AND created_at >= ?", tokenId, model.LogTypeConsume, time.Now().Unix()-60).
		Select("COALESCE(SUM(prompt_tokens + completion_tokens), 0)").Scan(&used).Error
	return used
}

func setTokenTPMHeaders(c *gin.Context, limit, remaining, reset int64) {
	if limit <= 0 {
		return
	}
	c.Header("x-ratelimit-limit-tokens", strconv.FormatInt(limit, 10))
	c.Header("x-ratelimit-remaining-tokens", strconv.FormatInt(remaining, 10))
	c.Header("x-ratelimit-reset-tokens", strconv.FormatInt(reset, 10))
}

// TokenTPMAdmit 在转发前检查 Token 的近 60 秒 token 用量；超限返回 429 与 x-ratelimit 头。
func TokenTPMAdmit(c *gin.Context) bool {
	limit := operation_setting.TokenTPMWindowLimit
	if limit <= 0 {
		return true
	}
	tokenId := c.GetInt("token_id")
	if tokenId <= 0 {
		return true
	}
	used := tokenTPMUsedLastMinute(tokenId)
	remaining := limit - used
	if remaining < 0 {
		remaining = 0
	}
	reset := int64(60)
	c.Set(ginKeyTokenTPMLimit, limit)
	c.Set(ginKeyTokenTPMRemaining, remaining)
	c.Set(ginKeyTokenTPMReset, reset)
	setTokenTPMHeaders(c, limit, remaining, reset)
	if used >= limit {
		c.Header("Retry-After", "60")
		c.JSON(http.StatusTooManyRequests, gin.H{"error": gin.H{
			"message": "Token 的 TPM 限额已用完，请稍后重试",
			"type":    "rate_limit_error",
			"code":    "token_tpm_exceeded",
		}})
		return false
	}
	return true
}

// TokenTPMWrap 挂载在 TokenAuth 之后：转发前限额检查，响应前补全 x-ratelimit 头。
func TokenTPMWrap(c *gin.Context) {
	if !TokenTPMAdmit(c) {
		c.Abort()
		return
	}
	c.Next()
	if limit, ok := c.Get(ginKeyTokenTPMLimit); ok {
		l, _ := limit.(int64)
		r, _ := c.Get(ginKeyTokenTPMRemaining)
		ru, _ := r.(int64)
		rs, _ := c.Get(ginKeyTokenTPMReset)
		rv, _ := rs.(int64)
		setTokenTPMHeaders(c, l, ru, rv)
	}
}
