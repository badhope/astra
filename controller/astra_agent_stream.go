package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

// 可覆盖变量便于单测；生产以 Worker 事件总线唤醒对账，另有 3s DB 兜底对账与 12s 心跳。
var (
	astraAgentStreamLoadTask          = func(id, userId int) (*model.AstraAgentTask, error) { return model.GetAstraAgentTask(id, userId) }
	astraAgentStreamPollInterval      = 3 * time.Second
	astraAgentStreamEventPollInterval = 500 * time.Millisecond
	astraAgentStreamHeartbeatInterval = 12 * time.Second
)

// ---------- Worker 事件总线（进程内唤醒 SSE，减少轮询延迟与 DB 压力） ----------
type astraAgentEventHub struct {
	mu   sync.Mutex
	subs map[int]map[chan struct{}]struct{}
}

var astraAgentEventsHub = &astraAgentEventHub{subs: map[int]map[chan struct{}]struct{}{}}

func astraAgentEventSubscribe(taskId int) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	astraAgentEventsHub.mu.Lock()
	if astraAgentEventsHub.subs[taskId] == nil {
		astraAgentEventsHub.subs[taskId] = map[chan struct{}]struct{}{}
	}
	astraAgentEventsHub.subs[taskId][ch] = struct{}{}
	astraAgentEventsHub.mu.Unlock()
	return ch, func() {
		astraAgentEventsHub.mu.Lock()
		if m := astraAgentEventsHub.subs[taskId]; m != nil {
			delete(m, ch)
			if len(m) == 0 {
				delete(astraAgentEventsHub.subs, taskId)
			}
		}
		astraAgentEventsHub.mu.Unlock()
	}
}

