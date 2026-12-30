package controller

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

// Codex 风格 update_plan：把当前任务计划以 checklist 形式持久化，供前端与 SSE 展示。
type astraAgentPlanItem struct {
	Step   string `json:"step"`
	Status string `json:"status"` // pending / in_progress / completed
}

func astraAgentParsePlanItems(raw string) []astraAgentPlanItem {
	items := []astraAgentPlanItem{}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return items
	}
	_ = json.Unmarshal([]byte(raw), &items)
	if items == nil {
		items = []astraAgentPlanItem{}
	}
	return items
}

func astraAgentPlanJSON(items []astraAgentPlanItem) string {
	if items == nil {
		items = []astraAgentPlanItem{}
	}
	b, err := json.Marshal(items)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func astraAgentParsePlanInput(inputStr string) ([]astraAgentPlanItem, string, error) {
	var a struct {
		Plan        []astraAgentPlanItem `json:"plan"`
		Explanation string               `json:"explanation"`
	}
	raw := strings.TrimSpace(inputStr)
	if raw == "" {
		return nil, "", fmt.Errorf("update_plan 需要 plan 数组")
	}
	if err := json.Unmarshal([]byte(raw), &a); err != nil {
		return nil, "", fmt.Errorf("update_plan 参数不是合法 JSON：%v", err)
	}
	if len(a.Plan) == 0 {
		return nil, "", fmt.Errorf("update_plan 的 plan 至少需要 1 个步骤")
	}
	if len(a.Plan) > 30 {
		return nil, "", fmt.Errorf("update_plan 最多允许 30 个步骤")
	}
	out := make([]astraAgentPlanItem, 0, len(a.Plan))
	inProgress := 0
	for i, it := range a.Plan {
		step := strings.TrimSpace(it.Step)
		if step == "" {
			return nil, "", fmt.Errorf("第 %d 个计划步骤为空", i+1)
		}
		if len([]rune(step)) > 240 {
			step = string([]rune(step)[:240])
		}
		st := strings.ToLower(strings.TrimSpace(it.Status))
		switch st {
		case "pending", "todo", "not_started":
			st = "pending"
		case "in_progress", "running", "doing":
			st = "in_progress"
			inProgress++
		case "completed", "done":
			st = "completed"
		default:
			return nil, "", fmt.Errorf("计划步骤 %d 的状态无效：%s（仅支持 pending / in_progress / completed）", i+1, it.Status)
		}
		out = append(out, astraAgentPlanItem{Step: step, Status: st})
	}
	_ = inProgress
	return out, strings.TrimSpace(astraTruncate(a.Explanation, 300)), nil
}

func astraAgentUpdatePlanTool(env astraAgentToolEnv, inputStr string) (string, error) {
	items, explanation, err := astraAgentParsePlanInput(inputStr)
	if err != nil {
		return "", err
	}
	if env.OnPlan == nil {
		return "", fmt.Errorf("当前上下文不支持更新任务计划")
	}
	env.OnPlan(items)
	n := map[string]int{}
	for _, it := range items {
		n[it.Status]++
	}
	msg := fmt.Sprintf("计划已更新：共 %d 步（已完成 %d，进行中 %d，待办 %d）", len(items), n["completed"], n["in_progress"], n["pending"])
	if explanation != "" {
		msg += "\n说明：" + explanation
	}
	return msg, nil
}

var astraAgentTraceSeq int64

// astraTraceEvent 记录 Agent 运行轨迹事件，失败不影响主流程。
func astraTraceIDForTask(taskId int) string {
	if taskId <= 0 {
		return ""
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("astra-agent-task:%d", taskId)))
	return hex.EncodeToString(sum[:16])
}

func astraTraceSpanID(taskId int, ts int64, kind string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("astra-span:%d:%d:%s", taskId, ts, kind)))
	return hex.EncodeToString(sum[:8])
}

