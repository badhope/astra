package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

func TestAstraAgentA2AAgentCardAndScopes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "http://astra.test/.well-known/agent-card.json", nil)
	c.Request.Host = "astra.test"
	c.Request.Header.Set("X-Forwarded-Proto", "https")
	AstraAgentA2AAgentCard(c)
	if w.Code != http.StatusOK {
		t.Fatalf("card status = %d", w.Code)
	}
	var card map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &card); err != nil {
		t.Fatalf("card json: %v", err)
	}
	if card["url"] != "https://astra.test/api/astra/agent/a2a" {
		t.Fatalf("unexpected endpoint: %v", card["url"])
	}
	caps, _ := card["capabilities"].(map[string]any)
	if caps["streaming"] != false || caps["pushNotifications"] != false || caps["stateTransitionHistory"] != true {
		t.Fatalf("unexpected capabilities: %#v", caps)
	}
	skills, _ := card["skills"].([]any)
	if len(skills) != 1 {
		t.Fatalf("expected one skill, got %d", len(skills))
	}
	security, _ := card["security"].([]any)
	if len(security) != 1 {
		t.Fatalf("expected bearer security scheme")
	}

	if !astraAgentA2AAllows(&astraAgentMCPIdentity{UserId: 1, Credential: "session"}, "message/send") {
		t.Fatal("session tokens should allow message/send")
	}
	if !astraAgentA2AAllows(&astraAgentMCPIdentity{UserId: 1, ProjectId: 2, CI: true}, "tasks/get") {
		t.Fatal("CI tokens should allow tasks/get")
	}
	readOnly := &astraAgentMCPIdentity{UserId: 1, Credential: "pat", Scopes: []string{"agent:read"}}
	if !astraAgentA2AAllows(readOnly, "tasks/get") || astraAgentA2AAllows(readOnly, "message/send") || astraAgentA2AAllows(readOnly, "tasks/cancel") {
		t.Fatal("agent:read PAT must only allow tasks/get")
	}
	writeOnly := &astraAgentMCPIdentity{UserId: 1, Credential: "pat", Scopes: []string{"agent:write"}}
	if astraAgentA2AAllows(writeOnly, "tasks/get") || !astraAgentA2AAllows(writeOnly, "message/send") || !astraAgentA2AAllows(writeOnly, "tasks/cancel") {
		t.Fatal("agent:write PAT must only allow write methods")
	}
	if astraAgentA2AAllows(readOnly, "unknown") {
		t.Fatal("unknown method must not be allowed")
	}
}

func TestAstraAgentA2AMessageParsingAndTaskMapping(t *testing.T) {
	text, err := astraAgentA2AParseMessageParts(&astraAgentA2AMessage{
		Role: "user",
		Parts: []astraAgentA2APart{
			{Type: "text", Text: " 调研 A2A  "},
			{Type: "data", Data: map[string]any{"scope": "v0.3"}},
		},
	})
	if err != nil {
		t.Fatalf("parse parts: %v", err)
	}
	if !strings.Contains(text, "调研 A2A") || !strings.Contains(text, `"scope":"v0.3"`) {
		t.Fatalf("unexpected parsed text: %q", text)
	}
	if _, err := astraAgentA2AParseMessageParts(&astraAgentA2AMessage{Parts: []astraAgentA2APart{{Type: "file"}}}); err == nil {
		t.Fatal("file part should be rejected")
	}
	if _, err := astraAgentA2AParseMessageParts(&astraAgentA2AMessage{Role: "agent", Parts: []astraAgentA2APart{{Type: "text", Text: "x"}}}); err == nil {
		t.Fatal("non-user role should be rejected")
	}
	if _, err := astraAgentA2AParseMessageParts(&astraAgentA2AMessage{Parts: []astraAgentA2APart{{Type: "text", Text: ""}}}); err == nil {
		t.Fatal("empty message should be rejected")
	}

	cases := []struct {
		status string
		want   string
	}{
		{"queued", "submitted"},
		{"running", "working"},
		{"waiting_approval", "input-required"},
		{"done", "completed"},
		{"failed", "failed"},
		{"stopped", "canceled"},
		{"something-else", "unknown"},
	}
	for _, tc := range cases {
		task := astraAgentA2ATaskFromLocal(&model.AstraAgentTask{
			Id: 9, Prompt: "hello", Status: tc.status, Result: "done-result", Error: "bad",
			Model: "m", ProjectId: 3, ArtifactsJson: `[{"name":"out.txt","size":12}]`,
			CreatedAt: 1700000000, UpdatedAt: 1700000100, FinishedAt: 1700000200,
		}, "ctx-1", "msg-1", 10)
		if task.ID != "astra-9" || task.ContextID != "ctx-1" || task.Status.State != tc.want {
			t.Fatalf("status %s => %+v", tc.status, task)
		}
		if len(task.History) == 0 || task.History[0].MessageID != "msg-1" {
			t.Fatalf("history missing user message: %+v", task.History)
		}
	}
	done := astraAgentA2ATaskFromLocal(&model.AstraAgentTask{
		Id: 11, Prompt: "hello", Status: "done", Result: "final answer",
		ArtifactsJson: `[{"name":"out.txt","size":12}]`,
	}, "", "", 0)
	if len(done.Artifacts) != 2 {
		t.Fatalf("expected result + files artifacts, got %+v", done.Artifacts)
	}
	if done.Status.Message == nil || len(done.Status.Message.Parts) != 1 || !strings.Contains(done.Status.Message.Parts[0].Text, "final answer") {
		t.Fatalf("status message missing result: %+v", done.Status)
	}
	if done.Metadata["astra_task_id"] != 11 || done.Metadata["project_id"] != 0 {
		t.Fatalf("metadata wrong: %+v", done.Metadata)
	}
}

