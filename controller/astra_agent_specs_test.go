package controller

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestAstraAgentSpecValidationAndModel(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB })
	if err := db.AutoMigrate(&model.AstraAgentProject{}, &model.AstraAgentSpec{}, &model.AstraAgentTask{}); err != nil {
		t.Fatal(err)
	}
	project := &model.AstraAgentProject{UserId: 7, Name: "spec-demo"}
	if err := db.Create(project).Error; err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	w, _ := gin.CreateTestContext(httptest.NewRecorder())
	if _, _, _, _, ok := astraAgentSpecValidate(w, "", "", "need", "ok"); ok {
		t.Fatal("empty title must fail")
	}
	title, problem, reqs, acc, ok := astraAgentSpecValidate(w, " 登录改造 ", " 现状 ", " 支持 OAuth ", " 单测通过 ")
	if !ok || title != "登录改造" || problem != "现状" || reqs != "支持 OAuth" || acc != "单测通过" {
		t.Fatalf("unexpected validate result: %q %q %q %q %v", title, problem, reqs, acc, ok)
	}
	sp := &model.AstraAgentSpec{ProjectId: project.Id, UserId: 7, Title: title, Requirements: reqs, Acceptance: acc, Status: "approved"}
	if err := model.CreateAstraAgentSpec(sp); err != nil {
		t.Fatal(err)
	}
	got, err := model.GetAstraAgentSpec(sp.Id)
	if err != nil || got.Title != title {
		t.Fatalf("get spec: %v %+v", err, got)
	}
	model.IncrementAstraAgentSpecTaskCount(sp.Id)
	model.IncrementAstraAgentSpecTaskCount(sp.Id)
	items, _ := model.ListAstraAgentSpecsByProject(project.Id, 10)
	if len(items) != 1 || items[0].TaskCount != 2 {
		t.Fatalf("task count not incremented: %+v", items)
	}
	if err := model.UpdateAstraAgentSpec(sp.Id, map[string]any{"status": "archived"}); err != nil {
		t.Fatal(err)
	}
	if err := model.DeleteAstraAgentSpec(sp.Id); err != nil {
		t.Fatal(err)
	}
	if _, err := model.GetAstraAgentSpec(sp.Id); err == nil {
		t.Fatal("deleted spec should not be found")
	}
	// 长度上限：超长需求拒绝。
	if _, _, _, _, ok := astraAgentSpecValidate(w, "t", "", strings.Repeat("长", astraAgentSpecMaxReq+1), ""); ok {
		t.Fatal("oversized requirements must fail")
	}
}

func TestAstraAgentSpecDraftAndLinks(t *testing.T) {
	task := &model.AstraAgentTask{Title: " 登录支持 OAuth ", Prompt: "现在只有密码登录，请支持 OAuth", Goal: "接入 GitHub OAuth 并保留密码登录", AcceptanceCriteria: "1. 单测通过\n2. 登录页有入口", GoalStatus: "passed"}
	title, problem, reqs, acc := astraAgentSpecDraftFromTask(task)
	if title != "登录支持 OAuth" || problem == "" || reqs != "接入 GitHub OAuth 并保留密码登录" || acc != "1. 单测通过\n2. 登录页有入口" {
		t.Fatalf("unexpected draft: %q %q %q %q", title, problem, reqs, acc)
	}
	if _, _, _, a := astraAgentSpecDraftFromTask(&model.AstraAgentTask{Title: "修复空指针", Prompt: "崩溃"}); !strings.Contains(a, "diagnostics") {
		t.Fatalf("expected fallback acceptance, got %q", a)
	}
	if got := astraAgentSpecRepoWebBase("https://github.com/acme/demo.git"); got != "https://github.com/acme/demo" {
		t.Fatalf("repo web base = %q", got)
	}
	if got := astraAgentSpecRepoWebBase("https://evil.com/a/b"); got != "" {
		t.Fatalf("unsupported repo host should be empty: %q", got)
	}
	if got := astraAgentSpecClip(strings.Repeat("长", 10), 5); got != "长长长长…" {
		t.Fatalf("clip = %q", got)
	}
}
