package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Agent Client Protocol (ACP) server over stdio. Editors such as Zed speak
// JSON-RPC 2.0 newline-delimited messages to `astra-agent acp`; each session
// creates normal Astra Agent tasks through the existing REST API and streams
// progress back as session/update notifications.

type acpBackend interface {
	CreateTask(ctx context.Context, prompt, cwd string) (int, error)
	GetTask(ctx context.Context, id int) (*cliTask, error)
	StopTask(ctx context.Context, id int) error
}

type acpBackendError struct {
	Code    int
	Message string
}

type acpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type acpSession struct {
	id     string
	cwd    string
	mu     sync.Mutex
	cancel context.CancelFunc
	active bool
}

func (s *acpSession) begin(ctx context.Context) (context.Context, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active {
		return nil, false
	}
	pctx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.active = true
	return pctx, true
}

func (s *acpSession) abort() {
	s.mu.Lock()
	cancel := s.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *acpSession) finish() {
	s.mu.Lock()
	if s.cancel != nil {
		s.cancel()
	}
	s.cancel = nil
	s.active = false
	s.mu.Unlock()
}

type acpServer struct {
	backend       acpBackend
	pollInterval  time.Duration
	promptTimeout time.Duration
	writeMu       sync.Mutex
	out           io.Writer
	mu            sync.Mutex
	sessions      map[string]*acpSession
	nextSessionID atomic.Int64
	wg            sync.WaitGroup
}

func newACPServer(backend acpBackend, out io.Writer) *acpServer {
	return &acpServer{
		backend:      backend,
		pollInterval: 400 * time.Millisecond,
		out:          out,
		sessions:     map[string]*acpSession{},
	}
}

func (s *acpServer) writeMessage(v any) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.out.Write(append(raw, '\n'))
	return err
}

