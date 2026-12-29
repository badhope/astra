package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/badhope/astra/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func astraP14TestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "p14.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB })
	if err := db.AutoMigrate(&model.AstraAgentTask{}, &model.AstraAgentWorker{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestAstraAgentP14FairSchedulingAndWeight(t *testing.T) {
	db := astraP14TestDB(t)
	mk := func(uid int, status string, weight int, created int64, title string) *model.AstraAgentTask {
		task := &model.AstraAgentTask{UserId: uid, Title: title, Prompt: "p", Model: "m", Group: "g", PermissionMode: "build", Status: status, Priority: 1, QueueWeight: weight, CreatedAt: created, UpdatedAt: created}
		if err := db.Create(task).Error; err != nil {
			t.Fatal(err)
		}
		return task
	}
	// 权重：同等负载下高权重先出队
	mk(2, "queued", 10, 100, "low-weight-early")
	high := mk(3, "queued", 30, 200, "high-weight-late")
	got, err := model.ClaimNextAstraAgentTask(1, "w-test", 1000, 1090)
	if err != nil || got == nil || got.Id != high.Id {
		t.Fatalf("expected high weight task first, got=%+v err=%v", got, err)
	}
	// 公平：用户 1 已有 2 个运行任务，用户 4 无运行任务；即使用户 1 任务更早也先调度用户 4
	mk(1, "running", 30, 10, "u1-run1")
	mk(1, "running", 30, 11, "u1-run2")
	mk(1, "queued", 30, 50, "u1-queued-early")
	u4 := mk(4, "queued", 30, 500, "u4-queued-late")
	got2, err := model.ClaimNextAstraAgentTask(1, "w-test", 1001, 1091)
	if err != nil || got2 == nil || got2.Id != u4.Id {
		t.Fatalf("expected fair scheduling for user with fewer active tasks, got=%+v err=%v", got2, err)
	}
	// 该用户达到每用户活跃上限后不再被领取
	mk(5, "running", 30, 12, "u5-run1")
	mk(5, "running", 30, 13, "u5-run2")
	mk(5, "running", 30, 14, "u5-run3")
	mk(5, "queued", 30, 15, "u5-queued-blocked")
	got3, err := model.ClaimNextAstraAgentTask(1, "w-test", 1002, 1092)
	if err != nil || got3 == nil || got3.UserId == 5 {
		t.Fatalf("user at active limit must not be claimed, got=%+v err=%v", got3, err)
	}
}

func TestAstraAgentP14GateStatusGitHub(t *testing.T) {
	var gotPath, gotAuth string
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/octocat/demo/pulls/7":
			_, _ = w.Write([]byte(`{"head":{"ref":"feature","sha":"abc123def","repo":{"clone_url":"https://github.com/octocat/demo.git"}}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/octocat/demo/statuses/abc123def":
			gotPath = r.URL.Path
			gotAuth = r.Header.Get("Authorization")
			_ = json.NewDecoder(r.Body).Decode(&got)
			_, _ = w.Write([]byte(`{"id":1}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	h := &model.AstraAgentGitHook{Provider: "github", Repo: "octocat/demo", APIBase: srv.URL, AccessToken: "tok"}
	review := &model.AstraAgentReview{Number: 7, Verdict: "block", FindingsJson: `[{"severity":"high","title":"Bug"}]`}
	pr, err := astraAgentReviewPostGateStatus(h, review)
	if err != nil || pr == nil || pr.HeadSHA != "abc123def" {
		t.Fatalf("gate post failed: pr=%+v err=%v", pr, err)
	}
	if gotPath != "/repos/octocat/demo/statuses/abc123def" || gotAuth != "Bearer tok" || got["state"] != "failure" || got["context"] != "astra/review" {
		t.Fatalf("unexpected github status: path=%s auth=%s body=%v", gotPath, gotAuth, got)
	}
	if !strings.Contains(got["description"].(string), "BLOCK") || !strings.Contains(got["description"].(string), "1 findings") {
		t.Fatalf("unexpected description: %v", got["description"])
	}
}

func TestAstraAgentP14GateStatusGitLab(t *testing.T) {
	var gotPath string
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/merge_requests/5"):
			_, _ = w.Write([]byte(`{"source_branch":"feature","sha":"glsha999","source_project_id":9,"web_url":"https://gitlab.example/group/proj"}`))
		case r.Method == http.MethodGet && (r.URL.Path == "/api/v4/projects/9" || strings.HasSuffix(r.URL.Path, "/projects/group%2Fproj")):
			_, _ = w.Write([]byte(`{"http_url_to_repo":"https://gitlab.example/group/proj.git"}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/statuses/glsha999"):
			gotPath = r.URL.Path
			_ = json.NewDecoder(r.Body).Decode(&got)
			_, _ = w.Write([]byte(`{"id":1}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	h := &model.AstraAgentGitHook{Provider: "gitlab", Repo: "group/proj", APIBase: srv.URL, AccessToken: "tok"}
	review := &model.AstraAgentReview{Number: 5, Verdict: "pass", FindingsJson: `[]`}
	if _, err := astraAgentReviewPostGateStatus(h, review); err != nil {
		t.Fatalf("gitlab gate failed: %v", err)
	}
	if gotPath == "" || got["state"] != "success" || got["name"] != "astra/review" {
		t.Fatalf("unexpected gitlab status: path=%s body=%v", gotPath, got)
	}
}

func TestAstraAgentP14WorkerHeartbeatAndAlerts(t *testing.T) {
	db := astraP14TestDB(t)
	seedNow := int64(10000)
	if err := model.HeartbeatAstraAgentWorker("w-online", "host-a", 11, seedNow); err != nil {
		t.Fatal(err)
	}
	if err := model.HeartbeatAstraAgentWorker("w-online", "host-a", 11, seedNow+20); err != nil {
		t.Fatal(err)
	}
	if err := model.HeartbeatAstraAgentWorker("w-stale", "host-b", 22, seedNow); err != nil {
		t.Fatal(err)
	}
	var online model.AstraAgentWorker
	if err := db.Where("worker_id = ?", "w-online").First(&online).Error; err != nil {
		t.Fatal(err)
	}
	if online.StartedAt != seedNow || online.LastHeartbeatAt != seedNow+20 {
		t.Fatalf("heartbeat should preserve started_at and refresh last_heartbeat_at: %+v", online)
	}
	realNow := time.Now().Unix()
	_ = db.Model(&model.AstraAgentWorker{}).Where("worker_id = ?", "w-online").Updates(map[string]any{"last_heartbeat_at": realNow}).Error
	_ = db.Model(&model.AstraAgentWorker{}).Where("worker_id = ?", "w-stale").Updates(map[string]any{"last_heartbeat_at": realNow - 120}).Error
	stats, err := model.GetAstraAgentQueueStats(0)
	if err != nil {
		t.Fatal(err)
	}
	if stats.WorkersTotal != 2 || stats.WorkersOnline != 1 || stats.WorkersStale != 1 {
		t.Fatalf("unexpected worker stats: %+v", stats)
	}
	alerts := astraAgentQueueAlerts(stats)
	joined := strings.Join(alerts, "|")
	if !strings.Contains(joined, "心跳超时") {
		t.Fatalf("expected stale worker alert: %v", alerts)
	}
}
