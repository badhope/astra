package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// 可覆盖变量便于单测；生产以 Worker 事件总线唤醒对账，另有 3s DB 兜底对账与 12s 心跳。
var (
	xjAgentStreamLoadTask          = func(id, userId int) (*model.XjAgentTask, error) { return model.GetXjAgentTask(id, userId) }
	xjAgentStreamPollInterval      = 3 * time.Second
	xjAgentStreamEventPollInterval = 500 * time.Millisecond
	xjAgentStreamHeartbeatInterval = 12 * time.Second
)

// ---------- Worker 事件总线（进程内唤醒 SSE，减少轮询延迟与 DB 压力） ----------
type xjAgentEventHub struct {
	mu   sync.Mutex
	subs map[int]map[chan struct{}]struct{}
}

var xjAgentEventsHub = &xjAgentEventHub{subs: map[int]map[chan struct{}]struct{}{}}

func xjAgentEventSubscribe(taskId int) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	xjAgentEventsHub.mu.Lock()
	if xjAgentEventsHub.subs[taskId] == nil {
		xjAgentEventsHub.subs[taskId] = map[chan struct{}]struct{}{}
	}
	xjAgentEventsHub.subs[taskId][ch] = struct{}{}
	xjAgentEventsHub.mu.Unlock()
	return ch, func() {
		xjAgentEventsHub.mu.Lock()
		if m := xjAgentEventsHub.subs[taskId]; m != nil {
			delete(m, ch)
			if len(m) == 0 {
				delete(xjAgentEventsHub.subs, taskId)
			}
		}
		xjAgentEventsHub.mu.Unlock()
	}
}

