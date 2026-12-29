package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/relaykit/types"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func openAIErr(status int, errType, message, code string) *types.NewAPIError {
	var codeValue any
	if code != "" {
		codeValue = code
	}
	return types.WithOpenAIError(types.OpenAIError{Type: errType, Message: message, Code: codeValue}, status)
}

func TestClassifyFailure(t *testing.T) {
	cancelledErr := types.NewError(context.Canceled, types.ErrorCodeBadResponseStatusCode)
	deadlineErr := types.NewError(context.DeadlineExceeded, types.ErrorCodeBadResponseStatusCode)
	for _, tc := range []struct {
		name string
		err  *types.NewAPIError
		want FailureClass
	}{
		{name: "nil", err: nil, want: ""},
		{name: "openai invalid key", err: openAIErr(http.StatusUnauthorized, "invalid_request_error", "Incorrect API key provided", "invalid_api_key"), want: FailureClassCredential},
		{name: "gemini invalid key under 400", err: openAIErr(http.StatusBadRequest, "INVALID_ARGUMENT", "API key not valid. Please pass a valid API key.", ""), want: FailureClassCredential},
		{name: "anthropic low balance 400", err: openAIErr(http.StatusBadRequest, "invalid_request_error", "Your credit balance is too low", ""), want: FailureClassQuota},
		{name: "openai quota type 429", err: openAIErr(http.StatusTooManyRequests, "insufficient_quota", "quota reached", "insufficient_quota"), want: FailureClassQuota},
		{name: "openai quota wording 429", err: openAIErr(http.StatusTooManyRequests, "insufficient_quota", "You exceeded your current quota, please check your plan", ""), want: FailureClassQuota},
		{name: "payment required", err: types.NewOpenAIError(errors.New("payment required"), types.ErrorCodeBadResponseStatusCode, http.StatusPaymentRequired), want: FailureClassQuota},
		{name: "chinese balance low", err: types.NewOpenAIError(errors.New("账户余额不足，请充值"), types.ErrorCodeBadResponseStatusCode, http.StatusBadRequest), want: FailureClassQuota},
		{name: "rate limit 429", err: openAIErr(http.StatusTooManyRequests, "rate_limit_error", "Rate limit reached for requests", ""), want: FailureClassRateLimit},
		{name: "chinese rate limit", err: types.NewOpenAIError(errors.New("请求过于频繁，请稍后再试"), types.ErrorCodeBadResponseStatusCode, http.StatusTooManyRequests), want: FailureClassRateLimit},
		{name: "transient 500", err: types.NewOpenAIError(errors.New("internal error"), types.ErrorCodeBadResponseStatusCode, http.StatusInternalServerError), want: FailureClassTransient},
		{name: "transient 529", err: types.WithClaudeError(types.ClaudeError{Type: "overloaded_error", Message: "overloaded"}, 529), want: FailureClassTransient},
		{name: "5xx stays transient despite body", err: openAIErr(http.StatusInternalServerError, "invalid_request_error", "Your credit balance is too low", "insufficient_quota"), want: FailureClassTransient},
		{name: "region blocked code", err: openAIErr(http.StatusForbidden, "", "unsupported", "unsupported_country_region_territory"), want: FailureClassRegionBlocked},
		{name: "region blocked wording", err: openAIErr(http.StatusForbidden, "", "Region not supported in your country", ""), want: FailureClassRegionBlocked},
		{name: "other 403 credential", err: openAIErr(http.StatusForbidden, "", "Permission denied", ""), want: FailureClassCredential},
		{name: "model not found code", err: openAIErr(http.StatusNotFound, "", "The model does not exist", "model_not_found"), want: FailureClassModelAccess},
		{name: "model not found chinese", err: types.NewOpenAIError(errors.New("模型不存在或暂时不可用"), types.ErrorCodeBadResponseStatusCode, http.StatusBadRequest), want: FailureClassModelAccess},
		{name: "upstream no available channel", err: types.NewOpenAIError(errors.New("当前分组 default 下对于模型 gpt-x 无可用渠道"), types.ErrorCodeBadResponseStatusCode, http.StatusServiceUnavailable), want: FailureClassTransient},
		{name: "upstream no channel 404", err: types.NewOpenAIError(errors.New("当前分组 default 下对于模型 gpt-x 无可用渠道"), types.ErrorCodeBadResponseStatusCode, http.StatusNotFound), want: FailureClassModelAccess},
		{name: "model gone 410", err: types.NewOpenAIError(errors.New("deployment removed"), types.ErrorCodeBadResponseStatusCode, http.StatusGone), want: FailureClassModelGone},
		{name: "model gone wording", err: types.NewOpenAIError(errors.New("该模型已下线"), types.ErrorCodeBadResponseStatusCode, http.StatusBadRequest), want: FailureClassModelGone},
		{name: "model gone code", err: openAIErr(http.StatusBadRequest, "", "model is not available", "model_decommissioned"), want: FailureClassModelGone},
		{name: "caller fault 422", err: openAIErr(http.StatusUnprocessableEntity, "invalid_request_error", "max_tokens is too large", ""), want: FailureClassCallerFault},
		{name: "caller fault 400 generic", err: openAIErr(http.StatusBadRequest, "bad_response_status_code", "upstream", "bad_response_status_code"), want: FailureClassCallerFault},
		{name: "caller fault 404 param", err: types.WithOpenAIError(types.OpenAIError{Type: "invalid_request_error", Message: "file not found", Param: "file_id", Code: "previous_response_not_found"}, http.StatusNotFound), want: FailureClassCallerFault},
		{name: "unknown 404 endpoint", err: openAIErr(http.StatusNotFound, "", "not found", ""), want: FailureClassUnknown},
		{name: "timeout 408", err: types.NewOpenAIError(errors.New("request timeout"), types.ErrorCodeBadResponseStatusCode, http.StatusRequestTimeout), want: FailureClassTimeout},
		{name: "timeout context", err: deadlineErr, want: FailureClassTimeout},
		{name: "cancelled context", err: cancelledErr, want: FailureClassCancelled},
		{name: "claude authentication", err: types.WithClaudeError(types.ClaudeError{Type: "authentication_error", Message: "invalid x-api-key"}, http.StatusUnauthorized), want: FailureClassCredential},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, ClassifyFailure(tc.err))
		})
	}
}

