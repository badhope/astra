package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/badhope/astra/relaykit/types"
)

// FailureClass 说明一次上游失败对“这把 key / 这条路”意味着什么，重试决策据此判断：
// 同路重试、换渠道换 key，还是直接停止。参考 bifrost 的失败分类思路，按 Astra 的
// NewAPIError 结构与国内上游常见报错文案重写。
//
// 它和 ErrorType 不同：ErrorType 只做日志归因，FailureClass 直接驱动重试与停用策略。
// 纯状态码只决定它本来就能决定的事实（401/402/403/429、5xx 临时错误），其余类别
// 依赖上游返回的 code / type / 文案；识别不了的归为 unknown，交回原有状态码配置兜底。
type FailureClass string

const (
	// FailureClassCredential：key 本身被拒绝（失效、格式错、账号被封）。换 key 或换渠道。
	FailureClassCredential FailureClass = "credential"
	// FailureClassModelAccess：这把 key / 这个上游拿不到该模型（无权限、无此部署）。换 key/渠道。
	FailureClassModelAccess FailureClass = "model_access"
	// FailureClassQuota：账号余额或配额耗尽，等多久都没用。换 key/渠道。
	FailureClassQuota FailureClass = "quota"
	// FailureClassModelGone：上游已下线该模型。换渠道可能还有别的上游。
	FailureClassModelGone FailureClass = "model_gone"
	// FailureClassRegionBlocked：上游按地区封锁（可能绑 key 所属项目或账号）。换 key/渠道。
	FailureClassRegionBlocked FailureClass = "region_blocked"
	// FailureClassRateLimit：key 或模型当前被限流，稍后可能恢复。换 key/渠道。
	FailureClassRateLimit FailureClass = "rate_limit"
	// FailureClassCallerFault：请求本身不合法（参数错、过长、内容拦截、文件不存在）。不重试。
	FailureClassCallerFault FailureClass = "caller_fault"
	// FailureClassTransient：上游临时故障，与 key 和请求无关。可重试。
	FailureClassTransient FailureClass = "transient"
	// FailureClassUnknown：没有任何可识别信号，交回原有状态码配置。
	FailureClassUnknown FailureClass = "unknown"
	// FailureClassTimeout：上游超时或请求截止时间到了。不重试。
	FailureClassTimeout FailureClass = "timeout"
	// FailureClassCancelled：调用方主动取消。不重试。
	FailureClassCancelled FailureClass = "cancelled"
)

// IsPerKey 表示失败绑定在这次尝试所用的 key/渠道上，重试应换一把 key 或换渠道。
func (c FailureClass) IsPerKey() bool {
	return c == FailureClassRateLimit || c.IsPermanentPerKey()
}

// IsPermanentPerKey 表示这次失败对本次请求是永久的，等待没有意义，换 key/渠道。
func (c FailureClass) IsPermanentPerKey() bool {
	switch c {
	case FailureClassCredential, FailureClassModelAccess, FailureClassQuota, FailureClassModelGone, FailureClassRegionBlocked:
		return true
	}
	return false
}

// CoversAllModels 表示失败覆盖整把 key 的所有模型（key 被拒、账号欠费/超支），
// 而不是只针对当前模型（模型无权限、模型下线、限流）。
func (c FailureClass) CoversAllModels() bool {
	return c == FailureClassCredential || c == FailureClassQuota
}

// FailReason 返回写进尝试轨迹的失败标签；空字符串表示沿用上游自己的错误类型。
func (c FailureClass) FailReason() string {
	switch c {
	case FailureClassCredential:
		return "authentication_error"
	case FailureClassQuota:
		return "billing_error"
	case FailureClassRateLimit:
		return "rate_limit_error"
	case FailureClassModelAccess:
		return "model_access_error"
	case FailureClassModelGone:
		return "model_retired_error"
	case FailureClassRegionBlocked:
		return "region_blocked_error"
	}
	return ""
}