// xjAgentEventPublish 通知该任务的所有 SSE 订阅者立即对账，并写入 DB 事件表供其他实例感知；
// DB 始终是唯一事实来源。
func xjAgentEventPublish(taskId int) {
	if taskId <= 0 {
		return
	}
	model.PublishXjAgentTaskEvent(taskId)
	xjAgentEventsHub.mu.Lock()
	defer xjAgentEventsHub.mu.Unlock()
	for ch := range xjAgentEventsHub.subs[taskId] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// ---------- 真流式模型输出总线（进程内）：模型 token / 工具参数增量实时推送 ----------
// Worker 调模型时由上游 SSE 增量解析后写入这里；任务级 SSE 连接直接订阅，无需等步骤落库。
type xjAgentLiveTool struct {
	Index     int    `json:"index"`
	ID        string `json:"id,omitempty"`
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
}

type xjAgentLiveUsage struct {
	PromptTokens     int `json:"prompt_tokens,omitempty"`
	CompletionTokens int `json:"completion_tokens,omitempty"`
	CachedTokens     int `json:"cached_tokens,omitempty"`
}

type xjAgentLiveEvent struct {
	Seq            int64             `json:"seq"`
	TaskID         int               `json:"task_id"`
	Type           string            `json:"type"` // model_start | delta | model_done
	Step           int               `json:"step,omitempty"`
	Model          string            `json:"model,omitempty"`
	Channel        string            `json:"channel,omitempty"` // reasoning | content | tool
	Text           string            `json:"text,omitempty"`
	ToolIndex      int               `json:"tool_index,omitempty"`
	ToolID         string            `json:"tool_id,omitempty"`
	ToolName       string            `json:"tool_name,omitempty"`
	DurationMs     int64             `json:"duration_ms,omitempty"`
	ContentChars   int               `json:"content_chars,omitempty"`
	ReasoningChars int               `json:"reasoning_chars,omitempty"`
	ToolCalls      int               `json:"tool_calls,omitempty"`
	Usage          *xjAgentLiveUsage `json:"usage,omitempty"`
}

type xjAgentLiveState struct {
	Seq       int64
	TaskID    int
	Step      int
	Model     string
	Content   string
	Reasoning string
	Tools     map[int]*xjAgentLiveTool
	Done      bool
}

type xjAgentLiveHub struct {
	mu     sync.Mutex
	seq    int64
	states map[int]*xjAgentLiveState
	subs   map[int]map[chan xjAgentLiveEvent]struct{}
}

var xjAgentLivesHub = &xjAgentLiveHub{states: map[int]*xjAgentLiveState{}, subs: map[int]map[chan xjAgentLiveEvent]struct{}{}}

func xjAgentLiveCopyState(st *xjAgentLiveState) *xjAgentLiveState {
	if st == nil {
		return nil
	}
	cp := *st
	cp.Tools = make(map[int]*xjAgentLiveTool, len(st.Tools))
	for k, v := range st.Tools {
		if v == nil {
			continue
		}
		t := *v
		cp.Tools[k] = &t
	}
	return &cp
}

func xjAgentLiveBroadcastLocked(taskId int, ev xjAgentLiveEvent) {
	for ch := range xjAgentLivesHub.subs[taskId] {
		select {
		case ch <- ev:
		default:
			// 慢消费者不阻塞 Worker；其仍可通过 step/status 对账拿到最终结果。
		}
	}
}

func xjAgentLiveModelStart(taskId, step int, modelName string) {
	if taskId <= 0 {
		return
	}
	h := xjAgentLivesHub
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seq++
	st := &xjAgentLiveState{Seq: h.seq, TaskID: taskId, Step: step, Model: modelName, Tools: map[int]*xjAgentLiveTool{}}
	h.states[taskId] = st
	xjAgentLiveBroadcastLocked(taskId, xjAgentLiveEvent{Seq: h.seq, TaskID: taskId, Type: "model_start", Step: step, Model: modelName})
}

func xjAgentLiveDelta(taskId, step int, channel, text string, toolIndex int, toolName, toolID string) {
	if taskId <= 0 {
		return
	}
	if text == "" && !(channel == "tool" && (toolName != "" || toolID != "")) {
		return
	}
	h := xjAgentLivesHub
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.states[taskId]
	if st == nil || st.Step != step {
		// 丢失 start（例如服务重启或直接调用）时自动补一个状态，保证增量仍可见。
		h.seq++
		st = &xjAgentLiveState{Seq: h.seq, TaskID: taskId, Step: step, Tools: map[int]*xjAgentLiveTool{}}
		h.states[taskId] = st
	}
	h.seq++
	st.Seq = h.seq
	st.Done = false
	switch channel {
	case "reasoning":
		st.Reasoning = xjAgentLiveCapText(st.Reasoning + text)
	case "content":
		st.Content = xjAgentLiveCapText(st.Content + text)
	case "tool":
		t := st.Tools[toolIndex]
		if t == nil {
			t = &xjAgentLiveTool{Index: toolIndex}
			st.Tools[toolIndex] = t
		}
		if toolID != "" {
			t.ID = toolID
		}
		if toolName != "" {
			t.Name = toolName
		}
		if text != "" {
			t.Arguments = xjAgentLiveCapText(t.Arguments + text)
		}
	}
	xjAgentLiveBroadcastLocked(taskId, xjAgentLiveEvent{
		Seq: h.seq, TaskID: taskId, Type: "delta", Step: step, Model: st.Model, Channel: channel, Text: text,
		ToolIndex: toolIndex, ToolID: toolID, ToolName: toolName,
	})
}

func xjAgentLiveCapText(s string) string {
	const max = 64000
	if len(s) <= max {
		return s
	}
	return "…（前文省略）…\n" + s[len(s)-max:]
}

func xjAgentLiveModelDone(taskId, step int, modelName string, resp *xjAgentModelResponse, durationMs int64) {
	if taskId <= 0 || resp == nil {
		return
	}
	h := xjAgentLivesHub
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seq++
	st := h.states[taskId]
	if st == nil || st.Step != step {
		st = &xjAgentLiveState{Seq: h.seq, TaskID: taskId, Step: step, Model: modelName, Tools: map[int]*xjAgentLiveTool{}}
		h.states[taskId] = st
	}
	st.Seq = h.seq
	st.Done = true
	ev := xjAgentLiveEvent{
		Seq: h.seq, TaskID: taskId, Type: "model_done", Step: step, Model: modelName,
		DurationMs: durationMs, ContentChars: len(resp.Content), ReasoningChars: len(resp.Reasoning),
		ToolCalls: len(resp.ToolCalls),
	}
	if resp.Usage.PromptTokens != 0 || resp.Usage.CompletionTokens != 0 || resp.Usage.CachedTokens != 0 {
		ev.Usage = &xjAgentLiveUsage{PromptTokens: resp.Usage.PromptTokens, CompletionTokens: resp.Usage.CompletionTokens, CachedTokens: resp.Usage.CachedTokens}
	}
	xjAgentLiveBroadcastLocked(taskId, ev)
}

func xjAgentLiveSubscribe(taskId int) (<-chan xjAgentLiveEvent, *xjAgentLiveState, func()) {
	ch := make(chan xjAgentLiveEvent, 1024)
	h := xjAgentLivesHub
	h.mu.Lock()
	if h.subs[taskId] == nil {
		h.subs[taskId] = map[chan xjAgentLiveEvent]struct{}{}
	}
	h.subs[taskId][ch] = struct{}{}
	snap := xjAgentLiveCopyState(h.states[taskId])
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

func xjAgentLiveClear(taskId int) {
	if taskId <= 0 {
		return
	}
	h := xjAgentLivesHub
	h.mu.Lock()
	delete(h.states, taskId)
	h.mu.Unlock()
}

func xjAgentLiveSnapshotDTO(taskId int, st *xjAgentLiveState) gin.H {
	if st == nil {
		return gin.H{"task_id": taskId, "seq": 0, "step": 0, "content": "", "reasoning": "", "tools": []xjAgentLiveTool{}}
	}
	tools := make([]xjAgentLiveTool, 0, len(st.Tools))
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

func xjAgentParseSteps(t *model.XjAgentTask) []xjAgentStep {
	steps := []xjAgentStep{}
	if t != nil && t.StepsJson != "" {
		_ = json.Unmarshal([]byte(t.StepsJson), &steps)
	}
	return steps
}

func xjAgentParseArtifacts(t *model.XjAgentTask) []xjAgentArtifact {
	arts := []xjAgentArtifact{}
	if t != nil && t.ArtifactsJson != "" {
		_ = json.Unmarshal([]byte(t.ArtifactsJson), &arts)
	}
	return arts
}

func xjAgentTaskTerminal(status string) bool {
	return status == "done" || status == "failed" || status == "stopped"
}

func xjAgentWriteSSE(c *gin.Context, flusher http.Flusher, event, id string, data any) bool {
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

// XjAgentStreamTask 任务级 SSE（对齐 Codex app-server / ZCode stream-json 的事件流思路）：
// 连接后先发 snapshot，再增量推送 step / artifact / status / approval_required，终态发 end 并关闭；
// 断线重连重新拿 snapshot。Worker 每次持久化后通过进程内事件总线唤醒 SSE 对账，3s 兜底防漏。
func XjAgentStreamTask(c *gin.Context) {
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
	initial, err := xjAgentStreamLoadTask(id, userId)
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
	events, unsub := xjAgentEventSubscribe(id)
	defer unsub()
	liveCh, liveSnap, liveUnsub := xjAgentLiveSubscribe(id)
	defer liveUnsub()
	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache, no-transform")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)
	flusher.Flush()

	if !xjAgentWriteSSE(c, flusher, "snapshot", strconv.FormatInt(initial.UpdatedAt, 10), xjTaskDTO(initial, true)) {
		return
	}
	lastStepCount := len(xjAgentParseSteps(initial))
	lastStatus := initial.Status
	lastPlanJSON := initial.PlanJson
	seenArts := map[string]int64{}
	for _, a := range xjAgentParseArtifacts(initial) {
		seenArts[a.Name] = a.Size
	}
	if xjAgentTaskTerminal(initial.Status) {
		xjAgentLiveClear(id)
		_ = xjAgentWriteSSE(c, flusher, "end", strconv.FormatInt(initial.UpdatedAt, 10), gin.H{"task_id": initial.Id, "status": initial.Status})
		return
	}
	lastLiveSeq := int64(0)
	if liveSnap != nil && liveSnap.Seq > 0 {
		lastLiveSeq = liveSnap.Seq
		if !xjAgentWriteSSE(c, flusher, "live_snapshot", strconv.FormatInt(liveSnap.Seq, 10), xjAgentLiveSnapshotDTO(id, liveSnap)) {
			return
		}
	}

	lastBeat := time.Now()
	lastEventId := model.LatestXjAgentTaskEventId(id)
	ticker := time.NewTicker(xjAgentStreamPollInterval)
	defer ticker.Stop()
	eventTicker := time.NewTicker(xjAgentStreamEventPollInterval)
	defer eventTicker.Stop()
	maybeBeat := func() bool {
		if time.Since(lastBeat) < xjAgentStreamHeartbeatInterval {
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
					if !xjAgentWriteSSE(c, flusher, "live", strconv.FormatInt(ev.Seq, 10), ev) {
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
				if !xjAgentWriteSSE(c, flusher, "live", strconv.FormatInt(ev.Seq, 10), ev) {
					return
				}
			}
			continue
		case <-events:
			reconcile = true
		case <-eventTicker.C:
			if eid := model.LatestXjAgentTaskEventId(id); eid > lastEventId {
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
		t, err := xjAgentStreamLoadTask(id, userId)
		if err != nil || t == nil {
			_ = xjAgentWriteSSE(c, flusher, "error", "", gin.H{"task_id": id, "message": "任务读取失败"})
			return
		}
		curSteps := xjAgentParseSteps(t)
		if len(curSteps) > lastStepCount {
			for _, s := range curSteps[lastStepCount:] {
				if !xjAgentWriteSSE(c, flusher, "step", strconv.Itoa(s.Index), gin.H{"task_id": t.Id, "step": s}) {
					return
				}
			}
			lastStepCount = len(curSteps)
		}
		if t.PlanJson != lastPlanJSON {
			lastPlanJSON = t.PlanJson
			if !xjAgentWriteSSE(c, flusher, "plan", strconv.FormatInt(t.UpdatedAt, 10), gin.H{"task_id": t.Id, "plan": xjAgentParsePlanItems(t.PlanJson)}) {
				return
			}
		}
		for _, a := range xjAgentParseArtifacts(t) {
			if prevSize, seen := seenArts[a.Name]; seen && prevSize == a.Size {
				continue
			}
			seenArts[a.Name] = a.Size
			if !xjAgentWriteSSE(c, flusher, "artifact", strconv.Itoa(a.Step), gin.H{"task_id": t.Id, "artifact": a}) {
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
				"plan":        xjAgentParsePlanItems(t.PlanJson),
				"can_resume":  xjAgentTaskCanResume(t),
				"trace":       xjAgentTraceSummary(t, xjAgentParseSteps(t)),
				"finished_at": t.FinishedAt,
				"updated_at":  t.UpdatedAt,
			}
			if t.Status == "waiting_approval" {
				if pa := xjAgentPendingApprovalFromTask(t); pa != nil {
					statusData["pending_approval"] = xjAgentPendingApprovalDTO(pa)
				}
			}
			if !xjAgentWriteSSE(c, flusher, "status", strconv.FormatInt(t.UpdatedAt, 10), statusData) {
				return
			}
			if t.Status == "waiting_approval" {
				if pa := xjAgentPendingApprovalFromTask(t); pa != nil {
					if !xjAgentWriteSSE(c, flusher, "approval_required", strconv.FormatInt(t.UpdatedAt, 10), gin.H{
						"task_id":  t.Id,
						"approval": xjAgentPendingApprovalDTO(pa),
					}) {
						return
					}
				}
			}
		}
		if xjAgentTaskTerminal(t.Status) {
			xjAgentLiveClear(id)
			_ = xjAgentWriteSSE(c, flusher, "end", strconv.FormatInt(t.UpdatedAt, 10), gin.H{"task_id": t.Id, "status": t.Status})
			return
		}
		if !maybeBeat() {
			return
		}
	}
}
