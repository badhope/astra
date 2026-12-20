package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

func TestXjAgentEventBusSubscribePublish(t *testing.T) {
	ch, unsub := xjAgentEventSubscribe(4242)
	defer unsub()
	xjAgentEventPublish(4242)
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("expected event signal")
	}
	// 再次 publish 不应阻塞或 panic
	xjAgentEventPublish(4242)
	xjAgentEventPublish(4242)
	unsub()
	xjAgentEventPublish(4242)
}

func TestXjAgentPendingApprovalParseAndDTO(t *testing.T) {
	raw, _ := json.Marshal(xjAgentPendingApproval{
		Step: 2, Thought: "运行代码", Action: "run_python",
		Input: strings.Repeat("x", 5000), RequestedAt: 123, Decision: "approved",
	})
	task := &model.XjAgentTask{PendingApprovalJson: string(raw), Status: "waiting_approval"}
	p := xjAgentPendingApprovalFromTask(task)
	if p == nil || p.Action != "run_python" || p.Decision != "approved" {
		t.Fatalf("pending parse failed: %+v", p)
	}
	dto := xjAgentPendingApprovalDTO(p)
	if dto["action"] != "run_python" || dto["step"] != 2 {
		t.Fatalf("dto mismatch: %+v", dto)
	}
	if len(dto["input"].(string)) >= 5000 {
		t.Fatal("dto input should be truncated")
	}
	if xjAgentPendingApprovalFromTask(&model.XjAgentTask{PendingApprovalJson: "bad"}) != nil {
		t.Fatal("invalid json should be nil")
	}
}

func TestXjAgentDynamicMCPToolPolicy(t *testing.T) {
	xjAgentExtMu.Lock()
	oldDyn, oldMeta := xjAgentDynamicTools, xjAgentMCPMeta
	xjAgentDynamicTools = map[string]xjAgentToolSpec{
		"mcp__demo__echo": {Name: "mcp__demo__echo", Description: "echo", Permission: "exec", Parameters: map[string]any{"type": "object"}},
	}
	xjAgentMCPMeta = map[string]xjAgentMCPToolMeta{}
	xjAgentExtMu.Unlock()
	defer func() {
		xjAgentExtMu.Lock()
		xjAgentDynamicTools = oldDyn
		xjAgentMCPMeta = oldMeta
		xjAgentExtMu.Unlock()
	}()
	if _, ok := xjAgentToolSpecByName("mcp__demo__echo"); !ok {
		t.Fatal("dynamic tool should be discoverable")
	}
	if xjAgentModeAllowsTool("plan", "mcp__demo__echo") {
		t.Fatal("plan mode must block exec MCP tool")
	}
	if !xjAgentModeAllowsTool("build", "mcp__demo__echo") {
		t.Fatal("build mode should allow MCP tool")
	}
	if !xjAgentModeRequiresApproval("guarded", "mcp__demo__echo") {
		t.Fatal("guarded mode should require approval for exec MCP tool")
	}
	tc, err := xjAgentNativeToolToCall(xjAgentNativeToolCall{Name: "mcp__demo__echo", Arguments: `{"text":"hi"}`})
	if err != nil || !strings.Contains(xjAgentInputString(tc.Input), "hi") {
		t.Fatalf("dynamic native call conversion failed: %+v, %v", tc, err)
	}
}

