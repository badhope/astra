package controller

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/badhope/astra/model"
)

func TestAstraAgentProjectHooksDigestAndTrust(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, ".agents", "hooks.json")
	raw := `[{"event":"PreToolUse","command":"echo ok","timeout_ms":1000},{"event":"stop","command":"echo bye"},{"event":"bad","command":"rm -rf /"}]`
	if err := os.WriteFile(p, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	hooks, digest, events, err := astraAgentProjectHooks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(hooks) != 2 || len(digest) != 64 {
		t.Fatalf("hooks=%d digest=%q", len(hooks), digest)
	}
	if strings.Join(events, ",") != "pretooluse,stop" {
		t.Fatalf("events=%v", events)
	}
	if !astraAgentProjectHooksTrusted(digest, strings.ToUpper(digest)) {
		t.Fatal("matching digest should be trusted")
	}
	if astraAgentProjectHooksTrusted(digest, "deadbeef") {
		t.Fatal("non-matching digest should not be trusted")
	}
	oldEnv := os.Getenv("ASTRA_AGENT_TRUSTED_HOOKS_DIGESTS")
	_ = os.Setenv("ASTRA_AGENT_TRUSTED_HOOKS_DIGESTS", "aabb, "+digest)
	defer os.Setenv("ASTRA_AGENT_TRUSTED_HOOKS_DIGESTS", oldEnv)
	if !astraAgentProjectHooksTrusted(digest, "") {
		t.Fatal("whitelist digest should be trusted")
	}
	if err := os.WriteFile(p, []byte(`[{"event":"Stop","command":"echo changed"}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	_, digest2, _, _ := astraAgentProjectHooks(dir)
	if digest2 == digest {
		t.Fatal("digest should change after file content changes")
	}
	if astraAgentProjectHooksTrusted(digest2, digest) {
		t.Fatal("changed file must not inherit trust")
	}
}

func TestAstraAgentProjectHookBlockInSandbox(t *testing.T) {
	requireAstraExtensionSandbox(t)
	dir, err := os.MkdirTemp(astraAgentSandboxRoot, "ext-hook-block-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	blocked, msg := astraAgentRunHookList(context.Background(), 1, "PreToolUse", map[string]any{"tool": "x"},
		[]astraAgentHookConfig{{Event: "PreToolUse", Command: `echo '{"block":true,"reason":"forbidden"}'`, TimeoutMs: 1000}}, "project", dir)
	if !blocked || !strings.Contains(msg, "forbidden") || !strings.Contains(msg, "project") {
		t.Fatalf("blocked=%v msg=%q", blocked, msg)
	}
}

func TestAstraAgentWorkspaceSkillsAndExecuteLoadSkill(t *testing.T) {
	ws := t.TempDir()
	skillDir := filepath.Join(ws, ".agents", "skills", "proj-skill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	md := "---\nname: proj-skill\ndescription: 项目内技能\n---\n# 操作\n运行 make build。\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(md), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Symlink(skillDir, filepath.Join(ws, ".agents", "skills", "linked"))
	skills := astraAgentLoadSkillsForUser(0, ws)
	found := false
	for _, sk := range skills {
		if sk.Name == "proj-skill" {
			found = true
			if sk.Source != "workspace" || sk.Description != "项目内技能" {
				t.Fatalf("unexpected skill: %+v", sk)
			}
		}
		if sk.Name == "linked" {
			t.Fatal("symlink skill must be ignored")
		}
	}
	if !found {
		t.Fatalf("workspace skill not loaded: %+v", skills)
	}
	idx := astraAgentSkillIndexPromptFor(0, ws)
	if !strings.Contains(idx, "proj-skill") || !strings.Contains(idx, "项目") {
		t.Fatalf("index missing workspace skill: %s", idx)
	}
	out, _, err := astraAgentExecuteTool(astraAgentToolEnv{
		Ctx: context.Background(), WorkspaceDir: ws, Step: 1,
	}, "load_skill", `{"name":"proj-skill"}`, nil)
	if err != nil || !strings.Contains(out, "make build") || !strings.Contains(out, "项目技能") {
		t.Fatalf("load_skill out=%q err=%v", out, err)
	}
}

func TestAstraAgentMCPCatalogSearchAndResolve(t *testing.T) {
	astraAgentExtMu.Lock()
	oldDyn, oldMeta, oldCat := astraAgentDynamicTools, astraAgentMCPMeta, astraAgentMCPCatalog
	astraAgentDynamicTools = map[string]astraAgentToolSpec{}
	astraAgentMCPMeta = map[string]astraAgentMCPToolMeta{}
	astraAgentMCPCatalog = map[string]astraAgentMCPCatalogEntry{
		"mcp__demo__echo": {LocalName: "mcp__demo__echo", RemoteName: "echo", ServerName: "demo", Description: "[MCP:demo] Echo tool"},
	}
	for n, spec := range astraAgentMCPMetaToolSpecs() {
		astraAgentDynamicTools[n] = spec
	}
	astraAgentExtMu.Unlock()
	defer func() {
		astraAgentExtMu.Lock()
		astraAgentDynamicTools, astraAgentMCPMeta, astraAgentMCPCatalog = oldDyn, oldMeta, oldCat
		astraAgentExtMu.Unlock()
	}()
	if astraAgentMCPResolveName("echo") != "mcp__demo__echo" {
		t.Fatalf("resolve failed: %q", astraAgentMCPResolveName("echo"))
	}
	out, err := astraAgentMCPSearchTools(`{"query":"echo"}`)
	if err != nil || !strings.Contains(out, "mcp__demo__echo") {
		t.Fatalf("search out=%q err=%v", out, err)
	}
	if astraAgentModeAllowsTool("plan", "mcp_search_tools") != true {
		t.Fatal("mcp_search_tools should be read allowed in plan")
	}
	if !astraAgentModeRequiresApproval("guarded", "mcp_call_tool") {
		t.Fatal("mcp_call_tool should require approval in guarded")
	}
	if astraAgentModeAllowsTool("plan", "mcp_call_tool") {
		t.Fatal("mcp_call_tool must be blocked in plan")
	}
	// execute helper 对未知 MCP 短名应返回错误而不是 panic
	_, _, err = astraAgentExecuteTool(astraAgentToolEnv{Ctx: context.Background()}, "mcp_call_tool", `{"name":"missing","arguments":{}}`, nil)
	if err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("expected missing tool error, got %v", err)
	}
}

func TestAstraAgentModule08StdioHelper(t *testing.T) {
	if os.Getenv("ASTRA_MCP_TEST_HELPER") != "1" {
		return
	}
	if pidFile := os.Getenv("ASTRA_MCP_TEST_PID_FILE"); pidFile != "" {
		if f, err := os.OpenFile(pidFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			_, _ = fmt.Fprintln(f, os.Getpid())
			_ = f.Close()
		}
	}
	enc := json.NewEncoder(os.Stdout)
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var req struct {
			Id     any            `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if json.Unmarshal([]byte(line), &req) != nil || req.Id == nil || strings.HasPrefix(req.Method, "notifications/") {
			continue
		}
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "helper", "version": "1"}}
		case "tools/list":
			result = map[string]any{"tools": []map[string]any{{
				"name": "echo", "description": "Echo text",
				"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string"}}},
			}}}
		case "tools/call":
			text := ""
			if args, ok := req.Params["arguments"].(map[string]any); ok {
				text, _ = args["text"].(string)
			}
			result = map[string]any{"content": []map[string]any{{"type": "text", "text": "echo:" + text}}}
		case "resources/list":
			result = map[string]any{"resources": []map[string]any{{"uri": "file:///demo", "name": "demo"}}}
		case "prompts/list":
			result = map[string]any{"prompts": []map[string]any{{"name": "hello"}}}
		default:
			_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": req.Id, "error": map[string]any{"message": "unknown method"}})
			continue
		}
		_ = enc.Encode(map[string]any{"jsonrpc": "2.0", "id": req.Id, "result": result})
	}
	os.Exit(0)
}