// Retryable 表示该失败属于上游/账号侧问题，值得换渠道或换 key 再试。
func (c FailureClass) Retryable() bool {
	switch c {
	case FailureClassCredential, FailureClassModelAccess, FailureClassQuota, FailureClassModelGone,
		FailureClassRegionBlocked, FailureClassRateLimit, FailureClassTransient:
		return true
	}
	return false
}

var (
	transientStatusCodes = []int{500, 502, 503, 504, 529}

	rateLimitPatterns = []string{
		"rate limit",
		"rate_limit",
		"ratelimit",
		"too many requests",
		"quota exceeded",
		"quota_exceeded",
		"request limit",
		"throttled",
		"throttling",
		"rate exceeded",
		"requests per",
		"rpm exceeded",
		"tpm exceeded",
		"tokens per minute",
		"requests per minute",
		"requests per second",
		"api rate limit",
		"usage limit",
		"concurrent requests limit",
		"burst_rate",
		"rate increased",
		// 国内上游常见文案
		"请求过于频繁",
		"请求频率",
		"频率限制",
		"触发限流",
		"限流",
		"超出速率限制",
		"速率限制",
	}

	quotaMarkers = []string{
		"credit balance",
		"spend limit",
		"api usage limits",
		"prepayment credits",
		"credits are depleted",
		"spending cap",
		"requires billing to be enabled",
		"key limit exceeded",
		"account is not active",
		"you exceeded your current quota",
		"exceeded your current quota",
		"insufficient balance",
		"insufficient credit",
		"out of credits",
		"payment required",
		"billing hard limit",
		// 国内上游常见文案
		"余额不足",
		"余额已用尽",
		"账户余额",
		"可用余额",
		"额度不足",
		"额度已用尽",
		"欠费",
		"费用不足",
		"请充值",
	}

	quotaCodes = []string{
		"insufficient_quota",
		"blocked_api_access",
		"insufficient_balance",
		"insufficient_credit",
		"billing_hard_limit_reached",
	}

	regionMarkers = []string{
		"unsupported countries",
		"location is not supported",
		"not available in your country",
		"region not supported",
		"country, region, or territory not supported",
		// 国内上游常见文案
		"地区不支持",
		"不支持该地区",
		"该地区不可用",
		"暂不支持当前地区",
	}

	credentialTypes = []string{
		"authentication_error",
		"unauthenticated",
		"unrecognizedclientexception",
		"invalidsignatureexception",
		"expiredtokenexception",
		"incompletesignatureexception",
	}

	credentialCodes = []string{
		"invalid_api_key",
		"organization_restricted",
		"invalid_token",
		"token_expired",
		"unauthorized",
		"invalid_key",
	}

	credentialSharedTypes = []string{
		"invalid_argument",
		"accessdeniedexception",
		"permission_error",
	}

	credentialMarkers = []string{
		"api key not valid",
		"api_key_invalid",
		"api key expired",
		"api key is valid",
		"invalid api key",
		"security token",
		"invalid x-api-key",
		// 国内上游常见文案
		"无效的api key",
		"无效的 api key",
		"api key 无效",
		"apikey无效",
		"密钥无效",
		"令牌无效",
		"无效令牌",
		"令牌已过期",
	}

	modelAccessCodes = []string{
		"model_not_found",
		"deploymentnotfound",
		"unknown_model",
		"model_terms_required",
		"model_not_available",
	}

	modelAccessTypes = []string{
		"model_not_found",
		"invalid_model",
		"permission_error",
		"accessdeniedexception",
	}

	googleModelTypes = []string{"NOT_FOUND", "PERMISSION_DENIED", "FAILED_PRECONDITION"}

	googleModelMarkers = []string{"models/", "publisher model"}

	retiredModelCodes = []string{"model_decommissioned", "servicemodeldeprecating"}

	retiredModelMarkers = []string{
		"deprecated",
		"deprecation",
		"decommissioned",
		"retired",
		"end of its life",
		"end-of-life",
		"no longer available",
		"was removed",
		"has been removed",
		// 国内上游常见文案
		"模型已下线",
		"模型已废弃",
		"模型已弃用",
		"该模型已下线",
		"已停止服务",
	}

	modelAccessMarkers = []string{
		"no endpoints found",
		"no allowed providers",
		"no available channel",
		"model not found",
		"does not have access to model",
		"not allowed to use model",
		"model:",
		"is not available",
		// 国内上游常见文案
		"无可用渠道",
		"模型不存在",
		"模型未找到",
		"模型不可用",
		"不支持该模型",
		"无权使用该模型",
		"没有该模型的权限",
	}

	perKeyStatusCodes = []int{401, 402, 403, 429}

	callerFaultStatusCodes = []int{400, 409, 413, 415, 422}
)

