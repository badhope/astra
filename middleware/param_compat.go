package middleware

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// neutralParamKeys 是上游渠道普遍不支持、但客户端默认会带的参数。
// 仅当取值为"等于不传"的默认值时剔除，保证真实显式传参不受影响。
var neutralParamKeys = []string{
	"frequency_penalty",
	"presence_penalty",
	"logprobs",
	"top_logprobs",
	"stop",
	"stop_sequences",
}

func isNeutralValue(key string, v any) bool {
	switch key {
	case "frequency_penalty", "presence_penalty", "top_logprobs":
		switch n := v.(type) {
		case float64:
			return n == 0
		case int:
			return n == 0
		}
		return false
	case "logprobs":
		if b, ok := v.(bool); ok {
			return !b
		}
		return false
	case "stop", "stop_sequences":
		switch s := v.(type) {
		case nil:
			return true
		case string:
			return s == ""
		case []any:
			return len(s) == 0
		}
		return false
	}
	return false
}

// paramCompatMaxBodyBytes 限制兼容层最多缓冲的 JSON 请求体大小；超限或非 JSON（如音频 multipart）直接透传，
// 避免把大请求整体读入内存。
const paramCompatMaxBodyBytes = 1 << 20

// ParamCompatGuard 在服务端剔除上游不支持的"默认空参数"，替代前端改写请求体的做法。
// 只处理 JSON 请求体，解析失败或非对象时原样透传。
func ParamCompatGuard() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method != http.MethodPost || c.Request.Body == nil {
			c.Next()
			return
		}
		contentType := strings.ToLower(c.GetHeader("Content-Type"))
		if contentType != "" && !strings.Contains(contentType, "json") {
			c.Next()
			return
		}
		originalBody := c.Request.Body
		body, err := io.ReadAll(io.LimitReader(originalBody, paramCompatMaxBodyBytes+1))
		if err != nil {
			c.Request.Body = restorePrefixedBody(body, originalBody)
			c.Next()
			return
		}
		if len(body) > paramCompatMaxBodyBytes {
			c.Request.Body = restorePrefixedBody(body, originalBody)
			c.Next()
			return
		}
		_ = originalBody.Close()
		c.Request.Body = io.NopCloser(bytes.NewReader(body))

		var payload map[string]any
		if err := json.Unmarshal(body, &payload); err != nil || payload == nil {
			c.Next()
			return
		}
		changed := false
		for _, key := range neutralParamKeys {
			if v, ok := payload[key]; ok && isNeutralValue(key, v) {
				delete(payload, key)
				changed = true
			}
		}
		if !changed {
			c.Next()
			return
		}
		newBody, err := json.Marshal(payload)
		if err != nil {
			c.Next()
			return
		}
		c.Request.Body = io.NopCloser(bytes.NewReader(newBody))
		c.Request.ContentLength = int64(len(newBody))
		c.Request.Header.Set("Content-Length", strconv.Itoa(len(newBody)))
		c.Next()
	}
}

// restorePrefixedBody 把已读出的前缀拼回原请求体，并保留原 Body 的 Close。
func restorePrefixedBody(prefix []byte, original io.ReadCloser) io.ReadCloser {
	return struct {
		io.Reader
		io.Closer
	}{
		Reader: io.MultiReader(bytes.NewReader(prefix), original),
		Closer: original,
	}
}
