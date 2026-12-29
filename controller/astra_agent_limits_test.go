package controller

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/badhope/astra/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func astraLimitsTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "limits.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB })
	if err := db.AutoMigrate(&model.AstraAgentTask{}, &model.AstraAgentTraceEvent{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE IF NOT EXISTS users (id integer primary key, role integer not null default 1)").Error; err != nil {
		t.Fatal(err)
	}
	for uid := 1; uid <= 300; uid++ {
		if err := db.Exec("INSERT OR IGNORE INTO users (id) VALUES (?)", uid).Error; err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestAstraAgentConcurrencyLimitsEnv(t *testing.T) {
	t.Setenv("ASTRA_AGENT_TOTAL_CONCURRENCY", "4")
	t.Setenv("ASTRA_AGENT_PAID_CONCURRENCY", "3")
	t.Setenv("ASTRA_AGENT_FREE_CONCURRENCY", "1")
	if got := astraAgentTotalConcurrencyLimit(); got != 4 {
		t.Fatalf("total concurrency = %d, want 4", got)
	}
	if got := astraAgentPaidConcurrencyLimit(); got != 3 {
		t.Fatalf("paid concurrency = %d, want 3", got)
	}
	if got := astraAgentFreeConcurrencyLimit(); got != 1 {
		t.Fatalf("free concurrency = %d, want 1", got)
	}
	t.Setenv("ASTRA_AGENT_PAID_CONCURRENCY", "99") // 非法值回退默认
	if got := astraAgentPaidConcurrencyLimit(); got != 4 {
		t.Fatalf("invalid paid concurrency fallback = %d, want 4", got)
	}
}

func TestAstraAgentDailyTaskQuota(t *testing.T) {
	db := astraLimitsTestDB(t)
	t.Setenv("ASTRA_AGENT_FREE_DAILY_TASKS", "2")
	t.Setenv("ASTRA_AGENT_FREE_USER_CONCURRENCY", "1")
	now := time.Now().Unix()
	mk := func(uid int, group string, priority int, title string) *model.AstraAgentTask {
		return &model.AstraAgentTask{
			UserId: uid, Title: title, Prompt: "p", Model: "m", Group: group,
			PermissionMode: "plan", Status: "queued", StepsJson: "[]",
			Priority: priority, Confirmed: true, CreatedAt: now, UpdatedAt: now, LastProgressAt: now,
		}
	}
	t1 := mk(101, "free", 0, "free-1")
	if created, err := model.CreateAstraAgentTaskWithActiveLimit(t1, model.AstraAgentMaxActiveTasksPerUser); err != nil || !created {
		t.Fatalf("free-1 created=%v err=%v", created, err)
	}
	t2 := mk(101, "free", 0, "free-2")
	if created, err := model.CreateAstraAgentTaskWithActiveLimit(t2, model.AstraAgentMaxActiveTasksPerUser); err != nil || !created {
		t.Fatalf("free-2 created=%v err=%v", created, err)
	}
	t3 := mk(101, "free", 0, "free-3")
	if created, err := model.CreateAstraAgentTaskWithActiveLimit(t3, model.AstraAgentMaxActiveTasksPerUser); created || !errors.Is(err, model.ErrAstraAgentDailyTaskLimit) {
		t.Fatalf("free-3 should hit daily quota, created=%v err=%v", created, err)
	}
	// 其他用户不受影响；付费档位也不应与免费额度混用
	other := mk(102, "free", 0, "other-free")
	if created, err := model.CreateAstraAgentTaskWithActiveLimit(other, model.AstraAgentMaxActiveTasksPerUser); err != nil || !created {
		t.Fatalf("other user free created=%v err=%v", created, err)
	}
	paid := mk(101, "default", 1, "paid-1")
	if created, err := model.CreateAstraAgentTaskWithActiveLimit(paid, model.AstraAgentMaxActiveTasksPerUser); err != nil || !created {
		t.Fatalf("paid task should not consume free quota: created=%v err=%v", created, err)
	}
	// 追问也计入当日免费额度
	if err := model.CheckAstraAgentDailyFollowupLimit(t1); !errors.Is(err, model.ErrAstraAgentDailyTaskLimit) {
		t.Fatalf("followup should be blocked by daily quota, err=%v", err)
	}
	if !strings.Contains(model.ErrAstraAgentDailyTaskLimit.Error(), "配额") {
		t.Fatal("unexpected daily quota sentinel")
	}

	// 昨天创建的任务不计入今天额度，但今天新增的 task_followup 事件要计入
	oldTask := mk(103, "free", 0, "yesterday")
	oldTask.CreatedAt = now - 48*3600
	if err := db.Create(oldTask).Error; err != nil {
		t.Fatal(err)
	}
	t.Setenv("ASTRA_AGENT_FREE_DAILY_TASKS", "1")
	if err := model.CheckAstraAgentDailyFollowupLimit(oldTask); err != nil {
		t.Fatalf("no followup today yet, err=%v", err)
	}
	if err := db.Create(&model.AstraAgentTraceEvent{TaskId: oldTask.Id, Kind: "task_followup", CreatedAt: now}).Error; err != nil {
		t.Fatal(err)
	}
	if err := model.CheckAstraAgentDailyFollowupLimit(oldTask); !errors.Is(err, model.ErrAstraAgentDailyTaskLimit) {
		t.Fatalf("second followup should be blocked, err=%v", err)
	}
}

func TestAstraAgentPerUserRunningCap(t *testing.T) {
	db := astraLimitsTestDB(t)
	t.Setenv("ASTRA_AGENT_FREE_USER_CONCURRENCY", "1")
	t.Setenv("ASTRA_AGENT_PAID_USER_CONCURRENCY", "2")
	now := time.Now().Unix()
	mk := func(uid int, status string, priority int, title string, created int64) *model.AstraAgentTask {
		task := &model.AstraAgentTask{
			UserId: uid, Title: title, Prompt: "p", Model: "m", Group: "default",
			PermissionMode: "plan", Status: status, StepsJson: "[]", Priority: priority,
			Confirmed: true, CreatedAt: created, UpdatedAt: created, LastProgressAt: created,
		}
		if err := db.Create(task).Error; err != nil {
			t.Fatal(err)
		}
		return task
	}

	// 免费用户已有 1 个 running，不再领取其 queued 任务；其他用户可正常领取
	mk(201, "running", 0, "free-running", now-10)
	mk(201, "queued", 0, "free-queued-blocked", now-5)
	got, err := model.ClaimNextAstraAgentTask(0, "w-free", now, now+90)
	if err != nil || got != nil {
		t.Fatalf("free user over running cap must not claim, got=%+v err=%v", got, err)
	}
	other := mk(202, "queued", 0, "free-other", now-1)
	got, err = model.ClaimNextAstraAgentTask(0, "w-free", now+1, now+91)
	if err != nil || got == nil || got.Id != other.Id {
		t.Fatalf("other user should be claimed, got=%+v err=%v", got, err)
	}

	// 付费用户最多 2 个 running：第 3 个排队不领取；另一付费用户可领取
	mk(301, "running", 1, "paid-run-1", now-10)
	mk(301, "running", 1, "paid-run-2", now-9)
	mk(301, "queued", 1, "paid-blocked", now-5)
	got, err = model.ClaimNextAstraAgentTask(1, "w-paid", now+2, now+92)
	if err != nil || got != nil {
		t.Fatalf("paid user over running cap must not claim, got=%+v err=%v", got, err)
	}
	paidOther := mk(302, "queued", 1, "paid-other", now-1)
	got, err = model.ClaimNextAstraAgentTask(1, "w-paid", now+3, now+93)
	if err != nil || got == nil || got.Id != paidOther.Id {
		t.Fatalf("other paid user should be claimed, got=%+v err=%v", got, err)
	}
}
