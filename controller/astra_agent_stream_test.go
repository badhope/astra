package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

func TestAstraAgentStreamTaskEvents(t *testing.T) {
	gin.SetMode(gin.TestMode)
	oldLoad := astraAgentStreamLoadTask
	oldPoll := astraAgentStreamPollInterval
	oldBeat := astraAgentStreamHeartbeatInterval
	defer func() {
		astraAgentStreamLoadTask = oldLoad
		astraAgentStreamPollInterval = oldPoll
		astraAgentStreamHeartbeatInterval = oldBeat
	}()

	seq := []*model.AstraAgentTask{
		{
			Id: 7, UserId: 1, Title: "测试任务", Model: "m", Group: "default", PermissionMode: "build",
			Status: "running", StepCount: 0, StepsJson: "[]", ArtifactsJson: "[]",
			CreatedAt: 100, UpdatedAt: 101,
		},
		{
			Id: 7, UserId: 1, Title: "测试任务", Model: "m", Group: "default", PermissionMode: "build",
			Status: "running", StepCount: 1,
			StepsJson:     `[{"index":1,"thought":"搜索","action":"web_search","input":"x","output":"ok","duration_ms":12,"prompt_tokens":20,"cached_tokens":8,"at":102}]`,
			ArtifactsJson: `[{"name":"out.txt","size":3,"step":1}]`,
			CreatedAt:     100, UpdatedAt: 103,
		},
		{
			Id: 7, UserId: 1, Title: "测试任务", Model: "m", Group: "default", PermissionMode: "build",
			Status: "done", StepCount: 1, Result: "完成",
			StepsJson:     `[{"index":1,"thought":"搜索","action":"web_search","input":"x","output":"ok","duration_ms":12,"prompt_tokens":20,"cached_tokens":8,"at":102}]`,
			ArtifactsJson: `[{"name":"out.txt","size":3,"step":1}]`,
			CreatedAt:     100, UpdatedAt: 104, FinishedAt: 104,
		},
	}
	idx := 0
	astraAgentStreamLoadTask = func(id, userId int) (*model.AstraAgentTask, error) {
		if idx >= len(seq) {
			return seq[len(seq)-1], nil
		}
		t := seq[idx]
		idx++
		return t, nil
	}
	astraAgentStreamPollInterval = 5 * time.Millisecond
	astraAgentStreamHeartbeatInterval = time.Hour

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/astra/agent/tasks/7/stream", nil)
	c.Params = gin.Params{{Key: "id", Value: "7"}}
	c.Set("id", 1)
	AstraAgentStreamTask(c)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("content-type = %q", ct)
	}
	body := w.Body.String()
	for _, want := range []string{
		"event: snapshot", `"id":7`,
		"event: step", `"index":1`,
		"event: artifact", `"name":"out.txt"`,
		"event: status", `"status":"done"`,
		"event: end",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("SSE body missing %q:\n%s", want, body)
		}
	}
	if strings.Count(body, "event: snapshot") != 1 {
		t.Fatalf("snapshot should only be sent once:\n%s", body)
	}
}

func TestAstraAgentStreamTaskNotFound(t *testing.T) {
	gin.SetMode(gin.TestMode)
	oldLoad := astraAgentStreamLoadTask
	defer func() { astraAgentStreamLoadTask = oldLoad }()
	astraAgentStreamLoadTask = func(id, userId int) (*model.AstraAgentTask, error) { return nil, nil }

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/astra/agent/tasks/9/stream", nil)
	c.Params = gin.Params{{Key: "id", Value: "9"}}
	c.Set("id", 1)
	AstraAgentStreamTask(c)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", w.Code)
	}
}