func astraTraceEvent(taskId int, kind string, payload map[string]any, durationMs int64) {
	if taskId <= 0 {
		return
	}
	now := common.GetTimestamp()
	if payload == nil {
		payload = map[string]any{}
	}
	payload["at"] = now
	b, err := json.Marshal(payload)
	if err != nil {
		b = []byte("{}")
	}
	if len(b) > 4000 {
		b = []byte(`{"truncated":true}`)
	}
	status, level := "ok", "INFO"
	lowerKind := strings.ToLower(kind)
	if strings.Contains(lowerKind, "fail") || strings.Contains(lowerKind, "error") || payload["error"] != nil || payload["error_message"] != nil {
		status, level = "error", "ERROR"
	}
	_ = model.CreateAstraAgentTraceEvent(&model.AstraAgentTraceEvent{
		TaskId:      taskId,
		TraceId:     astraTraceIDForTask(taskId),
		SpanId:      astraTraceSpanID(taskId, now, kind),
		Kind:        kind,
		Status:      status,
		Level:       level,
		PayloadJson: string(b),
		DurationMs:  durationMs,
		CreatedAt:   now,
	})
	if atomic.AddInt64(&astraAgentTraceSeq, 1)%50 == 0 {
		model.PruneAstraAgentTraceEvents(taskId, now)
	}
}

type astraAgentTraceEventDTO struct {
	Id           int64          `json:"id"`
	TraceId      string         `json:"trace_id,omitempty"`
	SpanId       string         `json:"span_id,omitempty"`
	ParentSpanId string         `json:"parent_span_id,omitempty"`
	Kind         string         `json:"kind"`
	Status       string         `json:"status,omitempty"`
	Level        string         `json:"level,omitempty"`
	Payload      map[string]any `json:"payload"`
	DurationMs   int64          `json:"duration_ms"`
	CreatedAt    int64          `json:"created_at"`
}

// astraAgentTraceSummary 汇总一次任务运行的耗时、模型调用、工具调用、缓存命中与费用。
func astraAgentTraceSummary(t *model.AstraAgentTask, steps []astraAgentStep) gin.H {
	if t == nil {
		return gin.H{}
	}
	modelCalls := 0
	toolCalls := 0
	failedTools := 0
	prompt := 0
	completion := 0
	cached := 0
	actions := map[string]gin.H{}
	var toolDur int64
	for _, st := range steps {
		if st.PromptTokens > 0 || st.CompletionTokens > 0 || st.CachedTokens > 0 || strings.TrimSpace(st.Action) == "" {
			modelCalls++
		}
		prompt += st.PromptTokens
		completion += st.CompletionTokens
		cached += st.CachedTokens
		if strings.TrimSpace(st.Action) != "" {
			toolCalls++
			failed := strings.HasPrefix(strings.TrimSpace(st.Output), "工具执行出错")
			if failed {
				failedTools++
			}
			a, ok := actions[st.Action]
			if !ok {
				a = gin.H{"calls": 0, "failed": 0, "duration_ms": int64(0)}
			}
			a["calls"] = a["calls"].(int) + 1
			if failed {
				a["failed"] = a["failed"].(int) + 1
			}
			a["duration_ms"] = a["duration_ms"].(int64) + st.DurationMs
			actions[st.Action] = a
			toolDur += st.DurationMs
		}
	}
	if modelCalls == 0 && len(steps) > 0 {
		modelCalls = len(steps)
	}
	var duration int64
	if t.StartedAt > 0 {
		end := t.FinishedAt
		if end == 0 {
			end = common.GetTimestamp()
		}
		if end >= t.StartedAt {
			duration = (end - t.StartedAt) * 1000
		}
	}
	cacheRate := 0.0
	if prompt > 0 {
		cacheRate = float64(cached) / float64(prompt)
		if cacheRate > 1 {
			cacheRate = 1
		}
	}
	costCNY := 0.0
	if t.CostQuota > 0 {
		costCNY = float64(t.CostQuota) / astraAgentQuotaPerCNY
	}
	return gin.H{
		"started_at":        t.StartedAt,
		"finished_at":       t.FinishedAt,
		"duration_ms":       duration,
		"steps_total":       len(steps),
		"model_calls":       modelCalls,
		"tool_calls":        toolCalls,
		"failed_tool_calls": failedTools,
		"prompt_tokens":     prompt,
		"completion_tokens": completion,
		"total_tokens":      prompt + completion,
		"cached_tokens":     cached,
		"cache_hit_rate":    cacheRate,
		"tool_duration_ms":  toolDur,
		"actions":           actions,
		"cost_quota":        t.CostQuota,
		"cost_cny":          costCNY,
	}
}