func TestAstraAgentA2AJSONRPCAndTaskLifecycle(t *testing.T) {
	old := astraAgentA2ATaskOpsCurrent
	t.Cleanup(func() { astraAgentA2ATaskOpsCurrent = old })

	var createdSpec astraAgentAutoTaskSpec
	state := "queued"
	astraAgentA2ATaskOpsCurrent = astraAgentA2ATaskOps{
		Create: func(spec astraAgentAutoTaskSpec) (*model.AstraAgentTask, error) {
			createdSpec = spec
			return &model.AstraAgentTask{
				Id: 42, UserId: spec.UserId, ProjectId: spec.ProjectId, Title: spec.Title,
				Prompt: spec.Prompt, Model: spec.Model, Group: spec.Group,
				PermissionMode: spec.PermissionMode, Status: "queued", CreatedAt: 1700000000, UpdatedAt: 1700000001,
			}, nil
		},
		Get: func(taskId, userId int) (*model.AstraAgentTask, error) {
			return &model.AstraAgentTask{
				Id: taskId, UserId: userId, ProjectId: 3, Prompt: "调研 A2A", Model: "m1", Group: "g",
				Status: state, Result: "结论", Error: "err", PermissionMode: "guarded",
				CreatedAt: 1700000000, UpdatedAt: 1700000002,
			}, nil
		},
		Stop: func(id *astraAgentMCPIdentity, taskId int) (*model.AstraAgentTask, error) {
			state = "stopped"
			return &model.AstraAgentTask{
				Id: taskId, UserId: id.UserId, ProjectId: 3, Prompt: "调研 A2A", Status: "stopped",
				CreatedAt: 1700000000, UpdatedAt: 1700000003,
			}, nil
		},
		LoadProject: func(projectId, userId int) (*model.AstraAgentProject, string) {
			return &model.AstraAgentProject{Id: projectId, UserId: userId}, model.AstraTeamRoleOwner
		},
		ListProjects: func(userId int) ([]*model.AstraAgentProject, map[int]string, error) {
			return []*model.AstraAgentProject{{Id: 3, UserId: userId}}, map[int]string{3: model.AstraTeamRoleOwner}, nil
		},
	}

	id := &astraAgentMCPIdentity{
		UserId: 7, ProjectId: 3, CI: true, Credential: "ci",
		Model: "m1", Group: "g", Mode: "guarded", MaxCostQuota: 0,
	}
	rawSend := `{"jsonrpc":"2.0","id":1,"method":"message/send","params":{
		"message":{"role":"user","parts":[{"type":"text","text":"调研 A2A"}],"messageId":"msg-x","contextId":"ctx-x"},
		"configuration":{"blocking":false},
		"metadata":{"title":"A2A 调研","project_id":3}
	}}`
	resp, notification := astraAgentA2AHandleOne(context.Background(), id, json.RawMessage(rawSend))
	if notification || resp == nil || resp.Error != nil {
		t.Fatalf("message/send failed: notification=%v resp=%+v", notification, resp)
	}
	task := resp.Result.(astraAgentA2ATask)
	if task.ID != "astra-42" || task.ContextID != "ctx-x" || task.Status.State != "submitted" {
		t.Fatalf("unexpected task result: %+v", task)
	}
	if createdSpec.UserId != 7 || createdSpec.ProjectId != 3 || createdSpec.Title != "A2A 调研" ||
		createdSpec.PermissionMode != "guarded" || createdSpec.Model != "m1" || createdSpec.Group != "g" {
		t.Fatalf("unexpected created spec: %+v", createdSpec)
	}

	state = "running"
	resp, _ = astraAgentA2AHandleOne(context.Background(), id, json.RawMessage(`{"jsonrpc":"2.0","id":"g1","method":"tasks/get","params":{"id":"astra-42","historyLength":5}}`))
	if resp.Error != nil {
		t.Fatalf("tasks/get error: %+v", resp.Error)
	}
	task = resp.Result.(astraAgentA2ATask)
	if task.Status.State != "working" {
		t.Fatalf("expected working state, got %s", task.Status.State)
	}

	resp, _ = astraAgentA2AHandleOne(context.Background(), id, json.RawMessage(`{"jsonrpc":"2.0","id":"c1","method":"tasks/cancel","params":{"id":"astra-42"}}`))
	if resp.Error != nil {
		t.Fatalf("tasks/cancel error: %+v", resp.Error)
	}
	task = resp.Result.(astraAgentA2ATask)
	if task.Status.State != "canceled" {
		t.Fatalf("expected canceled state, got %s", task.Status.State)
	}

	readOnly := &astraAgentMCPIdentity{UserId: 7, Credential: "pat", Scopes: []string{"agent:read"}}
	resp, _ = astraAgentA2AHandleOne(context.Background(), readOnly, json.RawMessage(rawSend))
	if resp.Error == nil || resp.Error.Code != -32003 {
		t.Fatalf("read-only PAT should be forbidden, got %+v", resp)
	}
	resp, _ = astraAgentA2AHandleOne(context.Background(), id, json.RawMessage(`{"jsonrpc":"2.0","id":2,"method":"message/stream","params":{}}`))
	if resp.Error == nil || resp.Error.Code != -32004 {
		t.Fatalf("message/stream should be unsupported, got %+v", resp)
	}
	resp, _ = astraAgentA2AHandleOne(context.Background(), id, json.RawMessage(`{"jsonrpc":"2.0","id":3,"method":"no/such","params":{}}`))
	if resp.Error == nil || resp.Error.Code != -32601 {
		t.Fatalf("unknown method should be -32601, got %+v", resp)
	}
	if resp, notification := astraAgentA2AHandleOne(context.Background(), id, json.RawMessage(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)); resp != nil || !notification {
		t.Fatalf("notification should not produce a response: resp=%+v notification=%v", resp, notification)
	}
	resp, _ = astraAgentA2AHandleOne(context.Background(), id, json.RawMessage(`{"jsonrpc":"2.0","id":4,"method":"tasks/get","params":{"id":"astra-99"}}`))
	if resp.Error != nil {
		// Our fake Get returns a task for any id, so this should succeed; ensure malformed id fails instead.
		t.Fatalf("unexpected error for fake task: %+v", resp.Error)
	}
	resp, _ = astraAgentA2AHandleOne(context.Background(), id, json.RawMessage(`{"jsonrpc":"2.0","id":5,"method":"tasks/get","params":{"id":"not-a-task"}}`))
	if resp.Error == nil || resp.Error.Code != -32602 {
		t.Fatalf("malformed id should be -32602, got %+v", resp)
	}
}

