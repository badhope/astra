package controller

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestXjAgentRememberProjectTool(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB })
	if err := db.AutoMigrate(&model.XjAgentProject{}, &model.XjAgentTask{}, &model.XjAgentTaskEvent{}, &model.XjAgentTraceEvent{}); err != nil {
		t.Fatal(err)
	}
	project := &model.XjAgentProject{UserId: 7, Name: "demo", Memory: "- [约定] 已有约定"}
	if err := db.Create(project).Error; err != nil {
		t.Fatal(err)
	}
	task := &model.XjAgentTask{UserId: 7, ProjectId: project.Id, Title: "t", Prompt: "p", Status: "running"}
	if err := db.Create(task).Error; err != nil {
		t.Fatal(err)
	}
	msg, err := xjAgentRememberProjectTool(task.Id, 7, `{"note":"运行 go test ./controller 验证后端","category":"command"}`)
	if err != nil || !strings.Contains(msg, "已追加") {
		t.Fatalf("remember failed: msg=%q err=%v", msg, err)
	}
	var got model.XjAgentProject
	if err := db.First(&got, project.Id).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.Memory, "- [命令] 运行 go test ./controller 验证后端") || !strings.Contains(got.Memory, "已有约定") {
		t.Fatalf("project memory not appended correctly: %q", got.Memory)
	}
	// 重复内容去重，不重复追加。
	dup, err := xjAgentRememberProjectTool(task.Id, 7, "运行 go test ./controller 验证后端")
	if err != nil || !strings.Contains(dup, "已经存在") {
		t.Fatalf("duplicate should be deduped: msg=%q err=%v", dup, err)
	}
	// 无项目绑定的任务不能写项目记忆。
	noProj := &model.XjAgentTask{UserId: 7, ProjectId: 0, Title: "t", Prompt: "p", Status: "running"}
	if err := db.Create(noProj).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := xjAgentRememberProjectTool(noProj.Id, 7, "note"); err == nil {
		t.Fatal("task without project must fail")
	}
	// 非项目成员不能写。
	if _, err := xjAgentRememberProjectTool(task.Id, 999, "note"); err == nil {
		t.Fatal("non-member must not write project memory")
	}
	// 单条超长拒绝。
	if _, err := xjAgentRememberProjectTool(task.Id, 7, strings.Repeat("长", xjAgentRememberMaxNote+1)); err == nil {
		t.Fatal("oversized note must fail")
	}
}
