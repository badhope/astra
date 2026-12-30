package service

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

var keyAffinityHeaders = []string{
	"X-Session-Id",
	"Session-Id",
	"X-Conversation-Id",
	"X-Thread-Id",
	"Conversation-Id",
	"X-Astra-Session-Id",
}

// KeyAffinitySessionKey 返回多 Key 渠道内做 key 级会话粘性用的会话标识。
// 取值优先级：已命中的渠道亲和规则值 → 请求会话类 Header → 上下文 conversation/session id
// → token id / user id 指纹；再拼接模型名。没有会话标识时返回空串（保持原有随机/轮询）。
func KeyAffinitySessionKey(c *gin.Context, modelName string) string {
	if c == nil {
		return ""
	}
	value := ""
	if meta, ok := getChannelAffinityMeta(c); ok && meta.CacheKey != "" {
		value = "aff:" + meta.CacheKey
	}
	if value == "" && c.Request != nil {
		for _, header := range keyAffinityHeaders {
			if v := strings.TrimSpace(c.Request.Header.Get(header)); v != "" {
				value = "hdr:" + strings.ToLower(header) + ":" + v
				break
			}
		}
	}
	if value == "" {
		for _, key := range []string{"conversation_id", "session_id"} {
			if v := strings.TrimSpace(c.GetString(key)); v != "" {
				value = "ctx:" + key + ":" + v
				break
			}
		}
	}
	if value == "" {
		if tokenID := c.GetInt("token_id"); tokenID > 0 {
			value = "token:" + strconv.Itoa(tokenID)
		} else if userID := c.GetInt("id"); userID > 0 {
			value = "user:" + strconv.Itoa(userID)
		}
	}
	if value == "" {
		return ""
	}
	if modelName != "" {
		return value + "|" + modelName
	}
	return value
}
