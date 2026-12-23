package controller

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestXjAgentSpecValidationAndModel(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB })
	if err := db.AutoMigrate(&model.XjAgentProject{}, &model.XjAgentSpec{}, &model.XjAgentTask{}); err != nil {
		t.Fatal(err)
	}
	project := &model.XjAgentProject{UserId: 7, Name: "spec-demo"}
	if err := db.Create(project).Error; err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	w, _ := gin.CreateTestContext(httptest.NewRecorder())
	if _, _, _, _, ok := xjAgentSpecValidate(w, "", "", "need", "ok"); ok {
		t.Fatal("empty title must fail")
	}
	title, problem, reqs, acc, ok := xjAgentSpecValidate(w, " 登录改造 ", " 现状 ", " 支持 OAuth ", " 单测通过 ")
	if !ok || title != "登录改造" || problem != "现状" || reqs != "支持 OAuth" || acc != "单测通过" {
		t.Fatalf("unexpected validate result: %q %q %q %q %v", title, problem, reqs, acc, ok)
	}
	sp := &model.XjAgentSpec{ProjectId: project.Id, UserId: 7, Title: title, Requirements: reqs, Acceptance: acc, Status: "approved"}
	if err := model.CreateXjAgentSpec(sp); err != nil {
		t.Fatal(err)
	}
	got, err := model.GetXjAgentSpec(sp.Id)
	if err != nil || got.Title != title {
		t.Fatalf("get spec: %v %+v", err, got)
	}
	model.IncrementXjAgentSpecTaskCount(sp.Id)
	model.IncrementXjAgentSpecTaskCount(sp.Id)
	items, _ := model.ListXjAgentSpecsByProject(project.Id, 10)
	if len(items) != 1 || items[0].TaskCount != 2 {
		t.Fatalf("task count not incremented: %+v", items)
	}
	if err := model.UpdateXjAgentSpec(sp.Id, map[string]any{"status": "archived"}); err != nil {
		t.Fatal(err)
	}
	if err := model.DeleteXjAgentSpec(sp.Id); err != nil {
		t.Fatal(err)
	}
	if _, err := model.GetXjAgentSpec(sp.Id); err == nil {
		t.Fatal("deleted spec should not be found")
	}
	// 长度上限：超长需求拒绝。
	if _, _, _, _, ok := xjAgentSpecValidate(w, "t", "", strings.Repeat("长", xjAgentSpecMaxReq+1), ""); ok {
		t.Fatal("oversized requirements must fail")
	}
}

func TestXjAgentSpecDraftAndLinks(t *testing.T) {
	task := &model.XjAgentTask{Title: " 登录支持 OAuth ", Prompt: "现在只有密码登录，请支持 OAuth", Goal: "接入 GitHub OAuth 并保留密码登录", AcceptanceCriteria: "1. 单测通过\n2. 登录页有入口", GoalStatus: "passed"}
	title, problem, reqs, acc := xjAgentSpecDraftFromTask(task)
	if title != "登录支持 OAuth" || problem == "" || reqs != "接入 GitHub OAuth 并保留密码登录" || acc != "1. 单测通过\n2. 登录页有入口" {
		t.Fatalf("unexpected draft: %q %q %q %q", title, problem, reqs, acc)
	}
	if _, _, _, a := xjAgentSpecDraftFromTask(&model.XjAgentTask{Title: "修复空指针", Prompt: "崩溃"}); !strings.Contains(a, "diagnostics") {
		t.Fatalf("expected fallback acceptance, got %q", a)
	}
	if got := xjAgentSpecRepoWebBase("https://github.com/acme/demo.git"); got != "https://github.com/acme/demo" {
		t.Fatalf("repo web base = %q", got)
	}
	if got := xjAgentSpecRepoWebBase("https://evil.com/a/b"); got != "" {
		t.Fatalf("unsupported repo host should be empty: %q", got)
	}
	if got := xjAgentSpecClip(strings.Repeat("长", 10), 5); got != "长长长长…" {
		t.Fatalf("clip = %q", got)
	}
}
