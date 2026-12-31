package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
)

type fakeACPBackend struct {
	mu        sync.Mutex
	gets      int
	blockGet  bool
	created   []string
	createdCW []string
	stopped   []int
}

func (f *fakeACPBackend) CreateTask(ctx context.Context, prompt, cwd string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.created = append(f.created, prompt)
	f.createdCW = append(f.createdCW, cwd)
	return 42, nil
}

func (f *fakeACPBackend) GetTask(ctx context.Context, id int) (*cliTask, error) {
	if f.blockGet {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gets++
	if f.gets == 1 {
		return &cliTask{ID: id, Status: "running", Steps: []cliStep{{Index: 1, Action: "run_command", Input: "go test ./...", Output: "ok"}}}, nil
	}
	return &cliTask{ID: id, Status: "done", Result: "修复已完成", Steps: []cliStep{{Index: 1, Action: "run_command", Input: "go test ./...", Output: "ok"}}}, nil
}

func (f *fakeACPBackend) StopTask(ctx context.Context, id int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = append(f.stopped, id)
	return nil
}

func decodeLines(t *testing.T, raw string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("invalid JSON-RPC line %q: %v", line, err)
		}
		out = append(out, m)
	}
	return out
}

func findResponse(t *testing.T, msgs []map[string]any, id float64) map[string]any {
	t.Helper()
	for _, m := range msgs {
		if v, ok := m["id"].(float64); ok && v == id {
			return m
		}
	}
	t.Fatalf("response id %v not found in %#v", id, msgs)
	return nil
}

func TestACPInitializeNewPromptEndToEnd(t *testing.T) {
	backend := &fakeACPBackend{}
	srv := newACPServer(backend, nil)
	srv.pollInterval = 2
	srv.promptTimeout = 5_000_000_000
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{}}}`,
		`{"jsonrpc":"2.0","method":"initialized","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"session/new","params":{"cwd":"/repo/demo","mcpServers":[]}}`,
		`{"jsonrpc":"2.0","id":3,"method":"session/prompt","params":{"sessionId":"sess_1","prompt":[{"type":"text","text":"修复登录 bug"}]}}`,
	}, "\n") + "\n"
	var out strings.Builder
	if err := srv.Serve(strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	msgs := decodeLines(t, out.String())
	init := findResponse(t, msgs, 1)
	result := init["result"].(map[string]any)
	if result["protocolVersion"].(float64) != 1 {
		t.Fatalf("protocolVersion = %v", result["protocolVersion"])
	}
	if _, ok := result["agentCapabilities"].(map[string]any); !ok {
		t.Fatalf("missing agentCapabilities: %#v", result)
	}
	newResp := findResponse(t, msgs, 2)
	if got := newResp["result"].(map[string]any)["sessionId"]; got != "sess_1" {
		t.Fatalf("sessionId = %v", got)
	}
	// Collect session/update notifications in order: step tool_call, then final text chunk.
	var kinds, texts []string
	for _, m := range msgs {
		if m["method"] != "session/update" {
			continue
		}
		update := m["params"].(map[string]any)["update"].(map[string]any)
		kinds = append(kinds, update["sessionUpdate"].(string))
		if c, ok := update["content"].(map[string]any); ok {
			if txt, ok := c["text"].(string); ok {
				texts = append(texts, txt)
			}
		}
	}
	if len(kinds) < 2 || kinds[0] != "tool_call" || kinds[len(kinds)-1] != "agent_message_chunk" {
		t.Fatalf("unexpected updates: kinds=%v texts=%v", kinds, texts)
	}
	if !strings.Contains(strings.Join(texts, ""), "修复已完成") {
		t.Fatalf("missing final result chunk: %v", texts)
	}
	promptResp := findResponse(t, msgs, 3)
	if promptResp["result"].(map[string]any)["stopReason"] != "end_turn" {
		t.Fatalf("stopReason = %#v", promptResp["result"])
	}
	backend.mu.Lock()
	defer backend.mu.Unlock()
	if len(backend.created) != 1 || backend.created[0] != "修复登录 bug" || backend.createdCW[0] != "/repo/demo" {
		t.Fatalf("created=%v cwd=%v", backend.created, backend.createdCW)
	}
}

func TestACPCancelAndErrors(t *testing.T) {
	backend := &fakeACPBackend{blockGet: true}
	srv := newACPServer(backend, nil)
	srv.pollInterval = 2
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"unknown/method","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"session/new","params":{"cwd":""}}`,
		`{"jsonrpc":"2.0","id":3,"method":"session/new","params":{"cwd":"/repo/demo"}}`,
		`{"jsonrpc":"2.0","id":4,"method":"session/prompt","params":{"sessionId":"sess_1","prompt":[{"type":"text","text":"长任务"}]}}`,
		`{"jsonrpc":"2.0","method":"session/cancel","params":{"sessionId":"sess_1"}}`,
		`{"jsonrpc":"2.0","id":5,"method":"session/prompt","params":{"sessionId":"missing","prompt":[{"type":"text","text":"x"}]}}`,
	}, "\n") + "\n"
	var out strings.Builder
	if err := srv.Serve(strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	msgs := decodeLines(t, out.String())
	if findResponse(t, msgs, 1)["error"].(map[string]any)["code"].(float64) != -32601 {
		t.Fatalf("unknown method must return -32601")
	}
	if findResponse(t, msgs, 2)["error"].(map[string]any)["code"].(float64) != -32602 {
		t.Fatalf("empty cwd must return -32602")
	}
	if findResponse(t, msgs, 3)["result"].(map[string]any)["sessionId"] != "sess_1" {
		t.Fatalf("session/new failed")
	}
	cancelResp := findResponse(t, msgs, 4)
	if cancelResp["result"].(map[string]any)["stopReason"] != "cancelled" {
		t.Fatalf("expected cancelled, got %#v", cancelResp)
	}
	if findResponse(t, msgs, 5)["error"].(map[string]any)["code"].(float64) != -32602 {
		t.Fatalf("unknown session must return -32602")
	}
	backend.mu.Lock()
	defer backend.mu.Unlock()
	if len(backend.stopped) != 1 || backend.stopped[0] != 42 {
		t.Fatalf("StopTask was not called on cancel: %v", backend.stopped)
	}
}

func TestACPBackendErrorsAndHelpers(t *testing.T) {
	if got := splitRunes("abcdef", 2); len(got) != 3 || got[0] != "ab" || got[2] != "ef" {
		t.Fatalf("splitRunes=%v", got)
	}
	if title := acpStepTitle(cliStep{Index: 3, Action: "run", Input: " echo\n hi "}); title != "run: echo hi" {
		t.Fatalf("title=%q", title)
	}
	// Session busy returns a JSON-RPC error instead of starting a second task.
	backend := &fakeACPBackend{}
	srv := newACPServer(backend, nil)
	sess := &acpSession{id: "s1", cwd: "/w"}
	sess.mu.Lock()
	sess.active = true
	sess.mu.Unlock()
	srv.sessions["s1"] = sess
	var out strings.Builder
	srv.out = &out
	srv.HandleMessage([]byte(`{"jsonrpc":"2.0","id":9,"method":"session/prompt","params":{"sessionId":"s1","prompt":[{"type":"text","text":"hi"}]}}`))
	if !strings.Contains(out.String(), `"code":-32000`) {
		t.Fatalf("busy session response=%s", out.String())
	}
	if !errors.Is(context.Canceled, context.Canceled) { // keep context import used
		t.Fatal("unreachable")
	}
}