// astraAgentEventPublish 通知该任务的所有 SSE 订阅者立即对账，并写入 DB 事件表供其他实例感知；
// DB 始终是唯一事实来源。
func astraAgentEventPublish(taskId int) {
	if taskId <= 0 {
		return
	}
	model.PublishAstraAgentTaskEvent(taskId)
	astraAgentEventsHub.mu.Lock()
	defer astraAgentEventsHub.mu.Unlock()
	for ch := range astraAgentEventsHub.subs[taskId] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// ---------- 真流式模型输出总线（进程内）：模型 token / 工具参数增量实时推送 ----------
// Worker 调模型时由上游 SSE 增量解析后写入这里；任务级 SSE 连接直接订阅，无需等步骤落库。
type astraAgentLiveTool struct {
	Index     int    `json:"index"`
	ID        string `json:"id,omitempty"`
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
}

type astraAgentLiveUsage struct {
	PromptTokens     int `json:"prompt_tokens,omitempty"`
	CompletionTokens int `json:"completion_tokens,omitempty"`
	CachedTokens     int `json:"cached_tokens,omitempty"`
}

type astraAgentLiveEvent struct {
	Seq            int64                `json:"seq"`
	TaskID         int                  `json:"task_id"`
	Type           string               `json:"type"` // model_start | delta | model_done
	Step           int                  `json:"step,omitempty"`
	Model          string               `json:"model,omitempty"`
	Channel        string               `json:"channel,omitempty"` // reasoning | content | tool
	Text           string               `json:"text,omitempty"`
	ToolIndex      int                  `json:"tool_index,omitempty"`
	ToolID         string               `json:"tool_id,omitempty"`
	ToolName       string               `json:"tool_name,omitempty"`
	DurationMs     int64                `json:"duration_ms,omitempty"`
	ContentChars   int                  `json:"content_chars,omitempty"`
	ReasoningChars int                  `json:"reasoning_chars,omitempty"`
	ToolCalls      int                  `json:"tool_calls,omitempty"`
	Usage          *astraAgentLiveUsage `json:"usage,omitempty"`
}

type astraAgentLiveState struct {
	Seq       int64
	TaskID    int
	Step      int
	Model     string
	Content   string
	Reasoning string
	Tools     map[int]*astraAgentLiveTool
	Done      bool
}

type astraAgentLiveHub struct {
	mu     sync.Mutex
	seq    int64
	states map[int]*astraAgentLiveState
	subs   map[int]map[chan astraAgentLiveEvent]struct{}
}

var astraAgentLivesHub = &astraAgentLiveHub{states: map[int]*astraAgentLiveState{}, subs: map[int]map[chan astraAgentLiveEvent]struct{}{}}

func astraAgentLiveCopyState(st *astraAgentLiveState) *astraAgentLiveState {
	if st == nil {
		return nil
	}
	cp := *st
	cp.Tools = make(map[int]*astraAgentLiveTool, len(st.Tools))
	for k, v := range st.Tools {
		if v == nil {
			continue
		}
		t := *v
		cp.Tools[k] = &t
	}
	return &cp
}

func astraAgentLiveBroadcastLocked(taskId int, ev astraAgentLiveEvent) {
	for ch := range astraAgentLivesHub.subs[taskId] {
		select {
		case ch <- ev:
		default:
			// 慢消费者不阻塞 Worker；其仍可通过 step/status 对账拿到最终结果。
		}
	}
}

func astraAgentLiveModelStart(taskId, step int, modelName string) {
	if taskId <= 0 {
		return
	}
	h := astraAgentLivesHub
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seq++
	st := &astraAgentLiveState{Seq: h.seq, TaskID: taskId, Step: step, Model: modelName, Tools: map[int]*astraAgentLiveTool{}}
	h.states[taskId] = st
	astraAgentLiveBroadcastLocked(taskId, astraAgentLiveEvent{Seq: h.seq, TaskID: taskId, Type: "model_start", Step: step, Model: modelName})
}

func astraAgentLiveDelta(taskId, step int, channel, text string, toolIndex int, toolName, toolID string) {
	if taskId <= 0 {
		return
	}
	if text == "" && !(channel == "tool" && (toolName != "" || toolID != "")) {
		return
	}
	h := astraAgentLivesHub
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.states[taskId]
	if st == nil || st.Step != step {
		// 丢失 start（例如服务重启或直接调用）时自动补一个状态，保证增量仍可见。
		h.seq++
		st = &astraAgentLiveState{Seq: h.seq, TaskID: taskId, Step: step, Tools: map[int]*astraAgentLiveTool{}}
		h.states[taskId] = st
	}
	h.seq++
	st.Seq = h.seq
	st.Done = false
	switch channel {
	case "reasoning":
		st.Reasoning = astraAgentLiveCapText(st.Reasoning + text)
	case "content":
		st.Content = astraAgentLiveCapText(st.Content + text)
	case "tool":
		t := st.Tools[toolIndex]
		if t == nil {
			t = &astraAgentLiveTool{Index: toolIndex}
			st.Tools[toolIndex] = t
		}
		if toolID != "" {
			t.ID = toolID
		}
		if toolName != "" {
			t.Name = toolName
		}
		if text != "" {
			t.Arguments = astraAgentLiveCapText(t.Arguments + text)
		}
	}
	astraAgentLiveBroadcastLocked(taskId, astraAgentLiveEvent{
		Seq: h.seq, TaskID: taskId, Type: "delta", Step: step, Model: st.Model, Channel: channel, Text: text,
		ToolIndex: toolIndex, ToolID: toolID, ToolName: toolName,
	})
}

func astraAgentLiveCapText(s string) string {
	const max = 64000
	if len(s) <= max {
		return s
	}
	return "…（前文省略）…\n" + s[len(s)-max:]
}

func astraAgentLiveModelDone(taskId, step int, modelName string, resp *astraAgentModelResponse, durationMs int64) {
	if taskId <= 0 || resp == nil {
		return
	}
	h := astraAgentLivesHub
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seq++
	st := h.states[taskId]
	if st == nil || st.Step != step {
		st = &astraAgentLiveState{Seq: h.seq, TaskID: taskId, Step: step, Model: modelName, Tools: map[int]*astraAgentLiveTool{}}
		h.states[taskId] = st
	}
	st.Seq = h.seq
	st.Done = true
	ev := astraAgentLiveEvent{
		Seq: h.seq, TaskID: taskId, Type: "model_done", Step: step, Model: modelName,
		DurationMs: durationMs, ContentChars: len(resp.Content), ReasoningChars: len(resp.Reasoning),
		ToolCalls: len(resp.ToolCalls),
	}
	if resp.Usage.PromptTokens != 0 || resp.Usage.CompletionTokens != 0 || resp.Usage.CachedTokens != 0 {
		ev.Usage = &astraAgentLiveUsage{PromptTokens: resp.Usage.PromptTokens, CompletionTokens: resp.Usage.CompletionTokens, CachedTokens: resp.Usage.CachedTokens}
	}
	astraAgentLiveBroadcastLocked(taskId, ev)
}

func astraAgentLiveSubscribe(taskId int) (<-chan astraAgentLiveEvent, *astraAgentLiveState, func()) {
	ch := make(chan astraAgentLiveEvent, 1024)
	h := astraAgentLivesHub
	h.mu.Lock()
	if h.subs[taskId] == nil {
		h.subs[taskId] = map[chan astraAgentLiveEvent]struct{}{}
	}
	h.subs[taskId][ch] = struct{}{}
	snap := astraAgentLiveCopyState(h.states[taskId])
	h.mu.Unlock()
	return ch, snap, func() {
		h.mu.Lock()
		if m := h.subs[taskId]; m != nil {
			delete(m, ch)
			if len(m) == 0 {
				delete(h.subs, taskId)
			}
		}
		h.mu.Unlock()
	}
}

func astraAgentLiveClear(taskId int) {
	if taskId <= 0 {
		return
	}
	h := astraAgentLivesHub
	h.mu.Lock()
	delete(h.states, taskId)
	h.mu.Unlock()
}

func astraAgentLiveSnapshotDTO(taskId int, st *astraAgentLiveState) gin.H {
	if st == nil {
		return gin.H{"task_id": taskId, "seq": 0, "step": 0, "content": "", "reasoning": "", "tools": []astraAgentLiveTool{}}
	}
	tools := make([]astraAgentLiveTool, 0, len(st.Tools))
	for _, t := range st.Tools {
		if t != nil {
			tools = append(tools, *t)
		}
	}
	sort.Slice(tools, func(i, j int) bool { return tools[i].Index < tools[j].Index })
	return gin.H{
		"task_id": st.TaskID, "seq": st.Seq, "step": st.Step, "model": st.Model,
		"content": st.Content, "reasoning": st.Reasoning, "tools": tools, "done": st.Done,
	}
}

func astraAgentParseSteps(t *model.AstraAgentTask) []astraAgentStep {
	steps := []astraAgentStep{}
	if t != nil && t.StepsJson != "" {
		_ = json.Unmarshal([]byte(t.StepsJson), &steps)
	}
	return steps
}

func astraAgentParseArtifacts(t *model.AstraAgentTask) []astraAgentArtifact {
	arts := []astraAgentArtifact{}
	if t != nil && t.ArtifactsJson != "" {
		_ = json.Unmarshal([]byte(t.ArtifactsJson), &arts)
	}
	return arts
}

func astraAgentTaskTerminal(status string) bool {
	return status == "done" || status == "failed" || status == "stopped"
}

func astraAgentWriteSSE(c *gin.Context, flusher http.Flusher, event, id string, data any) bool {
	payload, err := json.Marshal(data)
	if err != nil {
		return true
	}
	idLine := ""
	if id != "" {
		idLine = "id: " + id + "\n"
	}
	if _, err := fmt.Fprintf(c.Writer, "%sevent: %s\ndata: %s\n\n", idLine, event, payload); err != nil {
		return false
	}
	flusher.Flush()
	return true
}

// AstraAgentStreamTask 任务级 SSE（对齐 Codex app-server / ZCode stream-json 的事件流思路）：
// 连接后先发 snapshot，再增量推送 step / artifact / status / approval_required，终态发 end 并关闭；
// 断线重连重新拿 snapshot。Worker 每次持久化后通过进程内事件总线唤醒 SSE 对账，3s 兜底防漏。
func AstraAgentStreamTask(c *gin.Context) {
	userId := c.GetInt("id")
	if userId == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请先登录"})
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "任务编号无效"})
		return
	}
	initial, err := astraAgentStreamLoadTask(id, userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取任务失败"})
		return
	}
	if initial == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "当前连接不支持事件流"})
		return
	}
	events, unsub := astraAgentEventSubscribe(id)
	defer unsub()
	liveCh, liveSnap, liveUnsub := astraAgentLiveSubscribe(id)
	defer liveUnsub()
	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache, no-transform")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)
	flusher.Flush()

	if !astraAgentWriteSSE(c, flusher, "snapshot", strconv.FormatInt(initial.UpdatedAt, 10), astraTaskDTO(initial, true)) {
		return
	}
	lastStepCount := len(astraAgentParseSteps(initial))
	lastStatus := initial.Status
	lastPlanJSON := initial.PlanJson
	seenArts := map[string]int64{}
	for _, a := range astraAgentParseArtifacts(initial) {
		seenArts[a.Name] = a.Size
	}
	if astraAgentTaskTerminal(initial.Status) {
		astraAgentLiveClear(id)
		_ = astraAgentWriteSSE(c, flusher, "end", strconv.FormatInt(initial.UpdatedAt, 10), gin.H{"task_id": initial.Id, "status": initial.Status})
		return
	}
	lastLiveSeq := int64(0)
	if liveSnap != nil && liveSnap.Seq > 0 {
		lastLiveSeq = liveSnap.Seq
		if !astraAgentWriteSSE(c, flusher, "live_snapshot", strconv.FormatInt(liveSnap.Seq, 10), astraAgentLiveSnapshotDTO(id, liveSnap)) {
			return
		}
	}

	lastBeat := time.Now()
	lastEventId := model.LatestAstraAgentTaskEventId(id)
	ticker := time.NewTicker(astraAgentStreamPollInterval)
	defer ticker.Stop()
	eventTicker := time.NewTicker(astraAgentStreamEventPollInterval)
	defer eventTicker.Stop()
	maybeBeat := func() bool {
		if time.Since(lastBeat) < astraAgentStreamHeartbeatInterval {
			return true
		}
		if _, err := fmt.Fprint(c.Writer, ": ping\n\n"); err != nil {
			return false
		}
		flusher.Flush()
		lastBeat = time.Now()
		return true
	}
	drainLive := func() bool {
		for i := 0; i < 256; i++ {
			select {
			case ev := <-liveCh:
				if ev.Seq > lastLiveSeq {
					lastLiveSeq = ev.Seq
					if !astraAgentWriteSSE(c, flusher, "live", strconv.FormatInt(ev.Seq, 10), ev) {
						return false
					}
				}
			default:
				return true
			}
		}
		return true
	}
	for {
		reconcile := false
		select {
		case <-c.Request.Context().Done():
			return
		case ev := <-liveCh:
			if ev.Seq > lastLiveSeq {
				lastLiveSeq = ev.Seq
				if !astraAgentWriteSSE(c, flusher, "live", strconv.FormatInt(ev.Seq, 10), ev) {
					return
				}
			}
			continue
		case <-events:
			reconcile = true
		case <-eventTicker.C:
			if eid := model.LatestAstraAgentTaskEventId(id); eid > lastEventId {
				lastEventId = eid
				reconcile = true
			}
		case <-ticker.C:
			reconcile = true
		}
		if !reconcile {
			if !maybeBeat() {
				return
			}
			continue
		}
		// 对账发 step/status 前先把已到达的 token 增量发完，避免 step 事件抢在模型增量前面导致前端短暂闪烁。
		if !drainLive() {
			return
		}
		t, err := astraAgentStreamLoadTask(id, userId)
		if err != nil || t == nil {
			_ = astraAgentWriteSSE(c, flusher, "error", "", gin.H{"task_id": id, "message": "任务读取失败"})
			return
		}
		curSteps := astraAgentParseSteps(t)
		if len(curSteps) > lastStepCount {
			for _, s := range curSteps[lastStepCount:] {
				if !astraAgentWriteSSE(c, flusher, "step", strconv.Itoa(s.Index), gin.H{"task_id": t.Id, "step": s}) {
					return
				}
			}
			lastStepCount = len(curSteps)
		}
		if t.PlanJson != lastPlanJSON {
			lastPlanJSON = t.PlanJson
			if !astraAgentWriteSSE(c, flusher, "plan", strconv.FormatInt(t.UpdatedAt, 10), gin.H{"task_id": t.Id, "plan": astraAgentParsePlanItems(t.PlanJson)}) {
				return
			}
		}
		for _, a := range astraAgentParseArtifacts(t) {
			if prevSize, seen := seenArts[a.Name]; seen && prevSize == a.Size {
				continue
			}
			seenArts[a.Name] = a.Size
			if !astraAgentWriteSSE(c, flusher, "artifact", strconv.Itoa(a.Step), gin.H{"task_id": t.Id, "artifact": a}) {
				return
			}
		}
		if t.Status != lastStatus {
			lastStatus = t.Status
			statusData := gin.H{
				"task_id":     t.Id,
				"status":      t.Status,
				"step_count":  t.StepCount,
				"cost_quota":  t.CostQuota,
				"error":       t.Error,
				"result":      t.Result,
				"plan":        astraAgentParsePlanItems(t.PlanJson),
				"can_resume":  astraAgentTaskCanResume(t),
				"trace":       astraAgentTraceSummary(t, astraAgentParseSteps(t)),
				"finished_at": t.FinishedAt,
				"updated_at":  t.UpdatedAt,
			}
			if t.Status == "waiting_approval" {
				if pa := astraAgentPendingApprovalFromTask(t); pa != nil {
					statusData["pending_approval"] = astraAgentPendingApprovalDTO(pa)
				}
			}
			if !astraAgentWriteSSE(c, flusher, "status", strconv.FormatInt(t.UpdatedAt, 10), statusData) {
				return
			}
			if t.Status == "waiting_approval" {
				if pa := astraAgentPendingApprovalFromTask(t); pa != nil {
					if !astraAgentWriteSSE(c, flusher, "approval_required", strconv.FormatInt(t.UpdatedAt, 10), gin.H{
						"task_id":  t.Id,
						"approval": astraAgentPendingApprovalDTO(pa),
					}) {
						return
					}
				}
			}
		}
		if astraAgentTaskTerminal(t.Status) {
			astraAgentLiveClear(id)
			_ = astraAgentWriteSSE(c, flusher, "end", strconv.FormatInt(t.UpdatedAt, 10), gin.H{"task_id": t.Id, "status": t.Status})
			return
		}
		if !maybeBeat() {
			return
		}
	}
}