func TestXjAgentSkillsLoadAndIndex(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "demo-skill")
	if err := os.MkdirAll(good, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: demo-skill\ndescription: 演示技能\n---\n# 步骤\n第一步执行 X。\n"
	if err := os.WriteFile(filepath.Join(good, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	// 符号链接技能目录必须被跳过
	_ = os.Symlink(good, filepath.Join(dir, "linked-skill"))
	old := os.Getenv("XJ_AGENT_SKILLS_DIR")
	_ = os.Setenv("XJ_AGENT_SKILLS_DIR", dir)
	defer os.Setenv("XJ_AGENT_SKILLS_DIR", old)

	skills := xjAgentLoadSkills()
	if len(skills) != 1 || skills[0].Name != "demo-skill" || skills[0].Description != "演示技能" {
		t.Fatalf("skills = %+v", skills)
	}
	idx := xjAgentSkillIndexPrompt()
	if !strings.Contains(idx, "demo-skill") || !strings.Contains(idx, "演示技能") {
		t.Fatalf("index prompt missing skill: %s", idx)
	}
	body, err := xjAgentLoadSkillByName("Demo-Skill")
	if err != nil || !strings.Contains(body, "第一步执行 X") {
		t.Fatalf("load skill failed: %q, %v", body, err)
	}
	if _, err := xjAgentLoadSkillByName("missing"); err == nil {
		t.Fatal("missing skill should error")
	}
}

func TestXjAgentHooksBlock(t *testing.T) {
	old := os.Getenv("XJ_AGENT_HOOKS_JSON")
	defer os.Setenv("XJ_AGENT_HOOKS_JSON", old)
	_ = os.Setenv("XJ_AGENT_HOOKS_JSON", `[{"event":"PreToolUse","command":"echo '{\"block\":true,\"reason\":\"禁止该操作\"}'","timeout_ms":2000}]`)
	blocked, msg := xjAgentRunHooks(context.Background(), 3, "PreToolUse", map[string]any{"tool": "run_python"})
	if !blocked || !strings.Contains(msg, "禁止该操作") {
		t.Fatalf("expected hook block, got blocked=%v msg=%q", blocked, msg)
	}
	if blocked, _ := xjAgentRunHooks(context.Background(), 0, "PreToolUse", map[string]any{}); blocked {
		t.Fatal("taskId 0 should skip hooks")
	}
}

func TestXjAgentStreamApprovalRequired(t *testing.T) {
	gin.SetMode(gin.TestMode)
	oldLoad := xjAgentStreamLoadTask
	oldPoll := xjAgentStreamPollInterval
	oldBeat := xjAgentStreamHeartbeatInterval
	defer func() {
		xjAgentStreamLoadTask = oldLoad
		xjAgentStreamPollInterval = oldPoll
		xjAgentStreamHeartbeatInterval = oldBeat
	}()
	pending, _ := json.Marshal(xjAgentPendingApproval{
		Step: 1, Thought: "需要写文件", Action: "write_file", Name: "a.txt", Input: `{"name":"a.txt","content":"hi"}`, RequestedAt: 200,
	})
	seq := []*model.XjAgentTask{
		{Id: 8, UserId: 1, Title: "审批", Model: "m", Group: "default", PermissionMode: "guarded", Status: "running", UpdatedAt: 101},
		{Id: 8, UserId: 1, Title: "审批", Model: "m", Group: "default", PermissionMode: "guarded", Status: "waiting_approval", PendingApprovalJson: string(pending), StepCount: 0, UpdatedAt: 200},
		{Id: 8, UserId: 1, Title: "审批", Model: "m", Group: "default", PermissionMode: "guarded", Status: "done", Result: "ok", UpdatedAt: 300, FinishedAt: 300},
	}
	idx := 0
	xjAgentStreamLoadTask = func(id, userId int) (*model.XjAgentTask, error) {
		if idx >= len(seq) {
			return seq[len(seq)-1], nil
		}
		t := seq[idx]
		idx++
		return t, nil
	}
	xjAgentStreamPollInterval = 5 * time.Millisecond
	xjAgentStreamHeartbeatInterval = time.Hour
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/xj/agent/tasks/8/stream", nil)
	c.Params = gin.Params{{Key: "id", Value: "8"}}
	c.Set("id", 1)
	XjAgentStreamTask(c)
	body := w.Body.String()
	for _, want := range []string{"event: approval_required", `"action":"write_file"`, "event: status", `"status":"waiting_approval"`, "event: end"} {
		if !strings.Contains(body, want) {
			t.Fatalf("SSE body missing %q:\n%s", want, body)
		}
	}
}
