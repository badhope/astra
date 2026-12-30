package service

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func newPromptCacheTestContext(body string) *gin.Context {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	return c
}

func TestPromptCacheAffinityFallbackRouting(t *testing.T) {
	ClearChannelAffinityCacheAll()
	t.Cleanup(func() { ClearChannelAffinityCacheAll() })
	model.ResetPromptCacheSupportCacheForTest()
	previous := modelSupportsPromptCacheFunc
	modelSupportsPromptCacheFunc = func(name string) bool { return name == "gpt-cache" }
	t.Cleanup(func() { modelSupportsPromptCacheFunc = previous })

	body := `{"model":"gpt-cache","messages":[{"role":"system","content":"You are a long stable system prompt for cache prefix testing."},{"role":"user","content":"hello"}]}`
	first := newPromptCacheTestContext(body)
	channelID, found := GetPreferredChannelByAffinity(first, "gpt-cache", "default")
	assert.False(t, found)
	assert.Zero(t, channelID)
	assert.NotEmpty(t, getChannelAffinityPromptKey(first), "cache-capable model registers prompt prefix key")

	// 成功后记录渠道绑定；同一前缀的后续请求应粘到该渠道。
	RecordChannelAffinity(first, 55)
	second := newPromptCacheTestContext(body)
	channelID, found = GetPreferredChannelByAffinity(second, "gpt-cache", "default")
	assert.True(t, found)
	assert.Equal(t, 55, channelID)

	// 不同前缀不命中。
	other := newPromptCacheTestContext(`{"model":"gpt-cache","messages":[{"role":"system","content":"another completely different prompt"}]}`)
	_, found = GetPreferredChannelByAffinity(other, "gpt-cache", "default")
	assert.False(t, found)

	// 非缓存模型不启用自动前缀亲和。
	nonCache := newPromptCacheTestContext(body)
	_, found = GetPreferredChannelByAffinity(nonCache, "gpt-no-cache", "default")
	assert.False(t, found)
	assert.Empty(t, getChannelAffinityPromptKey(nonCache))
}
