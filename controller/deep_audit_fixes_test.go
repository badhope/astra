package controller

import (
	"strings"
	"testing"

	"github.com/badhope/astra/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAstraTraceSpanFieldsAndOTLPExport(t *testing.T) {
	task := setupAstraGoalTestDB(t)
	astraTraceEvent(task.Id, "model_call", map[string]any{"model": "gpt-4o", "prompt_tokens": float64(1200), "completion_tokens": float64(80)}, 250)
	astraTraceEvent(task.Id, "tool_failed", map[string]any{"error": "boom"}, 10)
	rows := model.ListAstraAgentTraceEvents(task.Id, 10)
	require.Len(t, rows, 2)
	for _, r := range rows {
		assert.NotEmpty(t, r.TraceId)
		assert.NotEmpty(t, r.SpanId)
	}
	assert.Equal(t, "ok", rows[0].Status)
	assert.Equal(t, "error", rows[1].Status)
	assert.Equal(t, "ERROR", rows[1].Level)

	summary := map[string]any{"prompt_tokens": 1200, "completion_tokens": 80}
	out := astraAgentOTLPTraceExport(task, summary, rows)
	rs, ok := out["resourceSpans"].([]map[string]any)
	require.True(t, ok)
	require.Len(t, rs, 1)
	spans := rs[0]["scopeSpans"].([]map[string]any)[0]["spans"].([]map[string]any)
	require.Len(t, spans, 2)
	assert.Equal(t, rows[0].TraceId, spans[0]["traceId"])
	attrs := spans[0]["attributes"].([]map[string]any)
	foundModel := false
	for _, a := range attrs {
		if a["key"] == "gen_ai.request.model" {
			foundModel = true
		}
	}
	assert.True(t, foundModel, "OTLP span should include gen_ai.request.model")
	assert.Equal(t, "STATUS_CODE_ERROR", spans[1]["status"].(map[string]any)["code"])
}

func TestAstraAgentIdempotencyLookup(t *testing.T) {
	_ = setupAstraGoalTestDB(t)
	task := &model.AstraAgentTask{UserId: 7, Prompt: "幂等任务", Status: "queued", IdempotencyKey: "req-123"}
	require.NoError(t, model.DB.Create(task).Error)
	found := model.GetAstraAgentTaskByIdempotencyKey(7, "req-123")
	require.NotNil(t, found)
	assert.Equal(t, task.Id, found.Id)
	assert.Nil(t, model.GetAstraAgentTaskByIdempotencyKey(7, "other"))
	assert.Nil(t, model.GetAstraAgentTaskByIdempotencyKey(8, "req-123"))
}

func TestAstraUsageEventCSV(t *testing.T) {
	l := &model.Log{Id: 42, UserId: 1, Username: "alice", ModelName: "gpt-4o", Group: "default", PromptTokens: 100, CompletionTokens: 20, Quota: 500, ChannelId: 3, RequestId: "rid-1", CreatedAt: 1700000000}
	ev := astraUsageEventFromLog(l)
	assert.Equal(t, "log:42", ev.EventID)
	assert.Equal(t, "log:42", ev.IdempotencyKey)
	assert.Equal(t, 120, ev.TotalTokens)
	csvText, err := astraUsageEventsToCSV([]astraUsageEvent{ev})
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(csvText, "event_id,idempotency_key,timestamp"))
	assert.Contains(t, csvText, "log:42,log:42,1700000000,1,alice")
}
