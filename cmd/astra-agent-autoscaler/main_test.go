package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestPlanScaleActionsScaleUp(t *testing.T) {
	s := workerSnapshot{
		Queued: 2, Running: 0, TotalLimit: 2, WorkerMaxTasks: 1, OnlineWorkers: 1,
		RunningByExtra: map[int]int64{}, ActiveExtra: map[int]bool{2: false, 3: false},
	}
	actions := planScaleActions(s, 0, 0, 120, 2)
	if len(actions) != 1 || actions[0].Action != "start" || actions[0].Index != 2 {
		t.Fatalf("expected start 2, got %+v", actions)
	}
	// 已有一个额外 Worker 在线时不应重复启动。
	s.OnlineWorkers = 2
	s.ActiveExtra[2] = true
	actions = planScaleActions(s, 1, 0, 120, 2)
	if len(actions) != 0 {
		t.Fatalf("expected no action with 2 online workers, got %+v", actions)
	}
	// 总并发上限大于当前在线数时按需要补足额外 Worker，但受 maxExtra 限制。
	s = workerSnapshot{
		Queued: 10, Running: 0, TotalLimit: 4, WorkerMaxTasks: 1, OnlineWorkers: 1,
		RunningByExtra: map[int]int64{}, ActiveExtra: map[int]bool{2: false, 3: false},
	}
	actions = planScaleActions(s, 0, 0, 120, 1)
	if len(actions) != 1 || actions[0].Action != "start" || actions[0].Index != 2 {
		t.Fatalf("maxExtra should cap scale-up, got %+v", actions)
	}
}

func TestPlanScaleActionsIdleScaleDown(t *testing.T) {
	s := workerSnapshot{
		Queued: 0, Running: 0, TotalLimit: 2, WorkerMaxTasks: 1, OnlineWorkers: 2,
		RunningByExtra: map[int]int64{}, ActiveExtra: map[int]bool{2: true, 3: false},
	}
	if actions := planScaleActions(s, 1, 60, 120, 2); len(actions) != 0 {
		t.Fatalf("cooldown should prevent scale-down, got %+v", actions)
	}
	actions := planScaleActions(s, 1, 120, 120, 2)
	if len(actions) != 1 || actions[0].Action != "stop" || actions[0].Index != 2 {
		t.Fatalf("expected stop 2 after cooldown, got %+v", actions)
	}
	// 额外 Worker 仍有运行任务时绝不缩容。
	s.RunningByExtra = map[int]int64{2: 1}
	s.Queued = 1
	s.Running = 2
	s.TotalLimit = 2
	if actions := planScaleActions(s, 1, 999, 120, 2); len(actions) != 0 {
		t.Fatalf("busy extra worker must not be stopped, got %+v", actions)
	}
}

func TestExtraUnitAndIndexParsing(t *testing.T) {
	if got := extraUnit("astra-agent-worker@", 2); got != "astra-agent-worker@2.service" {
		t.Fatalf("unit = %q", got)
	}
	if got := parseExtraIndex("worker-extra-3-123-999", "", 2); got != 3 {
		t.Fatalf("index = %d", got)
	}
	if got := parseExtraIndex("worker-main-123-1", "", 2); got != 0 {
		t.Fatalf("main worker should not parse as extra, got %d", got)
	}
}

func TestReconcileInvokesSystemctlForQueuedTasks(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "queue.db")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`CREATE TABLE astra_agent_tasks (id INTEGER PRIMARY KEY, status TEXT, worker_id TEXT)`,
		`CREATE TABLE astra_agent_workers (worker_id TEXT PRIMARY KEY, last_heartbeat_at INTEGER)`,
		`CREATE TABLE options (key TEXT PRIMARY KEY, value TEXT)`,
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	_ = db.Exec(`INSERT INTO astra_agent_tasks (status, worker_id) VALUES ('queued',''), ('queued','')`).Error
	_ = db.Exec(`INSERT INTO astra_agent_workers (worker_id,last_heartbeat_at) VALUES ('worker-main-1-1',?)`, time.Now().Unix()).Error
	if sqlDB, err := db.DB(); err == nil {
		_ = sqlDB.Close()
	}
	fakeDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(fakeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(dir, "systemctl.log")
	fake := "#!/bin/sh\necho \"$@\" >> " + logPath + "\nif [ \"$1\" = \"is-active\" ]; then exit 1; fi\nexit 0\n"
	if err := os.WriteFile(filepath.Join(fakeDir, "systemctl"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeDir+":"+os.Getenv("PATH"))
	cfg := autoscalerConfig{
		DBPath: dbPath, TotalLimitFallback: 2, WorkerMaxTasks: 1, MaxExtra: 2, IdleSeconds: 120,
		StatePath: filepath.Join(dir, "state.json"), BaseUnit: "astra-agent-worker.service",
		ExtraUnitPrefix: "astra-agent-worker@",
	}
	snap, actions, err := reconcile(cfg, time.Now())
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if snap.Queued != 2 || len(actions) != 1 || actions[0].Action != "start" || actions[0].Index != 2 {
		t.Fatalf("unexpected reconcile result: snap=%+v actions=%+v", snap, actions)
	}
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "start astra-agent-worker@2.service") {
		t.Fatalf("expected systemctl start call, got %q", string(raw))
	}
}