// IsRateLimitErrorMessage 报告错误文案是否像限流。
func IsRateLimitErrorMessage(message string) bool {
	if message == "" {
		return false
	}
	return containsAnyText(strings.ToLower(message), rateLimitPatterns)
}

// ClassifyFailure 把一次失败归一为 FailureClass。nil 返回空串。
func ClassifyFailure(err *types.NewAPIError) FailureClass {
	if err == nil {
		return ""
	}
	lower := strings.ToLower(err.Error())
	// 调用方取消 / 超时优先于一切上游信号。
	if errors.Is(err, context.Canceled) || strings.Contains(lower, "context canceled") {
		return FailureClassCancelled
	}
	if errors.Is(err, context.DeadlineExceeded) || strings.Contains(lower, "context deadline exceeded") {
		return FailureClassTimeout
	}

	status := err.StatusCode
	errType, code, param, message := extractUpstreamErrorFields(err)
	if strings.TrimSpace(message) == "" {
		message = err.Error()
	}
	lower = strings.ToLower(message)
	if errType != "" {
		lowerType := strings.ToLower(errType)
		if lowerType == "request_timed_out" {
			return FailureClassTimeout
		}
		if lowerType == "request_cancelled" || lowerType == "cancelled" {
			return FailureClassCancelled
		}
	}
	// 状态码本身就是信号的部分：超时与取消。
	if status == 408 {
		return FailureClassTimeout
	}
	if errors.Is(err, context.Canceled) {
		return FailureClassCancelled
	}
	body := message != ""
	transient := containsInt(transientStatusCodes, status)

	// 余额/配额优先于限流：OpenAI/Gemini/Anthropic 以及不少国内上游会在 429/400/403
	// 里同时带 limit/quota 字样，余额耗尽本质是账号级永久失败。5xx 临时错误保持 transient。
	if !transient && (status == 402 || containsFoldAny(code, quotaCodes) || strings.EqualFold(errType, "insufficient_quota") ||
		containsAnyText(lower, quotaMarkers)) {
		return FailureClassQuota
	}

	// 限流：429 本身，或其他状态码但带有明确限流信号（401/403 永远按凭证失效处理）。
	if status == 429 || (status != 401 && status != 403 && hasRateLimitSignal(errType, code, lower)) {
		return FailureClassRateLimit
	}

	// 5xx 临时故障：同渠道重试或换渠道都合理。
	if transient {
		return FailureClassTransient
	}

	if code == "unsupported_country_region_territory" || ((status == 400 || status == 403) && containsAnyText(lower, regionMarkers)) {
		return FailureClassRegionBlocked
	}

	// 凭证失效：401 本身，或明确的 type/code/文案。
	if status == 401 || containsFoldAny(errType, credentialTypes) || containsFoldAny(code, credentialCodes) ||
		(containsFoldAny(errType, credentialSharedTypes) && containsAnyText(lower, credentialMarkers)) {
		return FailureClassCredential
	}

	if isModel, retired := modelSignals(status, errType, code, lower, body); isModel {
		if retired {
			return FailureClassModelGone
		}
		return FailureClassModelAccess
	}

	// 其余 403 按 key/账号权限问题处理（换 key 可能可用）。
	if status == 403 {
		return FailureClassCredential
	}

	// 请求本身不合法：参数错、过长、格式错、内容拦截等，换多少 key 都没用。
	if containsInt(callerFaultStatusCodes, status) && (status == 400 || errType != "" || code != "" || body) {
		// 400 也可能是上游把余额/模型/凭证错误塞进 400，前面已经优先识别，这里剩下的按调用方错误。
		return FailureClassCallerFault
	}
	if status == 404 && param != "" {
		return FailureClassCallerFault
	}
	return FailureClassUnknown
}

