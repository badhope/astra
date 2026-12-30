package service

import (
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/constant"
	"github.com/badhope/astra/model"
	relaycommon "github.com/badhope/astra/relay/common"
	"github.com/badhope/astra/relaykit/types"
	"github.com/badhope/astra/setting/operation_setting"
	"github.com/gin-gonic/gin"
)

const requestPolicyContextKey = "request_policy_state"

type PolicyDecision struct {
	Action       string       `json:"action"`
	Reason       string       `json:"reason"`
	Source       string       `json:"source"`
	FailureClass FailureClass `json:"failure_class,omitempty"`
}

type PolicyEvent struct {
	Attempt      int            `json:"attempt"`
	ChannelID    int            `json:"channel_id,omitempty"`
	Group        string         `json:"group,omitempty"`
	Rule         string         `json:"rule,omitempty"`
	Status       int            `json:"status,omitempty"`
	ErrorCode    string         `json:"error_code,omitempty"`
	ErrorSource  string         `json:"error_source,omitempty"`
	FailureClass string         `json:"failure_class,omitempty"`
	ElapsedMS    int64          `json:"elapsed_ms"`
	Decision     PolicyDecision `json:"decision"`
	Health       string         `json:"health,omitempty"`
}

// RequestPolicyState records how one request was routed so administrators can
// read the decision flow in the log details. Channel selection and the retry
// decision stay in the relay flows; this state only records them.
type RequestPolicyState struct {
	FinalLogged       bool
	StartedAt         time.Time
	Attempts          int
	SelectedGroup     string
	SessionMode       string
	SessionModeSource string
	RuleName          string
	Successful        bool
	OutcomeRecorded   bool
	mu                sync.Mutex
	events            []PolicyEvent
}

const failedKeyIndexesContextKey = "relay_failed_key_indexes"

// MarkFailedKey 记录本次请求中某个多 Key 渠道已经失败过的 key 下标，
// 同一请求重试时优先换另一把 key（只影响当前请求，不改动全局 key 状态）。
func MarkFailedKey(c *gin.Context, channelID, keyIndex int) {
	if c == nil || channelID == 0 || keyIndex < 0 {
		return
	}
	var failed map[int]map[int]bool
	if value, ok := c.Get(failedKeyIndexesContextKey); ok {
		failed, _ = value.(map[int]map[int]bool)
	}
	if failed == nil {
		failed = make(map[int]map[int]bool)
		c.Set(failedKeyIndexesContextKey, failed)
	}
	if failed[channelID] == nil {
		failed[channelID] = make(map[int]bool)
	}
	failed[channelID][keyIndex] = true
}

// FailedKeyIndexes 返回本次请求中该渠道已经失败过的 key 下标集合。
func FailedKeyIndexes(c *gin.Context, channelID int) map[int]bool {
	if c == nil {
		return nil
	}
	value, ok := c.Get(failedKeyIndexesContextKey)
	if !ok {
		return nil
	}
	failed, _ := value.(map[int]map[int]bool)
	return failed[channelID]
}

func RequestPolicy(c *gin.Context) *RequestPolicyState {
	if c != nil {
		if value, ok := c.Get(requestPolicyContextKey); ok {
			return value.(*RequestPolicyState)
		}
	}
	state := &RequestPolicyState{StartedAt: time.Now()}
	if c != nil {
		c.Set(requestPolicyContextKey, state)
	}
	return state
}

func (s *RequestPolicyState) AddEvent(event PolicyEvent) {
	event.Attempt, event.ElapsedMS = s.Attempts, time.Since(s.StartedAt).Milliseconds()
	if event.Group == "" {
		event.Group = s.SelectedGroup
	}
	if event.Rule == "" {
		event.Rule = s.RuleName
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.events) < 512 {
		s.events = append(s.events, event)
	}
}

func (s *RequestPolicyState) Events() []PolicyEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.events)
}

func (s *RequestPolicyState) BeginAttempt(channel *model.Channel, group string) {
	s.Attempts++
	s.Successful = false
	s.OutcomeRecorded = false
	s.SelectedGroup = group
	s.AddEvent(PolicyEvent{ChannelID: channel.Id, Decision: PolicyDecision{Action: "attempt", Reason: "channel_selected", Source: "routing"}})
}

// RelayErrorSource tells where a failed attempt went wrong: "channel" for the
// channel's own key or config (channel:* codes), "transport" when the
// upstream could not be reached, "local" for an error new-api raised itself
// before or without an upstream answer, and "upstream" for an upstream error
// response. Adaptors also report what the upstream answered with new-api
// error values, so the response codes count as upstream, and a local error
// that wraps another relay error takes that error's source.
func RelayErrorSource(err *types.NewAPIError) string {
	switch {
	case types.IsChannelError(err):
		return "channel"
	case err.GetErrorCode() == types.ErrorCodeDoRequestFailed:
		return "transport"
	case err.GetErrorType() != types.ErrorTypeNewAPIError:
		return "upstream"
	}
	switch err.GetErrorCode() {
	case types.ErrorCodeReadResponseBodyFailed, types.ErrorCodeBadResponseStatusCode, types.ErrorCodeBadResponse,
		types.ErrorCodeBadResponseBody, types.ErrorCodeEmptyResponse, types.ErrorCodeAwsInvokeError:
		return "upstream"
	}
	var inner *types.NewAPIError
	if errors.As(err.Unwrap(), &inner) && inner != err {
		return RelayErrorSource(inner)
	}
	return "local"
}

