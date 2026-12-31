package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAstraAgentMCPCodeModeBatchListNestedAndLimits(t *testing.T) {
	mcpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var body struct {
			Id     any            `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Id == nil {
			_, _ = w.Write([]byte(`{}`))
			return
		}
		if body.Method == "tools/call" {
			args, _ := body.Params["arguments"].(map[string]any)
			msg, _ := args["msg"].(string)
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": body.Id, "result": map[string]any{
				"content": []map[string]any{{"type": "text", "text": "echo:" + msg}},
			}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": body.Id, "result": map[string]any{"tools": []any{}}})
	}))
	defer mcpSrv.Close()

	astraAgentExtMu.Lock()
	oldMeta, oldCat, oldDyn := astraAgentMCPMeta, astraAgentMCPCatalog, astraAgentDynamicTools
	astraAgentMCPMeta = map[string]astraAgentMCPToolMeta{
		"mcp__demo__echo": {Server: astraAgentMCPServer{Name: "demo", URL: mcpSrv.URL}, RemoteName: "echo"},
	}
	astraAgentMCPCatalog = map[string]astraAgentMCPCatalogEntry{
		"mcp__demo__echo": {LocalName: "mcp__demo__echo", RemoteName: "echo", ServerName: "demo", Description: "[MCP:demo] Echo"},
	}
	astraAgentDynamicTools = map[string]astraAgentToolSpec{}
	astraAgentExtMu.Unlock()
	defer func() {
		astraAgentExtMu.Lock()
		astraAgentMCPMeta, astraAgentMCPCatalog, astraAgentDynamicTools = oldMeta, oldCat, oldDyn
		astraAgentExtMu.Unlock()
	}()

	code := `const a = tools.call("mcp__demo__echo", {msg: "hi"});
const b = mcp.call("echo", {msg: "there"});
const names = tools.list().map(t => t.name);
console.log("A:" + a);
console.log("N:" + names.join(","));
JSON.stringify({a: a, b: b, count: names.length});`
	input, _ := json.Marshal(map[string]any{"code": code})
	out, err := astraAgentMCPCodeMode(context.Background(), string(input))
	if err != nil {
		t.Fatalf("code mode failed: %v", err)
	}
	for _, want := range []string{"A:echo:hi", "N:mcp__demo__echo", `"b":"echo:there"`, `"count":1`} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q: %s", want, out)
		}
	}

	// 禁止嵌套 mcp_code_mode。
	_, err = astraAgentMCPCodeMode(context.Background(), `{"code":"tools.call('mcp_code_mode', {})"}`)
	if err == nil || !strings.Contains(err.Error(), "嵌套") {
		t.Fatalf("nested call should be rejected, got %v", err)
	}

	// 最多 8 次调用。
	_, err = astraAgentMCPCodeMode(context.Background(), `{"code":"for (let i = 0; i < 9; i++) { tools.call('mcp__demo__echo', {msg: String(i)}); }"}`)
	if err == nil || !strings.Contains(err.Error(), "最多调用 8 次") {
		t.Fatalf("9th call should be rejected, got %v", err)
	}

	// 输出上限 32KB。
	out, err = astraAgentMCPCodeMode(context.Background(), `{"code":"console.log('x'.repeat(40000))"}`)
	if err != nil {
		t.Fatalf("clamp run failed: %v", err)
	}
	if len(out) > astraAgentMCPCodeModeMaxOutput || !strings.Contains(out, "截断") {
		t.Fatalf("output not clamped: len=%d tail=%q", len(out), out[len(out)-40:])
	}

	// 语法错误与缺少 code 都要明确报错。
	if _, err := astraAgentMCPCodeMode(context.Background(), `{"code":"const = ;"}`); err == nil || !strings.Contains(err.Error(), "语法错误") {
		t.Fatalf("syntax error not reported: %v", err)
	}
	if _, err := astraAgentMCPCodeMode(context.Background(), `{"code":""}`); err == nil {
		t.Fatal("empty code should error")
	}

	// 通过父 context 取消/超时能中断死循环，不阻塞 agent 循环。
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err = astraAgentMCPCodeMode(ctx, `{"code":"while (true) {}"}`)
	if err == nil {
		t.Fatal("infinite loop should be interrupted")
	}
	if time.Since(started) > 2*time.Second {
		t.Fatalf("interrupt took too long: %v", time.Since(started))
	}
	if !strings.Contains(err.Error(), "超时") && !strings.Contains(err.Error(), "取消") {
		t.Fatalf("unexpected timeout error: %v", err)
	}
}
