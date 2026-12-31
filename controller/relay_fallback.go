package controller

import (
	"errors"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/constant"
	"github.com/badhope/astra/relay"
	relaycommon "github.com/badhope/astra/relay/common"
	"github.com/badhope/astra/relaykit/types"
	"github.com/badhope/astra/service"
	hosttypes "github.com/badhope/astra/types"
	"github.com/gin-gonic/gin"
)

// astraFallbackCanSwitch is the final guard before switching to the next model
// in the request fallback chain: never after bytes reached the client, never
// after the caller cancelled, and never for billing/request-shape failures or
// caller-pinned sessions.
func astraFallbackCanSwitch(c *gin.Context, relayFormat types.RelayFormat, lastReason string, apiErr *types.NewAPIError, onAny bool) bool {
	if c == nil || apiErr == nil || relayFormat == types.RelayFormatOpenAIRealtime {
		return false
	}
	if c.Request != nil && c.Request.Context() != nil && c.Request.Context().Err() != nil {
		return false
	}
	if c.Writer != nil && c.Writer.Written() {
		return false
	}
	switch lastReason {
	case "pinned_channel", "strict_session", "billing_error", "body_error":
		return false
	}
	if onAny {
		return true
	}
	return service.FallbackEligibleError(apiErr)
}

// astraSwitchRelayModelForFallback moves the relay to the next model in the
// chain. It refunds the previous model's pre-consumed quota, resets pricing
// and channel state, rewrites the parsed request model, and re-runs
// PrepareRequestBilling so pre-consume and final settlement both use the
// model that actually serves the response.
func astraSwitchRelayModelForFallback(c *gin.Context, info *relaycommon.RelayInfo, next string) *types.NewAPIError {
	if c == nil || info == nil || next == "" {
		return types.NewErrorWithStatusCode(errors.New("invalid fallback target"), types.ErrorCodeInvalidRequest, 400, types.ErrOptionWithSkipRetry())
	}
	if info.Billing != nil {
		info.Billing.Refund(c)
		info.Billing = nil
	}
	astraResetRelayInfoForFallback(info, next)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, next)
	c.Header(service.HeaderFallbackUsed, next)
	c.Set("use_channel", []string{})
	c.Set("astra_force_select_channel", true)
	return relay.PrepareRequestBilling(c, info)
}

// astraResetRelayInfoForFallback clears all per-model pricing and channel state
// before the next model is priced and attempted.
func astraResetRelayInfoForFallback(info *relaycommon.RelayInfo, next string) {
	info.OriginModelName = next
	info.BillingModelName = ""
	info.PriceData = hosttypes.PriceData{}
	info.TieredBillingSnapshot = nil
	info.BillingRequestInput = nil
	info.BillingImageCount = nil
	info.ImageRequestCount = 0
	info.ImageQuotaBeforeGroup = 0
	info.FinalPreConsumedQuota = 0
	info.QuotaClamp = nil
	info.SubscriptionId = 0
	info.SubscriptionPostDelta = 0
	info.StreamStatus = nil
	info.PerformanceBusinessRejection = false
	info.PerformanceOutputTokens = 0
	if info.Request != nil {
		info.Request.SetModelName(next)
	}
}
