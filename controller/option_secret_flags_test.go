package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/badhope/astra/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetOptionsReturnsOnlySecretConfiguredFlags(t *testing.T) {
	keys := []string{"SMTPToken", "EpayKey", "GitHubClientSecret", "TurnstileSecretKey", "ResendApiKey", "oidc.client_secret", "discord.client_secret", "payment_setting.epay_merchant_private_key"}
	common.OptionMapRWMutex.Lock()
	if common.OptionMap == nil {
		common.OptionMap = make(map[string]string)
	}
	previous := make(map[string]string, len(keys))
	for _, key := range keys {
		previous[key] = common.OptionMap[key]
		common.OptionMap[key] = "secret-value-" + key
	}
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		for _, key := range keys {
			common.OptionMap[key] = previous[key]
		}
		common.OptionMapRWMutex.Unlock()
	})

	response := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(response)
	context.Request = httptest.NewRequest(http.MethodGet, "/api/option/", nil)
	GetOptions(context)
	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	for _, key := range keys {
		assert.NotContains(t, body, "secret-value-"+key)
		assert.NotContains(t, body, `"key":"`+key+`"`)
	}
	for _, flag := range []string{"SMTPTokenConfigured", "EpayKeyConfigured", "GitHubClientSecretConfigured", "TurnstileSecretKeyConfigured", "ResendKeyConfigured", "oidc.client_secret_configured", "discord.client_secret_configured", "payment_setting.epay_merchant_private_key_configured"} {
		assert.Contains(t, body, `"key":"`+flag+`","value":"true"`)
	}
}
