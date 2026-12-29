package controller

import (
	"testing"

	"github.com/badhope/astra/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestAstraAgentCSVSafe(t *testing.T) {
	cases := map[string]string{
		"normal":    "normal",
		"=1+1":      "'=1+1",
		"+cmd":      "'+cmd",
		"-2":        "'-2",
		"@import":   "'@import",
		"  hello  ": "hello",
		"中文内容":      "中文内容",
		"":          "",
	}
	for in, want := range cases {
		if got := astraAgentCSVSafe(in); got != want {
			t.Fatalf("csv safe(%q)=%q want %q", in, got, want)
		}
	}
}

func TestAstraAgentEnterpriseQueries(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB })
	if err := db.AutoMigrate(&model.AstraAgentTeamAudit{}, &model.AstraAgentProject{}, &model.AstraAgentTask{}); err != nil {
		t.Fatal(err)
	}
	p := &model.AstraAgentProject{TeamId: 9, UserId: 1, Name: "team project"}
	if err := db.Create(p).Error; err != nil {
		t.Fatal(err)
	}
	now := int64(1700000000)
	tasks := []*model.AstraAgentTask{
		{UserId: 1, ProjectId: p.Id, Title: "t1", Model: "m1", Status: "done", CostQuota: 1200, CreatedAt: now},
		{UserId: 2, ProjectId: p.Id, Title: "t2", Model: "m2", Status: "done", CostQuota: 800, CreatedAt: now + 10},
	}
	for _, task := range tasks {
		if err := db.Create(task).Error; err != nil {
			t.Fatal(err)
		}
	}
	rows, err := model.ListAstraAgentTeamTasksForCost(9, now-1, now+100, 100)
	if err != nil || len(rows) != 2 {
		t.Fatalf("cost tasks = %d err=%v", len(rows), err)
	}
	audits := []*model.AstraAgentTeamAudit{
		{TeamId: 9, UserId: 1, Username: "u1", Action: "task.create", ResourceType: "task", ResourceId: 1, CreatedAt: now},
		{TeamId: 9, UserId: 2, Username: "u2", Action: "project.delete", ResourceType: "project", ResourceId: 2, CreatedAt: now + 5},
		{TeamId: 10, UserId: 3, Username: "u3", Action: "other", CreatedAt: now},
	}
	for _, a := range audits {
		if err := db.Create(a).Error; err != nil {
			t.Fatal(err)
		}
	}
	got, err := model.ListAstraAgentTeamAuditsForExport(9, "", "", 0, 0, 100)
	if err != nil || len(got) != 2 {
		t.Fatalf("team audits = %d err=%v", len(got), err)
	}
	got2, err := model.ListAstraAgentTeamAuditsForExport(9, "task.create", "", 0, 0, 100)
	if err != nil || len(got2) != 1 || got2[0].Action != "task.create" {
		t.Fatalf("filtered audits = %+v err=%v", got2, err)
	}
}
