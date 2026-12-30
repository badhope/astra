package controller

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/badhope/astra/model"
)

func TestAstraAgentToolDefinitionsCoverAllTools(t *testing.T) {
	defs := astraAgentToolDefinitions()
	got := map[string]bool{}
	for _, d := range defs {
		fn, _ := d["function"].(map[string]any)
		name, _ := fn["name"].(string)
		got[name] = true
	}
	for _, name := range []string{"web_search", "fetch_url", "run_python", "write_file", "finish"} {
		if !got[name] {
			t.Fatalf("tool definition missing: %s", name)
		}
	}
}

func TestAstraAgentParseModelResponse(t *testing.T) {
	raw := []byte(`{
		"choices":[{"message":{"content":null,"reasoning_content":"先搜索",
		"tool_calls":[{"id":"call_1","type":"function","function":{"name":"web_search","arguments":"{\"query\":\"Astra\"}"}}]}}],
		"usage":{"prompt_tokens":120,"completion_tokens":30,"prompt_tokens_details":{"cached_tokens":64}}
	}`)
	resp, err := astraAgentParseModelResponse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if resp.Reasoning != "先搜索" || len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Name != "web_search" || resp.ToolCalls[0].Id != "call_1" {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if resp.Usage.PromptTokens != 120 || resp.Usage.CompletionTokens != 30 || resp.Usage.CachedTokens != 64 {
		t.Fatalf("usage not parsed: %+v", resp.Usage)
	}

	raw2 := []byte(`{"choices":[{"message":{"content":[{"type":"text","text":"你好"}]}}]}`)
	resp2, err := astraAgentParseModelResponse(raw2)
	if err != nil || resp2.Content != "你好" {
		t.Fatalf("array content parse: %+v, %v", resp2, err)
	}

	if _, err := astraAgentParseModelResponse([]byte(`{"choices":[{"message":{"content":""}}]}`)); err == nil {
		t.Fatal("empty response should error")
	}
	if _, err := astraAgentParseModelResponse([]byte(`{"error":{"message":"bad key"}}`)); err == nil || !strings.Contains(err.Error(), "bad key") {
		t.Fatalf("error field not surfaced: %v", err)
	}
}

func TestAstraAgentNativeToolToCall(t *testing.T) {
	cases := []struct {
		name string
		args string
		want string
	}{
		{"web_search", `{"query":"潮州天气"}`, "潮州天气"},
		{"fetch_url", `{"url":"https://example.com"}`, "https://example.com"},
		{"run_python", `{"code":"print(1)"}`, "print(1)"},
		{"write_file", `{"name":"report.md","content":"# ok"}`, "report.md"},
		{"finish", `{"answer":"完成了"}`, "完成了"},
	}
	for _, c := range cases {
		tc, err := astraAgentNativeToolToCall(astraAgentNativeToolCall{Id: "c1", Name: c.name, Arguments: c.args})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if c.name == "write_file" {
			if tc.Name != c.want || tc.Content != "# ok" {
				t.Fatalf("write_file parsed wrong: %+v", tc)
			}
		} else if tc.Action != c.name || astraAgentInputString(tc.Input) != c.want {
			t.Fatalf("%s parsed wrong: %+v", c.name, tc)
		}
	}
	if _, err := astraAgentNativeToolToCall(astraAgentNativeToolCall{Name: "run_python", Arguments: "{bad"}); err == nil {
		t.Fatal("invalid arguments JSON should fail")
	}
	if _, err := astraAgentNativeToolToCall(astraAgentNativeToolCall{Name: "unknown"}); err == nil {
		t.Fatal("unknown tool should fail")
	}
}

func TestAstraAgentBuildStepMessagesCompactsOldSteps(t *testing.T) {
	task := &model.AstraAgentTask{Id: 1, Prompt: "整理 20 份数据"}
	steps := make([]astraAgentStep, 0, 15)
	for i := 1; i <= 15; i++ {
		steps = append(steps, astraAgentStep{
			Index: i, Thought: strings.Repeat("思考", 60), Action: "web_search",
			Input: strings.Repeat("关键词", 100), Output: strings.Repeat("结果", 800),
		})
	}
	msgs := astraAgentBuildStepMessages(task, steps, "system-prompt")
	if len(msgs) != 2+1+(astraAgentMaxRecentSteps*2) {
		t.Fatalf("message count = %d, want %d", len(msgs), 3+astraAgentMaxRecentSteps*2)
	}
	firstUser, _ := msgs[2]["content"].(string)
	if !strings.Contains(firstUser, "较早步骤的精简记录") || !strings.Contains(firstUser, "#9") {
		t.Fatalf("missing compact summary: %q", firstUser[:80])
	}
	if got := astraAgentMessagesChars(msgs); got > astraAgentMaxContextChars {
		t.Fatalf("compacted messages still too large: %d", got)
	}
}

func TestAstraAgentReadWorkspaceInstructionsRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("项目规则"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := astraAgentReadWorkspaceInstructions(dir); !strings.Contains(got, "项目规则") {
		t.Fatalf("regular AGENTS.md not read: %q", got)
	}
	outside := filepath.Join(t.TempDir(), "secret.md")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	if got := astraAgentReadWorkspaceInstructions(dir); strings.Contains(got, "secret") {
		t.Fatalf("symlink AGENTS.md must be rejected: %q", got)
	}
}

func TestAstraAgentCallModelNativeAndLegacyFallback(t *testing.T) {
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		bodies = append(bodies, body)
		if len(bodies) == 1 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"tools are not supported by this model"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if tools, _ := body["tools"].([]any); len(tools) > 0 {
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"finish","arguments":"{\"answer\":\"done\"}"}}]}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"thought\":\"收尾\",\"action\":\"finish\",\"input\":\"legacy done\"}"}}]}`))
	}))
	defer srv.Close()
	old := astraAgentHTTPBaseOverride
	astraAgentHTTPBaseOverride = srv.URL
	defer func() { astraAgentHTTPBaseOverride = old }()

	msgs := []map[string]any{{"role": "user", "content": "hi"}}
	resp, err := astraAgentCallModel(context.Background(), "tok", "m", "default", "build", msgs)
	// 第一次 400 不支持 tools -> 重试不带 tools -> 返回 legacy JSON 内容
	if err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 2 {
		t.Fatalf("request count = %d, want 2", len(bodies))
	}
	if _, ok := bodies[0]["tools"]; !ok {
		t.Fatal("first request should include tools")
	}
	if _, ok := bodies[1]["tools"]; ok {
		t.Fatal("fallback request should not include tools")
	}
	if resp.Content == "" || !strings.Contains(resp.Content, "legacy done") {
		t.Fatalf("legacy content not parsed: %+v", resp)
	}

	// 再测一次正常原生 tool_calls 路径
	bodies = nil
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":null,"tool_calls":[{"id":"call_2","type":"function","function":{"name":"finish","arguments":"{\"answer\":\"native done\"}"}}]}}]}`))
	}))
	defer srv2.Close()
	astraAgentHTTPBaseOverride = srv2.URL
	resp2, err := astraAgentCallModel(context.Background(), "tok", "m", "default", "build", msgs)
	if err != nil || len(resp2.ToolCalls) != 1 || resp2.ToolCalls[0].Id != "call_2" {
		t.Fatalf("native tool_calls parse: %+v, %v", resp2, err)
	}
}

