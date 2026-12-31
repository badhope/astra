package controller

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	relaycommon "github.com/badhope/astra/relay/common"
	"github.com/badhope/astra/relaykit/dto"
	"github.com/badhope/astra/relaykit/types"
	"github.com/badhope/astra/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAstraFallbackCanSwitchGuards(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	upstream := types.NewError(errors.New("bad gateway"), types.ErrorCodeBadResponseStatusCode, types.ErrOptionWithStatusCode(502))
	assert.True(t, astraFallbackCanSwitch(c, types.RelayFormatOpenAI, "provider_error_retry", upstream, false))
	assert.True(t, astraFallbackCanSwitch(c, types.RelayFormatOpenAI, "attempt_budget_exhausted", upstream, false))
	// A 400 caller fault stays on the primary model unless "on: any" was requested.
	caller := types.NewError(errors.New("bad input"), types.ErrorCodeInvalidRequest, types.ErrOptionWithStatusCode(400))
	assert.False(t, astraFallbackCanSwitch(c, types.RelayFormatOpenAI, "non_retryable_error", caller, false))
	assert.True(t, astraFallbackCanSwitch(c, types.RelayFormatOpenAI, "non_retryable_error", caller, true))
	// Billing/body errors and pinned sessions never switch models.
	assert.False(t, astraFallbackCanSwitch(c, types.RelayFormatOpenAI, "billing_error", upstream, true))
	assert.False(t, astraFallbackCanSwitch(c, types.RelayFormatOpenAI, "body_error", upstream, true))
	assert.False(t, astraFallbackCanSwitch(c, types.RelayFormatOpenAI, "pinned_channel", upstream, true))
	assert.False(t, astraFallbackCanSwitch(c, types.RelayFormatOpenAI, "strict_session", upstream, true))
	assert.False(t, astraFallbackCanSwitch(c, types.RelayFormatOpenAIRealtime, "retry", upstream, true))
	// Once response bytes were written the next model must not append a second response.
	c.Writer.WriteHeaderNow()
	_, _ = c.Writer.Write([]byte("partial"))
	assert.False(t, astraFallbackCanSwitch(c, types.RelayFormatOpenAI, "retry", upstream, true))
}

func TestAstraResetRelayInfoForFallback(t *testing.T) {
	req := &dto.GeneralOpenAIRequest{Model: "primary"}
	ri := newRelayInfoForFallbackTest(req)
	ri.BillingModelName = "primary-billing"
	ri.PriceData.FreeModel = true
	ri.FinalPreConsumedQuota = 123
	ri.SubscriptionId = 7
	ri.SubscriptionPostDelta = 9
	ri.ImageRequestCount = 2
	ri.QuotaClamp = nil
	ri.OriginModelName = "primary"
	ri.RetryIndex = 2
	ri.LastError = types.NewError(errors.New("old"), types.ErrorCodeBadResponseStatusCode, types.ErrOptionWithStatusCode(500))

	astraResetRelayInfoForFallback(ri, "fallback-model")

	require.Equal(t, "fallback-model", ri.OriginModelName)
	assert.Equal(t, "fallback-model", req.Model)
	assert.Empty(t, ri.BillingModelName)
	assert.False(t, ri.PriceData.FreeModel)
	assert.Zero(t, ri.FinalPreConsumedQuota)
	assert.Zero(t, ri.SubscriptionId)
	assert.Zero(t, ri.SubscriptionPostDelta)
	assert.Zero(t, ri.ImageRequestCount)
	assert.NotNil(t, ri.Request)
	// Fallback parsing is wired to the request header.
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	c.Request.Header.Set(service.HeaderFallbackModels, "fallback-model, fallback-model, third")
	assert.Equal(t, []string{"primary", "fallback-model", "third"}, service.FallbackChainFromRequest(c, "primary"))
}

func newRelayInfoForFallbackTest(req *dto.GeneralOpenAIRequest) *relaycommon.RelayInfo {
	return &relaycommon.RelayInfo{Request: req}
}