// extractUpstreamErrorFields 从 NewAPIError 里还原上游返回的 type/code/param 与文案。
func extractUpstreamErrorFields(err *types.NewAPIError) (errType, code, param, message string) {
	code = string(err.GetErrorCode())
	message = err.Error()
	switch re := err.RelayError.(type) {
	case types.OpenAIError:
		if re.Message != "" {
			message = re.Message
		}
		errType = re.Type
		param = re.Param
		if re.Code != nil {
			if s := strings.TrimSpace(fmt.Sprintf("%v", re.Code)); s != "" && s != "unknown_error" {
				code = s
			}
		}
	case types.ClaudeError:
		errType = re.Type
		if re.Message != "" {
			message = re.Message
		}
		if code == "" || code == "unknown_error" {
			code = re.Type
		}
	}
	// 通用内部类型不是上游语义，清掉以免误判。
	switch strings.ToLower(errType) {
	case "new_api_error", "openai_error", "claude_error", "upstream_error", "bad_response_status_code", "bad_response_body":
		errType = ""
	}
	if strings.EqualFold(code, "unknown_error") || strings.EqualFold(code, "bad_response_status_code") {
		code = ""
	}
	return errType, code, param, message
}

func modelSignals(status int, errType, code, lower string, body bool) (isModel, retired bool) {
	retired = containsFoldAny(code, retiredModelCodes) || containsAnyText(lower, retiredModelMarkers)
	if status == 410 {
		return body || retired, true
	}
	if containsFoldAny(code, modelAccessCodes) || strings.HasPrefix(strings.ToLower(code), "model_permission_blocked") {
		return true, retired
	}
	if containsFoldAny(errType, modelAccessTypes) {
		return true, retired
	}
	if strings.EqualFold(errType, "ResourceNotFoundException") {
		return strings.Contains(lower, "model"), retired
	}
	if strings.EqualFold(errType, "ValidationException") {
		return containsAnyText(lower, modelAccessMarkers) || retired && strings.Contains(lower, "model"), retired
	}
	if strings.EqualFold(errType, "not_found_error") {
		return containsAnyText(lower, modelAccessMarkers), retired
	}
	if containsFoldAny(errType, googleModelTypes) {
		return containsAnyText(lower, googleModelMarkers) || containsAnyText(lower, modelAccessMarkers), retired
	}
	if status == 404 {
		if containsAnyText(lower, modelAccessMarkers) || retired {
			return true, retired
		}
	}
	// 400/422 等状态里出现明确的“模型不存在/无可用渠道/模型已下线”也按模型类处理。
	if retired && (strings.Contains(lower, "model") || strings.Contains(lower, "模型")) {
		return true, true
	}
	if containsAnyText(lower, modelAccessMarkers) && (strings.Contains(lower, "model") || strings.Contains(lower, "模型")) {
		return true, retired
	}
	return false, false
}

func hasRateLimitSignal(errType, code, lower string) bool {
	return containsAnyText(lower, rateLimitPatterns) ||
		IsRateLimitErrorMessage(errType) ||
		IsRateLimitErrorMessage(code)
}

func containsInt(list []int, v int) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

func containsAnyText(lower string, patterns []string) bool {
	for _, pattern := range patterns {
		if strings.Contains(lower, strings.ToLower(pattern)) {
			return true
		}
	}
	return false
}

func containsFoldAny(value string, list []string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return false
	}
	for _, item := range list {
		if value == strings.ToLower(item) {
			return true
		}
	}
	return false
}
