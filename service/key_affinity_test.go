package service

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestKeyAffinitySessionKeySources(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	c.Request.Header.Set("X-Session-Id", "abc-123")
	assert.Equal(t, "hdr:x-session-id:abc-123|gpt-x", KeyAffinitySessionKey(c, "gpt-x"))

	c2, _ := gin.CreateTestContext(httptest.NewRecorder())
	c2.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	c2.Set("conversation_id", "conv-9")
	assert.Equal(t, "ctx:conversation_id:conv-9|gpt-x", KeyAffinitySessionKey(c2, "gpt-x"))

	c3, _ := gin.CreateTestContext(httptest.NewRecorder())
	c3.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	c3.Set("token_id", 42)
	assert.Equal(t, "token:42|gpt-x", KeyAffinitySessionKey(c3, "gpt-x"))

	c4, _ := gin.CreateTestContext(httptest.NewRecorder())
	c4.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	c4.Set("id", 7)
	assert.Equal(t, "user:7|gpt-x", KeyAffinitySessionKey(c4, "gpt-x"))

	anonymous, _ := gin.CreateTestContext(httptest.NewRecorder())
	anonymous.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	assert.Equal(t, "", KeyAffinitySessionKey(anonymous, "gpt-x"))
}