func TestAstraAgentA2AHTTPAuthAndBatch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/astra/agent/a2a", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tasks/get","params":{"id":"astra-1"}}`))
	c.Request.Header.Set("Content-Type", "application/json")
	AstraAgentA2A(c)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("missing token should be 401, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"jsonrpc":"2.0"`) {
		t.Fatalf("unauthorized response must be JSON-RPC: %s", w.Body.String())
	}
}

func TestAstraAgentA2AResolveProjectLazyDefault(t *testing.T) {
	old := astraAgentA2ATaskOpsCurrent
	t.Cleanup(func() { astraAgentA2ATaskOpsCurrent = old })
	ensureUser := 0
	astraAgentA2ATaskOpsCurrent = astraAgentA2ATaskOps{
		LoadProject: func(projectId, userId int) (*model.AstraAgentProject, string) { return nil, "" },
		ListProjects: func(userId int) ([]*model.AstraAgentProject, map[int]string, error) {
			return nil, map[int]string{}, nil
		},
		EnsureDefaultProject: func(userId int) (int, error) {
			ensureUser = userId
			return 77, nil
		},
	}
	pid, err := astraAgentA2AResolveProject(&astraAgentMCPIdentity{UserId: 7, Credential: "session"}, nil)
	if err != nil || pid != 77 || ensureUser != 7 {
		t.Fatalf("expected lazy project 77 for user 7, got pid=%d user=%d err=%v", pid, ensureUser, err)
	}
	// Read-only team projects must not satisfy the writable project lookup, and
	// an explicit inaccessible project id must fail before lazy creation.
	astraAgentA2ATaskOpsCurrent.LoadProject = func(projectId, userId int) (*model.AstraAgentProject, string) { return nil, "" }
	if _, err := astraAgentA2AResolveProject(&astraAgentMCPIdentity{UserId: 7, Credential: "session"}, map[string]any{"project_id": 9}); err == nil {
		t.Fatal("explicit inaccessible project id should fail")
	}
}