func TestFailureClassSemantics(t *testing.T) {
	assert.True(t, FailureClassRateLimit.IsPerKey())
	assert.False(t, FailureClassRateLimit.IsPermanentPerKey())
	assert.True(t, FailureClassCredential.IsPermanentPerKey())
	assert.True(t, FailureClassQuota.CoversAllModels())
	assert.False(t, FailureClassModelAccess.CoversAllModels())
	assert.True(t, FailureClassTransient.Retryable())
	assert.False(t, FailureClassCallerFault.Retryable())
	assert.False(t, FailureClassUnknown.Retryable())
	assert.Equal(t, "billing_error", FailureClassQuota.FailReason())
	assert.Equal(t, "authentication_error", FailureClassCredential.FailReason())
	assert.Equal(t, "", FailureClassCallerFault.FailReason())
}

func TestDecideRelayRetryUsesFailureClass(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  *types.NewAPIError
		want PolicyDecision
	}{
		{
			name: "quota hidden under 400 rotates",
			err:  types.NewOpenAIError(errors.New("Your credit balance is too low"), types.ErrorCodeBadResponseBody, http.StatusBadRequest),
			want: PolicyDecision{Action: "retry", Reason: "quota_retry", Source: "failure_class", FailureClass: FailureClassQuota},
		},
		{
			name: "credential hidden under 400 rotates",
			err:  openAIErr(http.StatusBadRequest, "INVALID_ARGUMENT", "API key not valid", ""),
			want: PolicyDecision{Action: "retry", Reason: "credential_retry", Source: "failure_class", FailureClass: FailureClassCredential},
		},
		{
			name: "model access rotates",
			err:  openAIErr(http.StatusNotFound, "", "model not found", "model_not_found"),
			want: PolicyDecision{Action: "retry", Reason: "model_access_retry", Source: "failure_class", FailureClass: FailureClassModelAccess},
		},
		{
			name: "model gone rotates",
			err:  types.NewOpenAIError(errors.New("该模型已下线"), types.ErrorCodeBadResponseStatusCode, http.StatusBadRequest),
			want: PolicyDecision{Action: "retry", Reason: "model_gone_retry", Source: "failure_class", FailureClass: FailureClassModelGone},
		},
		{
			name: "region blocked rotates",
			err:  openAIErr(http.StatusForbidden, "", "Region not supported in your country", ""),
			want: PolicyDecision{Action: "retry", Reason: "region_blocked_retry", Source: "failure_class", FailureClass: FailureClassRegionBlocked},
		},
		{
			name: "quota wording under 429 is quota not rate limit",
			err:  openAIErr(http.StatusTooManyRequests, "insufficient_quota", "You exceeded your current quota", ""),
			want: PolicyDecision{Action: "retry", Reason: "quota_retry", Source: "failure_class", FailureClass: FailureClassQuota},
		},
		{
			name: "422 caller fault stops",
			err:  openAIErr(http.StatusUnprocessableEntity, "invalid_request_error", "max_tokens too large", ""),
			want: PolicyDecision{Action: "stop", Reason: "caller_fault_stop", Source: "failure_class", FailureClass: FailureClassCallerFault},
		},
		{
			name: "408 timeout stops",
			err:  types.NewOpenAIError(errors.New("request timeout"), types.ErrorCodeBadResponseStatusCode, http.StatusRequestTimeout),
			want: PolicyDecision{Action: "stop", Reason: "timeout_stop", Source: "failure_class", FailureClass: FailureClassTimeout},
		},
		{
			name: "cancelled stops",
			err:  types.NewError(context.Canceled, types.ErrorCodeBadResponseStatusCode),
			want: PolicyDecision{Action: "stop", Reason: "cancelled_stop", Source: "failure_class", FailureClass: FailureClassCancelled},
		},
		{
			name: "504 always skip still wins",
			err:  types.NewOpenAIError(errors.New("gateway timeout"), types.ErrorCodeBadResponseStatusCode, http.StatusGatewayTimeout),
			want: PolicyDecision{Action: "stop", Reason: "system_retry_exclusion", Source: "system"},
		},
		{
			name: "bad response body stays excluded when transient",
			err:  types.NewError(errors.New("Your credit balance is too low"), types.ErrorCodeBadResponseBody),
			want: PolicyDecision{Action: "stop", Reason: "system_retry_exclusion", Source: "system"},
		},
		{
			name: "unknown status falls back to configured ranges",
			err:  openAIErr(http.StatusNotFound, "", "not found", ""),
			want: PolicyDecision{Action: "retry", Reason: "retry_status_matched", Source: "global"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			decision := DecideRelayRetry(c, tc.err, 1)
			assert.Equal(t, tc.want, decision)
			assert.Equal(t, tc.want.Action == "retry", ShouldRetryRelayError(c, tc.err, 1))
		})
	}
}

