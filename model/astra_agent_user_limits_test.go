package model

import (
	"errors"
	"testing"
	"time"

	"github.com/badhope/astra/common"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func astraAgentResourceTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := DB
	DB = db
	common.OptionMapRWMutex.Lock()
	oldMap := common.OptionMap
	common.OptionMap = map[string]string{}
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		DB = oldDB
		common.OptionMapRWMutex.Lock()
		common.OptionMap = oldMap
		common.OptionMapRWMutex.Unlock()
	})
	if err := db.AutoMigrate(&Option{}, &AstraAgentTask{}, &AstraAgentTraceEvent{}, &AstraAgentUserLimit{}); err != nil {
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

func TestAstraAgentResourcePolicyAndUserLimits(t *testing.T) {
	astraAgentResourceTestDB(t)

	policy := AstraAgentResourcePolicy{
		TotalConcurrency: 4, MaxActivePerUser: 4,
		FreeUserConcurrency: 1, PaidUserConcurrency: 2,
		FreeDailyTasks: 2, PaidDailyTasks: 5, ByokDailyTasks: 6,
		MaxProjectsPerUser: 3,
	}
	if err := SaveAstraAgentResourcePolicy(policy); err != nil {
		t.Fatalf("save policy: %v", err)
	}
	got := GetAstraAgentResourcePolicy()
	if got.MaxActivePerUser != 4 || got.FreeDailyTasks != 2 || got.MaxProjectsPerUser != 3 {
		t.Fatalf("unexpected stored policy: %+v", got)
	}

	if err := UpsertAstraAgentUserLimit(&AstraAgentUserLimit{
		UserId: 201, Plan: "pro", MaxActiveTasks: 5, FreeRunning: 2, PaidRunning: 3,
		FreeDailyTasks: 20, PaidDailyTasks: -1, ByokDailyTasks: 0, MaxProjects: 7, Note: "test",
	}); err != nil {
		t.Fatalf("save user limit: %v", err)
	}

	eff201 := GetAstraAgentUserEffectiveLimits(201)
	if eff201.Plan != "pro" || eff201.MaxActiveTasks != 5 || eff201.FreeRunning != 2 || eff201.PaidRunning != 3 {
		t.Fatalf("unexpected effective limits for 201: %+v", eff201)
	}
	if eff201.FreeDailyTasks != 20 || eff201.PaidDailyTasks != 0 || eff201.ByokDailyTasks != 6 || eff201.MaxProjects != 7 {
		t.Fatalf("unexpected daily/project limits for 201: %+v", eff201)
	}

	eff202 := GetAstraAgentUserEffectiveLimits(202)
	if eff202.Plan != "default" || eff202.MaxActiveTasks != 4 || eff202.FreeRunning != 1 || eff202.PaidRunning != 2 {
		t.Fatalf("unexpected effective limits for 202: %+v", eff202)
	}
	if eff202.FreeDailyTasks != 2 || eff202.PaidDailyTasks != 5 || eff202.ByokDailyTasks != 6 || eff202.MaxProjects != 3 {
		t.Fatalf("unexpected inherited limits for 202: %+v", eff202)
	}

	if err := DeleteAstraAgentUserLimit(201); err != nil {
		t.Fatal(err)
	}
	eff201 = GetAstraAgentUserEffectiveLimits(201)
	if eff201.Plan != "default" || eff201.MaxActiveTasks != 4 || eff201.FreeDailyTasks != 2 {
		t.Fatalf("delete should restore global defaults: %+v", eff201)
	}
}

func TestAstraAgentUserLimitsEnforcedInCreateAndClaim(t *testing.T) {
	astraAgentResourceTestDB(t)
	if err := SaveAstraAgentResourcePolicy(AstraAgentResourcePolicy{
		FreeDailyTasks: 2, MaxActivePerUser: 4, FreeUserConcurrency: 1,
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	mk := func(uid int, title string) *AstraAgentTask {
		return &AstraAgentTask{
			UserId: uid, Title: title, Prompt: "p", Model: "m", Group: "free",
			PermissionMode: "plan", Status: "queued", StepsJson: "[]",
			Priority: 0, Confirmed: true, CreatedAt: now, UpdatedAt: now, LastProgressAt: now,
		}
	}
	// 用户 201 覆盖免费每日 20、活跃 2；不应被全局 2 个限制。
	if err := UpsertAstraAgentUserLimit(&AstraAgentUserLimit{UserId: 201, Plan: "pro", MaxActiveTasks: 2, FreeRunning: 1, FreeDailyTasks: 20}); err != nil {
		t.Fatal(err)
	}
	if ok, err := CreateAstraAgentTaskWithActiveLimit(mk(201, "u201-a"), 0); err != nil || !ok {
		t.Fatalf("u201 first create: ok=%v err=%v", ok, err)
	}
	if ok, err := CreateAstraAgentTaskWithActiveLimit(mk(201, "u201-b"), 0); err != nil || !ok {
		t.Fatalf("u201 second create: ok=%v err=%v", ok, err)
	}
	if ok, err := CreateAstraAgentTaskWithActiveLimit(mk(201, "u201-c"), 0); err != nil || ok {
		t.Fatalf("u201 third should hit active limit 2: ok=%v err=%v", ok, err)
	}
	// 全局默认免费每日 2 个：用户 202 继承默认。
	if ok, err := CreateAstraAgentTaskWithActiveLimit(mk(202, "a"), 0); err != nil || !ok {
		t.Fatalf("create a: ok=%v err=%v", ok, err)
	}
	if ok, err := CreateAstraAgentTaskWithActiveLimit(mk(202, "b"), 0); err != nil || !ok {
		t.Fatalf("create b: ok=%v err=%v", ok, err)
	}
	if ok, err := CreateAstraAgentTaskWithActiveLimit(mk(202, "c"), 0); ok || !errors.Is(err, ErrAstraAgentDailyTaskLimit) {
		t.Fatalf("third should hit daily limit: ok=%v err=%v", ok, err)
	}

	// 领取：201 免费并发被覆盖为 1，第一条 running 后第二条应继续留在队列。
	first, err := ClaimNextAstraAgentTask(0, "worker-test", now, now+60)
	if err != nil || first == nil {
		t.Fatalf("first claim: task=%v err=%v", first, err)
	}
	if first.UserId != 201 {
		t.Fatalf("expected 201 task first by queue order, got user %d", first.UserId)
	}
	second, err := ClaimNextAstraAgentTask(0, "worker-test", now, now+60)
	if err != nil {
		t.Fatal(err)
	}
	if second != nil && second.UserId == 201 {
		t.Fatalf("201 free running limit 1 should block second claim, got task %d", second.Id)
	}
	if second == nil {
		t.Fatalf("user 202 should still be claimable")
	}
}

func TestAstraAgentAdminHasNoPerUserQuotas(t *testing.T) {
	db := astraAgentResourceTestDB(t)
	if err := SaveAstraAgentResourcePolicy(AstraAgentResourcePolicy{
		MaxActivePerUser: 1, FreeDailyTasks: 1, PaidDailyTasks: 1, ByokDailyTasks: 1,
		FreeUserConcurrency: 1, PaidUserConcurrency: 1, MaxProjectsPerUser: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("UPDATE users SET role = ? WHERE id = ?", common.RoleAdminUser, 299).Error; err != nil {
		t.Fatal(err)
	}
	if !IsAdminUser(299) {
		t.Fatal("user 299 should be recognized as administrator")
	}
	if err := UpsertAstraAgentUserLimit(&AstraAgentUserLimit{UserId: 299, MaxActiveTasks: 1, FreeDailyTasks: 1, MaxProjects: 1}); err != nil {
		t.Fatal(err)
	}
	eff := GetAstraAgentUserEffectiveLimits(299)
	if eff.MaxActiveTasks != -1 || eff.FreeRunning != -1 || eff.PaidRunning != -1 || eff.MaxProjects != -1 {
		t.Fatalf("admin effective limits should be unlimited (-1), got %+v", eff)
	}
	if eff.FreeDailyTasks != 0 || eff.PaidDailyTasks != 0 || eff.ByokDailyTasks != 0 {
		t.Fatalf("admin daily limits should be unlimited (0), got %+v", eff)
	}
	now := time.Now().Unix()
	for i := 0; i < 5; i++ {
		task := &AstraAgentTask{
			UserId: 299, Title: "admin-" + string(rune('a'+i)), Prompt: "p", Model: "m", Group: "free",
			PermissionMode: "plan", Status: "queued", StepsJson: "[]",
			Priority: 0, Confirmed: true, CreatedAt: now, UpdatedAt: now, LastProgressAt: now,
		}
		if ok, err := CreateAstraAgentTaskWithActiveLimit(task, 0); err != nil || !ok {
			t.Fatalf("admin task %d should bypass daily/active limits: ok=%v err=%v", i, ok, err)
		}
	}
	// 普通用户仍受限，确认管理员豁免不是全局关闭。
	normal := &AstraAgentTask{
		UserId: 202, Title: "normal", Prompt: "p", Model: "m", Group: "free",
		PermissionMode: "plan", Status: "queued", StepsJson: "[]",
		Priority: 0, Confirmed: true, CreatedAt: now, UpdatedAt: now, LastProgressAt: now,
	}
	if ok, err := CreateAstraAgentTaskWithActiveLimit(normal, 0); err != nil || !ok {
		t.Fatalf("normal user first task: ok=%v err=%v", ok, err)
	}
	normal2 := *normal
	normal2.Id = 0
	normal2.Title = "normal-2"
	if ok, err := CreateAstraAgentTaskWithActiveLimit(&normal2, 0); ok || !errors.Is(err, ErrAstraAgentDailyTaskLimit) {
		t.Fatalf("normal user should still be limited: ok=%v err=%v", ok, err)
	}
}