func (s *acpServer) writeResult(id json.RawMessage, result any) {
	if len(id) == 0 {
		return
	}
	_ = s.writeMessage(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func (s *acpServer) writeError(id json.RawMessage, code int, message string) {
	if len(id) == 0 {
		return
	}
	_ = s.writeMessage(map[string]any{
		"jsonrpc": "2.0", "id": id,
		"error": map[string]any{"code": code, "message": message},
	})
}

func (s *acpServer) notify(method string, params any) {
	_ = s.writeMessage(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

func (s *acpServer) sessionUpdate(sessionID string, update map[string]any) {
	s.notify("session/update", map[string]any{"sessionId": sessionID, "update": update})
}

func (s *acpServer) textChunk(sessionID, text string) {
	for _, chunk := range splitRunes(text, 2000) {
		if strings.TrimSpace(chunk) == "" {
			continue
		}
		s.sessionUpdate(sessionID, map[string]any{
			"sessionUpdate": "agent_message_chunk",
			"content":       map[string]any{"type": "text", "text": chunk},
		})
	}
}

func splitRunes(text string, n int) []string {
	if n <= 0 || len(text) == 0 {
		return []string{text}
	}
	runes := []rune(text)
	if len(runes) <= n {
		return []string{text}
	}
	out := make([]string, 0, (len(runes)+n-1)/n)
	for len(runes) > 0 {
		end := n
		if len(runes) < end {
			end = len(runes)
		}
		out = append(out, string(runes[:end]))
		runes = runes[end:]
	}
	return out
}

// Serve processes newline-delimited JSON-RPC messages until input reaches EOF
// and all in-flight prompts have finished.
func (s *acpServer) Serve(in io.Reader, out io.Writer) error {
	if out != nil {
		s.out = out
	}
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		s.HandleMessage(append([]byte(nil), line...))
	}
	err := scanner.Err()
	s.wg.Wait()
	return err
}

func (s *acpServer) HandleMessage(raw []byte) {
	var req acpRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		s.writeError(json.RawMessage("null"), -32700, "parse error")
		return
	}
	if req.Method == "" {
		// Responses to server-initiated requests are ignored today.
		return
	}
	if len(req.ID) == 0 || string(req.ID) == "null" {
		s.handleNotification(req)
		return
	}
	s.handleRequest(req)
}

func (s *acpServer) handleNotification(req acpRequest) {
	switch req.Method {
	case "session/cancel":
		var p struct {
			SessionID string `json:"sessionId"`
		}
		if json.Unmarshal(req.Params, &p) == nil {
			if sess := s.lookupSession(p.SessionID); sess != nil {
				sess.abort()
			}
		}
	case "initialized":
		// Client acknowledgement after initialize; nothing to do.
	}
}

func (s *acpServer) lookupSession(id string) *acpSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[strings.TrimSpace(id)]
}

func (s *acpServer) handleRequest(req acpRequest) {
	switch req.Method {
	case "initialize":
		s.writeResult(req.ID, map[string]any{
			"protocolVersion": 1,
			"agentCapabilities": map[string]any{
				"loadSession": false,
				"promptCapabilities": map[string]any{
					"image":           false,
					"audio":           false,
					"embeddedContext": true,
				},
			},
			"authMethods": []any{},
		})
	case "authenticate":
		// Authentication is handled by astra-agent's stored token; accept as no-op.
		s.writeResult(req.ID, map[string]any{})
	case "session/new":
		var p struct {
			CWD        string `json:"cwd"`
			McpServers []any  `json:"mcpServers"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			s.writeError(req.ID, -32602, "invalid params")
			return
		}
		p.CWD = strings.TrimSpace(p.CWD)
		if p.CWD == "" {
			s.writeError(req.ID, -32602, "cwd is required")
			return
		}
		id := fmt.Sprintf("sess_%d", s.nextSessionID.Add(1))
		sess := &acpSession{id: id, cwd: p.CWD}
		s.mu.Lock()
		s.sessions[id] = sess
		s.mu.Unlock()
		s.writeResult(req.ID, map[string]any{"sessionId": id})
	case "session/prompt":
		var p struct {
			SessionID string `json:"sessionId"`
			Prompt    []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"prompt"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			s.writeError(req.ID, -32602, "invalid params")
			return
		}
		sess := s.lookupSession(p.SessionID)
		if sess == nil {
			s.writeError(req.ID, -32602, "unknown sessionId")
			return
		}
		var parts []string
		for _, block := range p.Prompt {
			if block.Type == "text" {
				if t := strings.TrimSpace(block.Text); t != "" {
					parts = append(parts, t)
				}
			} else if block.Type == "resource" || block.Type == "resource_link" {
				// Embedded resources are represented only as text content by clients
				// that support embeddedContext; ignore empty blocks.
				continue
			}
		}
		prompt := strings.TrimSpace(strings.Join(parts, "\n\n"))
		if prompt == "" {
			s.writeError(req.ID, -32602, "prompt must contain a text block")
			return
		}
		pctx, ok := sess.begin(context.Background())
		if !ok {
			s.writeError(req.ID, -32000, "session already has an active prompt")
			return
		}
		if s.promptTimeout > 0 {
			var cancel context.CancelFunc
			pctx, cancel = context.WithTimeout(pctx, s.promptTimeout)
			go func() {
				<-pctx.Done()
				if errors.Is(pctx.Err(), context.DeadlineExceeded) {
					cancel()
				}
			}()
		}
		idCopy := append(json.RawMessage(nil), req.ID...)
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.runPrompt(pctx, idCopy, sess, prompt)
		}()
	case "session/load":
		s.writeError(req.ID, -32601, "session/load is not supported")
	default:
		s.writeError(req.ID, -32601, "method not found: "+req.Method)
	}
}

func (s *acpServer) runPrompt(ctx context.Context, reqID json.RawMessage, sess *acpSession, prompt string) {
	defer sess.finish()
	taskID, err := s.backend.CreateTask(ctx, prompt, sess.cwd)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			s.writeResult(reqID, map[string]any{"stopReason": "cancelled"})
			return
		}
		s.writeError(reqID, -32603, "failed to create task: "+err.Error())
		return
	}

	interval := s.pollInterval
	if interval <= 0 {
		interval = 200 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	sentSteps := 0
	waiting := false
	for {
		task, err := s.backend.GetTask(ctx, taskID)
		if err == nil {
			if waiting {
				waiting = false
			}
			for i := sentSteps; i < len(task.Steps); i++ {
				step := task.Steps[i]
				s.sessionUpdate(sess.id, map[string]any{
					"sessionUpdate": "tool_call",
					"toolCallId":    fmt.Sprintf("task-%d-step-%d", taskID, i),
					"title":         acpStepTitle(step),
					"kind":          "execute",
					"status":        "completed",
					"content": []any{map[string]any{
						"type": "content",
						"content": map[string]any{
							"type": "text",
							"text": maxRunes(strings.TrimSpace(step.Output), 2000),
						},
					}},
				})
			}
			sentSteps = len(task.Steps)
			switch task.Status {
			case "done":
				if strings.TrimSpace(task.Result) != "" {
					s.textChunk(sess.id, strings.TrimSpace(task.Result))
				}
				s.writeResult(reqID, map[string]any{"stopReason": "end_turn"})
				return
			case "failed", "stopped":
				msg := strings.TrimSpace(task.Error)
				if msg == "" {
					msg = "任务未成功完成"
				}
				s.textChunk(sess.id, "任务失败："+msg)
				s.writeResult(reqID, map[string]any{"stopReason": "refusal"})
				return
			case "waiting_approval":
				if !waiting {
					waiting = true
					s.textChunk(sess.id, "任务正在等待人工审批，请在 Astra 网页端或执行 astra-agent approve 后继续。")
				}
				s.writeResult(reqID, map[string]any{"stopReason": "refusal"})
				return
			}
		} else if ctx.Err() != nil {
			s.stopTask(taskID)
			s.writeResult(reqID, map[string]any{"stopReason": "cancelled"})
			return
		}
		select {
		case <-ctx.Done():
			s.stopTask(taskID)
			s.writeResult(reqID, map[string]any{"stopReason": "cancelled"})
			return
		case <-ticker.C:
		}
	}
}

func (s *acpServer) stopTask(taskID int) {
	if taskID <= 0 {
		return
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.backend.StopTask(stopCtx, taskID)
}

func acpStepTitle(step cliStep) string {
	title := strings.TrimSpace(step.Action)
	input := strings.TrimSpace(step.Input)
	if input == "" {
		input = strings.TrimSpace(step.Thought)
	}
	if input != "" {
		if title != "" {
			title += ": "
		}
		title += maxRunes(oneLine(input), 100)
	}
	if title == "" {
		title = "step " + strconv.Itoa(step.Index)
	}
	s := []rune(title)
	if len(s) > 120 {
		title = string(s[:120])
	}
	return title
}

type acpHTTPBackend struct {
	cfg        cliConfig
	projectID  int
	mode       string
	maxCost    float64
	model      string
	group      string
	metaLoaded bool
	metaMu     sync.Mutex
}

func (b *acpHTTPBackend) loadDefaults(ctx context.Context) error {
	if isCIToken(b.cfg) || (strings.TrimSpace(b.model) != "" && strings.TrimSpace(b.group) != "") {
		return nil
	}
	b.metaMu.Lock()
	defer b.metaMu.Unlock()
	if b.metaLoaded {
		return nil
	}
	var meta struct {
		DefaultModel string `json:"default_model"`
		DefaultGroup string `json:"default_group"`
	}
	if err := apiRequest(b.cfg, http.MethodGet, "/api/astra/agent/cli/info", nil, &meta); err != nil {
		return fmt.Errorf("读取默认模型配置失败：%w", err)
	}
	if strings.TrimSpace(b.model) == "" {
		b.model = meta.DefaultModel
	}
	if strings.TrimSpace(b.group) == "" {
		b.group = meta.DefaultGroup
	}
	b.metaLoaded = true
	return nil
}

func (b *acpHTTPBackend) CreateTask(ctx context.Context, prompt, cwd string) (int, error) {
	if err := b.loadDefaults(ctx); err != nil {
		return 0, err
	}
	title := "ACP: " + maxRunes(oneLine(prompt), 60)
	if cwd != "" {
		title += " · " + maxRunes(cwd, 40)
	}
	body := map[string]any{
		"prompt": prompt, "model": strings.TrimSpace(b.model), "group": strings.TrimSpace(b.group),
		"permission_mode": b.mode, "title": title, "confirmed": true,
		"max_cost": b.maxCost, "project_id": b.projectID,
	}
	var task cliTask
	if err := apiRequest(b.cfg, http.MethodPost, tasksBasePath(b.cfg), body, &task); err != nil {
		return 0, err
	}
	if task.ID <= 0 {
		return 0, errors.New("服务器未返回任务 ID")
	}
	return task.ID, nil
}

func (b *acpHTTPBackend) GetTask(ctx context.Context, id int) (*cliTask, error) {
	return getTask(b.cfg, id)
}

func (b *acpHTTPBackend) StopTask(ctx context.Context, id int) error {
	return apiRequest(b.cfg, http.MethodPost, fmt.Sprintf("%s/%d/stop", tasksBasePath(b.cfg), id), map[string]any{}, nil)
}

func cmdACP(args []string) error {
	fs := flag.NewFlagSet("acp", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	projectID := fs.Int("project", 0, "绑定到项目工作区 ID（可选）")
	modelName := fs.String("model", "", "模型名称（留空使用服务器默认）")
	group := fs.String("group", "", "模型分组（留空使用服务器默认）")
	mode := fs.String("mode", "build", "权限模式：plan / edit / build / guarded / yolo")
	maxCost := fs.Float64("max-cost", 0, "单任务金额上限（元，0 表示服务端默认）")
	timeoutSec := fs.Int("timeout", 1800, "单次 session/prompt 的最长秒数")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg := loadConfig()
	if cfg.Token == "" {
		return errors.New("尚未登录，请先运行 astra-agent login，或设置 ASTRA_AGENT_TOKEN")
	}
	backend := &acpHTTPBackend{cfg: cfg, projectID: *projectID, mode: strings.TrimSpace(*mode), maxCost: *maxCost, model: *modelName, group: *group}
	if backend.mode == "" {
		backend.mode = "build"
	}
	server := newACPServer(backend, os.Stdout)
	if *timeoutSec > 0 {
		server.promptTimeout = time.Duration(*timeoutSec) * time.Second
	}
	return server.Serve(os.Stdin, os.Stdout)
}