func TestAstraAgentPermissionModes(t *testing.T) {
	if m, ok := astraAgentNormalizePermissionMode(""); !ok || m != astraAgentModeBuild {
		t.Fatalf("empty mode = %q, %v", m, ok)
	}
	for _, m := range []string{"guarded", "yolo"} {
		if _, ok := astraAgentNormalizePermissionMode(m); !ok {
			t.Fatalf("mode %s should be accepted", m)
		}
	}
	if _, ok := astraAgentNormalizePermissionMode("bogus"); ok {
		t.Fatal("unsupported mode should be rejected")
	}
	plan := astraAgentModeAllowedToolNames("plan")
	if strings.Join(plan, ",") != "web_search,fetch_url,browser_open,browser_snapshot,browser_scroll,browser_screenshot,load_skill,read_skill_file,list_files,read_file,search_files,repo_map,find_symbol,find_references,remember_project,blackboard_write,blackboard_read,diagnostics,read_pdf,read_image,task_output,update_plan,subagent_output,subagent_wait,subagent_stop,search_knowledge,plugin_list,lsp,ask_user_question,verify_goal,finish" {
		t.Fatalf("plan tools = %v", plan)
	}
	if astraAgentModeAllowsTool("plan", "run_python") || astraAgentModeAllowsTool("plan", "run_command") || astraAgentModeAllowsTool("plan", "write_file") || astraAgentModeAllowsTool("plan", "apply_patch") || astraAgentModeAllowsTool("plan", "spawn_subagent") || astraAgentModeAllowsTool("plan", "run_workflow") || !astraAgentModeAllowsTool("plan", "update_plan") || !astraAgentModeAllowsTool("plan", "read_file") || !astraAgentModeAllowsTool("plan", "read_image") {
		t.Fatal("plan mode must block write/exec")
	}
	if !astraAgentModeAllowsTool("edit", "write_file") || astraAgentModeAllowsTool("edit", "run_python") || astraAgentModeAllowsTool("edit", "run_command") || !astraAgentModeAllowsTool("edit", "search_files") {
		t.Fatal("edit mode policy wrong")
	}
	if !astraAgentModeAllowsTool("build", "run_python") || !astraAgentModeAllowsTool("build", "write_file") {
		t.Fatal("build mode should allow all tools")
	}
	if !astraAgentModeRequiresApproval("guarded", "run_python") || !astraAgentModeRequiresApproval("guarded", "write_file") || astraAgentModeRequiresApproval("guarded", "web_search") || astraAgentModeRequiresApproval("build", "run_python") {
		t.Fatal("guarded approval policy wrong")
	}
	if got := len(astraAgentToolDefinitionsForMode("plan")); got != 31 {
		t.Fatalf("plan tool definitions = %d, want 26", got)
	}
	if got := len(astraAgentToolDefinitionsForMode("edit")); got != 33 {
		t.Fatalf("edit tool definitions = %d, want 28", got)
	}
	if got := len(astraAgentToolDefinitionsForMode("build")); got != 43 {
		t.Fatalf("build tool definitions = %d, want 37", got)
	}
}