func TestRecordPolicyFailureStampsFailureClass(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	err := openAIErr(http.StatusUnauthorized, "invalid_request_error", "Incorrect API key provided", "invalid_api_key")
	decision := DecideRelayRetry(c, err, 2)
	RecordPolicyFailure(c, 7, err, decision)
	events := RequestPolicy(c).Events()
	require.Len(t, events, 2)
	assert.Equal(t, "credential", events[0].FailureClass)
	assert.Equal(t, PolicyDecision{Action: "failure", Reason: "upstream_failure", Source: "upstream"}, events[0].Decision)
	assert.Equal(t, FailureClassCredential, events[1].Decision.FailureClass)
}

func TestShouldDisableChannelSkipsCallerFaultKeywords(t *testing.T) {
	previous := common.AutomaticDisableChannelEnabled
	common.AutomaticDisableChannelEnabled = true
	t.Cleanup(func() { common.AutomaticDisableChannelEnabled = previous })

	// 文案命中停用关键词，但实际是调用方请求被拒（400 + 内容拦截），不能停用渠道。
	callerFault := types.NewOpenAIError(errors.New("Operation not allowed by content policy"), types.ErrorCodeBadResponseStatusCode, http.StatusBadRequest)
	assert.False(t, ShouldDisableChannel(callerFault))

	// 余额耗尽仍然按渠道账号问题处理。
	quota := types.NewOpenAIError(errors.New("You exceeded your current quota"), types.ErrorCodeBadResponseStatusCode, http.StatusTooManyRequests)
	assert.True(t, ShouldDisableChannel(quota))
}

func TestFailedKeyIndexesPerRequest(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	assert.Nil(t, FailedKeyIndexes(c, 7))
	MarkFailedKey(c, 7, 2)
	MarkFailedKey(c, 7, 5)
	MarkFailedKey(c, 8, 1)
	assert.Equal(t, map[int]bool{2: true, 5: true}, FailedKeyIndexes(c, 7))
	assert.Equal(t, map[int]bool{1: true}, FailedKeyIndexes(c, 8))
	other, _ := gin.CreateTestContext(httptest.NewRecorder())
	assert.Nil(t, FailedKeyIndexes(other, 7), "exclusions stay within one request")
}