// RecordPolicyFailure appends the failed attempt and the retry decision made
// for it. The health entry mirrors the check in ProcessChannelError, which
// performs the actual disable.
func RecordPolicyFailure(c *gin.Context, channelID int, err *types.NewAPIError, decision PolicyDecision) {
	if c == nil || err == nil {
		return
	}
	source := RelayErrorSource(err)
	class := ClassifyFailure(err)
	state := RequestPolicy(c)
	if channelID > 0 && class.Retryable() {
		model.RecordChannelFailure(channelID)
		if common.GetContextKeyBool(c, constant.ContextKeyChannelIsMultiKey) {
			model.RecordKeyFailure(channelID, common.GetContextKeyInt(c, constant.ContextKeyChannelMultiKeyIndex))
		} else {
			NoteChannelFailureStreak(channelID, class)
		}
	}
	event := PolicyEvent{ChannelID: channelID, Status: err.StatusCode, ErrorCode: string(err.GetErrorCode()), ErrorSource: source, FailureClass: string(class), Decision: PolicyDecision{Action: "failure", Reason: "upstream_failure", Source: source}}
	if source == "local" {
		event.Decision.Reason = "local_rejection"
	}
	state.AddEvent(event)
	if channelID > 0 {
		if started := common.GetContextKeyTime(c, constant.ContextKeyRequestStartTime); !started.IsZero() {
			if elapsed := time.Since(started).Milliseconds(); elapsed >= 0 && elapsed < 60*60*1000 {
				model.RecordChannelLatency(channelID, int(elapsed))
			}
		}
	}
	event.Decision, event.Health = decision, "unchanged"
	if c.GetBool("auto_ban") && ShouldDisableChannel(err) {
		event.Health = "channel_disable_requested"
		if common.GetContextKeyBool(c, constant.ContextKeyChannelIsMultiKey) {
			event.Health = "key_disable_requested"
		}
	}
	state.AddEvent(event)
}

func MarkRequestPolicySuccess(c *gin.Context, stream *relaycommon.StreamStatus) {
	state := RequestPolicy(c)
	if state.OutcomeRecorded {
		return
	}
	state.OutcomeRecorded = true
	state.Successful = stream == nil || stream.IsNormalEnd() && !stream.HasErrors() && (stream.ResponseOutcome() == "" || stream.ResponseOutcome() == "completed")
	decision := PolicyDecision{Action: "success", Reason: "request_completed", Source: "upstream"}
	if !state.Successful {
		decision = PolicyDecision{Action: "stop", Reason: "stream_not_successful", Source: "system"}
	}
	channelID := 0
	if c != nil {
		channelID = c.GetInt("channel_id")
	}
	if channelID > 0 && state.Successful {
		if started := common.GetContextKeyTime(c, constant.ContextKeyRequestStartTime); !started.IsZero() {
			if elapsed := time.Since(started).Milliseconds(); elapsed >= 0 && elapsed < 60*60*1000 {
				model.RecordChannelLatency(channelID, int(elapsed))
			}
		}
		model.RecordChannelSuccess(channelID)
		if common.GetContextKeyBool(c, constant.ContextKeyChannelIsMultiKey) {
			model.RecordKeySuccess(channelID, common.GetContextKeyInt(c, constant.ContextKeyChannelMultiKeyIndex))
		} else {
			NoteChannelSuccessStreak(channelID)
		}
	}
	state.AddEvent(PolicyEvent{ChannelID: channelID, Decision: decision})
}

// Rules explicitly inherit the global default or override it. Rules without a
// mode retain their legacy retry behavior until an administrator changes them.
func EffectiveSessionMode(setting *operation_setting.ChannelAffinitySetting, rule operation_setting.ChannelAffinityRule) (mode, source string) {
	if rule.SessionMode == "inherit" {
		if setting.SessionMode != "" {
			return setting.SessionMode, "global"
		}
		return "prefer", "global"
	}
	if rule.SessionMode != "" {
		return rule.SessionMode, "session_rule"
	}
	if rule.SkipRetryOnFailure {
		return "strict", "session_rule"
	}
	return "prefer", "session_rule"
}

// RecordRequestPolicyTermination appends the final decision after routing has
// stopped. It never writes a log row itself: the per-channel error log written
// by ProcessChannelError already carries the decision record, so a second row
// here would duplicate it.
func RecordRequestPolicyTermination(c *gin.Context, apiErr *types.NewAPIError) {
	if c == nil || apiErr == nil {
		return
	}
	state := RequestPolicy(c)
	if state.FinalLogged {
		return
	}
	state.FinalLogged = true
	events := state.Events()
	if len(events) == 0 || events[len(events)-1].Decision.Action != "stop" {
		state.AddEvent(PolicyEvent{ChannelID: c.GetInt("channel_id"), Status: apiErr.StatusCode, ErrorCode: string(apiErr.GetErrorCode()), Decision: PolicyDecision{Action: "stop", Reason: "request_failed", Source: "system"}, Health: "unchanged"})
	}
}