func TestAstraAgentCallModelFiltersToolsByMode(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"thought\":\"done\",\"action\":\"finish\",\"input\":\"ok\"}"}}]}`))
	}))
	defer srv.Close()
	old := astraAgentHTTPBaseOverride
	astraAgentHTTPBaseOverride = srv.URL
	defer func() { astraAgentHTTPBaseOverride = old }()

	resp, err := astraAgentCallModel(context.Background(), "tok", "m", "default", "plan", []map[string]any{{"role": "user", "content": "hi"}})
	if err != nil || resp.Content == "" {
		t.Fatalf("call failed: %+v, %v", resp, err)
	}
	tools, _ := body["tools"].([]any)
	names := map[string]bool{}
	for _, item := range tools {
		m, _ := item.(map[string]any)
		fn, _ := m["function"].(map[string]any)
		name, _ := fn["name"].(string)
		names[name] = true
	}
	if len(names) != 31 || !names["web_search"] || !names["fetch_url"] || !names["load_skill"] || !names["read_skill_file"] || !names["list_files"] || !names["read_file"] || !names["search_files"] || !names["repo_map"] || !names["find_symbol"] || !names["find_references"] || !names["remember_project"] || !names["blackboard_write"] || !names["blackboard_read"] || !names["diagnostics"] || !names["read_pdf"] || !names["read_image"] || !names["browser_open"] || !names["browser_snapshot"] || !names["browser_scroll"] || !names["browser_screenshot"] || names["browser_click"] || names["browser_fill"] || names["browser_close"] || !names["update_plan"] || !names["ask_user_question"] || !names["subagent_output"] || !names["subagent_wait"] || !names["subagent_stop"] || !names["search_knowledge"] || !names["plugin_list"] || !names["lsp"] || !names["verify_goal"] || !names["finish"] || names["run_python"] || names["run_workflow"] || names["run_command"] || names["write_file"] || names["apply_patch"] || names["spawn_subagent"] {
		t.Fatalf("plan mode tools leaked: %v", names)
	}
}

func TestAstraAgentReadWorkspaceFilesRecursiveAndSafe(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "out", "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "report.txt"), []byte("top"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.py"), []byte("skip"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".hidden.txt"), []byte("skip"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "out", "data.csv"), []byte("sub"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "out", "nested", "deep.txt"), []byte("deep"), 0o600); err != nil {
		t.Fatal(err)
	}
	// 与 out/data.csv 扁平化后同名，应自动重命名避免覆盖。
	if err := os.WriteFile(filepath.Join(dir, "out__data.csv"), []byte("top-collision"), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link.txt")); err != nil {
		t.Fatal(err)
	}
	outsideDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(outsideDir, "leak.txt"), []byte("leak"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(dir, "linkdir")); err != nil {
		t.Fatal(err)
	}

	files, skipped := astraAgentReadWorkspaceFiles(dir)
	if !skipped {
		t.Fatal("symlinks/non-regular entries should mark skipped")
	}
	got := map[string][]byte{}
	for _, f := range files {
		got[f.Name] = f.Data
	}
	if string(got["report.txt"]) != "top" {
		t.Fatalf("top file missing: %v", got)
	}
	if string(got["out__data.csv"]) != "sub" {
		t.Fatalf("nested file missing or overwritten: %v", got)
	}
	if string(got["out__nested__deep.txt"]) != "deep" {
		t.Fatalf("deep nested file missing: %v", got)
	}
	if string(got["out__data-2.csv"]) != "top-collision" {
		t.Fatalf("collision file not renamed: %v", got)
	}
	for _, banned := range []string{"main.py", ".hidden.txt", "link.txt", "linkdir__leak.txt", "leak.txt"} {
		if _, ok := got[banned]; ok {
			t.Fatalf("unsafe file collected: %s (%v)", banned, got)
		}
	}
	if len(files) != 4 {
		t.Fatalf("files = %d, want 4: %v", len(files), got)
	}
}