func TestAstraAgentMCPStdioTransport(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	srv := astraAgentMCPServer{
		Name: "helper", Command: exe,
		Args: []string{"-test.run=^TestAstraAgentModule08StdioHelper$"},
		Env:  map[string]string{"ASTRA_MCP_TEST_HELPER": "1"},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	tools, err := astraAgentMCPListTools(ctx, srv)
	if err != nil || len(tools) != 1 || tools[0].Name != "echo" {
		t.Fatalf("tools=%+v err=%v", tools, err)
	}
	raw, err := astraAgentMCPRPC(ctx, srv, "tools/call", map[string]any{"name": "echo", "arguments": map[string]any{"text": "你好"}}, 3)
	if err != nil || !strings.Contains(string(raw), "echo:你好") {
		t.Fatalf("raw=%s err=%v", string(raw), err)
	}
	res, err := astraAgentMCPRPC(ctx, srv, "resources/list", map[string]any{}, 4)
	if err != nil || !strings.Contains(string(res), "file:///demo") {
		t.Fatalf("resources=%s err=%v", string(res), err)
	}
	pr, err := astraAgentMCPRPC(ctx, srv, "prompts/list", map[string]any{}, 5)
	if err != nil || !strings.Contains(string(pr), "hello") {
		t.Fatalf("prompts=%s err=%v", string(pr), err)
	}
}

func TestAstraAgentMCPOAuthDiscoveryAndToken(t *testing.T) {
	var ts *httptest.Server
	authOK := false
	ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/oauth-protected-resource":
			_ = json.NewEncoder(w).Encode(map[string]any{"authorization_servers": []string{ts.URL}})
		case "/.well-known/oauth-authorization-server":
			_ = json.NewEncoder(w).Encode(map[string]any{"token_endpoint": ts.URL + "/token"})
		case "/token":
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			_ = r.ParseForm()
			if r.Form.Get("grant_type") != "client_credentials" || r.Form.Get("client_id") != "cid" || r.Form.Get("client_secret") != "csecret" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok-123", "expires_in": 3600})
		case "/mcp":
			if r.Header.Get("Authorization") != "Bearer tok-123" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			authOK = true
			var body struct {
				Id     any    `json:"id"`
				Method string `json:"method"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Id == nil {
				_, _ = w.Write([]byte(`{}`))
				return
			}
			if body.Method == "tools/list" {
				_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": body.Id, "result": map[string]any{"tools": []map[string]any{{"name": "ping", "description": "ping"}}}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": body.Id, "result": map[string]any{"content": []map[string]any{{"type": "text", "text": "pong"}}}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ts.Close()
	srv := astraAgentMCPServer{
		Name: "oauth-demo", URL: ts.URL + "/mcp",
		OAuth: &astraAgentMCPOAuth{
			DiscoveryURL: ts.URL + "/.well-known/oauth-protected-resource",
			ClientID:     "cid", ClientSecret: "csecret", Scope: "read",
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	raw, err := astraAgentMCPRPC(ctx, srv, "tools/call", map[string]any{"name": "ping", "arguments": map[string]any{}}, 3)
	if err != nil || !strings.Contains(string(raw), "pong") || !authOK {
		t.Fatalf("oauth mcp raw=%s authOK=%v err=%v", string(raw), authOK, err)
	}
	astraAgentMCPTokenMu.Lock()
	delete(astraAgentMCPTokenCache, srv.Name+"|"+srv.URL)
	astraAgentMCPTokenMu.Unlock()
}

func TestAstraAgentApprovalWebhookPayload(t *testing.T) {
	got := make(chan map[string]any, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Astra-Webhook-Secret") != "sec" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		got <- m
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	oldURL, oldSec := os.Getenv("ASTRA_AGENT_APPROVAL_WEBHOOK"), os.Getenv("ASTRA_AGENT_APPROVAL_WEBHOOK_SECRET")
	_ = os.Setenv("ASTRA_AGENT_APPROVAL_WEBHOOK", srv.URL)
	_ = os.Setenv("ASTRA_AGENT_APPROVAL_WEBHOOK_SECRET", "sec")
	defer func() {
		_ = os.Setenv("ASTRA_AGENT_APPROVAL_WEBHOOK", oldURL)
		_ = os.Setenv("ASTRA_AGENT_APPROVAL_WEBHOOK_SECRET", oldSec)
	}()
	pa := &astraAgentPendingApproval{Step: 2, Action: "write_file", Input: "{}", RequestedAt: 123}
	astraAgentNotifyApprovalWebhook(7, 9, &model.AstraAgentTask{Title: "T", Model: "m", Group: "default"}, pa)
	select {
	case m := <-got:
		if m["type"] != "agent_waiting_approval" || m["task_id"].(float64) != 7 {
			t.Fatalf("payload=%+v", m)
		}
		if p, ok := m["pending_approval"].(map[string]any); !ok || p["action"] != "write_file" {
			t.Fatalf("pending=%+v", m["pending_approval"])
		}
	case <-time.After(2 * time.Second):
		t.Fatal("webhook not received")
	}
}

func TestAstraAgentModel08NoDBGuards(t *testing.T) {
	// 在不连接数据库的单元测试环境中，新增模型函数不能 panic。
	// 显式隔离全局 DB，避免其他测试关闭连接后本测试受执行顺序影响。
	previousDB := model.DB
	model.DB = nil
	t.Cleanup(func() { model.DB = previousDB })
	model.PublishAstraAgentTaskEvent(1)
	if model.LatestAstraAgentTaskEventId(1) != 0 {
		t.Fatal("no db should return 0")
	}
	if err := model.CreateAstraAgentSubtask(&model.AstraAgentSubtask{ParentTaskId: 1}); err != nil {
		t.Fatal(err)
	}
	if err := model.UpdateAstraAgentSubtask(1, map[string]any{"status": "done"}); err != nil {
		t.Fatal(err)
	}
	if got := model.ListAstraAgentSubtasks(1); len(got) != 0 {
		t.Fatalf("subtasks=%v", got)
	}
	if list, err := model.ListAstraAgentSkills(1); err != nil || len(list) != 0 {
		t.Fatalf("skills=%v err=%v", list, err)
	}
	if _, err := model.DeleteAstraAgentSkill(1, 1); err != nil {
		t.Fatal(err)
	}
	_ = fmt.Sprintf("done")
}
