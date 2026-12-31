package service

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/badhope/astra/relaykit/types"
	"github.com/gin-gonic/gin"
)

// Request-scoped cross-model fallback chain (Portkey-style fallback targets).
// The primary model is always tried first; each header entry is an ordered
// additional model tried when the previous model ends in a fallback-eligible
// failure and nothing has been written to the client yet.
const (
	HeaderFallbackModels = "X-Astra-Fallback-Models"
	HeaderFallbackOn     = "X-Astra-Fallback-On"
	HeaderFallbackUsed   = "X-Astra-Fallback-Used"

	fallbackMaxModels = 5
	fallbackMaxRunes  = 128
)

// FallbackChain returns primary followed by validated, de-duplicated fallback
// models parsed from raw. Invalid entries are ignored rather than failing the
// whole request; an empty/invalid header yields just the primary model.
func FallbackChain(primary, raw string) []string {
	primary = strings.TrimSpace(primary)
	out := make([]string, 0, fallbackMaxModels+1)
	if primary != "" {
		out = append(out, primary)
	}
	if strings.TrimSpace(raw) == "" || len(raw) > 2048 {
		return out
	}
	seen := map[string]bool{}
	if primary != "" {
		seen[primary] = true
	}
	for _, part := range strings.Split(raw, ",") {
		model := strings.TrimSpace(part)
		if !validFallbackModelName(model) || seen[model] {
			continue
		}
		seen[model] = true
		out = append(out, model)
		if len(out) >= fallbackMaxModels+1 {
			break
		}
	}
	return out
}

func validFallbackModelName(model string) bool {
	if model == "" || utf8.RuneCountInString(model) > fallbackMaxRunes {
		return false
	}
	for _, r := range model {
		if unicode.IsControl(r) || unicode.IsSpace(r) || r == ',' || r == ';' || r == '"' || r == '\'' {
			return false
		}
	}
	return true
}

// FallbackChainFromRequest reads the fallback header for the current request.
func FallbackChainFromRequest(c *gin.Context, primary string) []string {
	if c == nil {
		return FallbackChain(primary, "")
	}
	return FallbackChain(primary, c.GetHeader(HeaderFallbackModels))
}

// FallbackOnAny reports whether the caller opted into switching models on any
// non-cancelled failure (X-Astra-Fallback-On: any) instead of the default
// retryable-upstream-failure policy.
func FallbackOnAny(c *gin.Context) bool {
	if c == nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(c.GetHeader(HeaderFallbackOn)), "any")
}

// FallbackEligibleError reports whether err is an upstream/availability failure
// that a cross-model fallback may recover from. Caller faults (invalid request,
// content policy, auth misuse) and in-flight cancellations are excluded.
func FallbackEligibleError(err *types.NewAPIError) bool {
	if err == nil {
		return false
	}
	if types.IsChannelError(err) {
		return true
	}
	if err.GetErrorCode() == types.ErrorCodeGetChannelFailed {
		return true
	}
	class := ClassifyFailure(err)
	if class == FailureClassCancelled || class == FailureClassCallerFault {
		return false
	}
	if class.Retryable() {
		return true
	}
	return err.StatusCode == 429 || err.StatusCode >= 500 || err.StatusCode <= 0
}
