package service

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/badhope/astra/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestRequestMaxRetriesHeader(t *testing.T) {
	defaultBudget := common.RetryTimes
	newCtx := func(value string) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
		if value != "" {
			c.Request.Header.Set(HeaderMaxRetries, value)
		}
		return c
	}
	assert.Equal(t, defaultBudget, RequestMaxRetries(nil))
	assert.Equal(t, defaultBudget, RequestMaxRetries(newCtx("")))
	assert.Equal(t, 0, RequestMaxRetries(newCtx("0")))
	if defaultBudget >= 2 {
		assert.Equal(t, 2, RequestMaxRetries(newCtx("2")))
	}
	assert.Equal(t, 0, RequestMaxRetries(newCtx("-3")))
	assert.Equal(t, defaultBudget, RequestMaxRetries(newCtx("999")))
	assert.Equal(t, defaultBudget, RequestMaxRetries(newCtx("abc")))
}
