package controller

import (
	"strings"
	"testing"

	"github.com/badhope/astra/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestAstraAgentBlackboardTools(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB })
	if err := db.AutoMigrate(&model.AstraAgentBlackboardEntry{}); err != nil {
		t.Fatal(err)
	}
	if _, err := astraAgentBlackboardWriteTool(0, `{"key":"a","content":"b"}`); err == nil {
		t.Fatal("missing task must fail")
	}
	if _, err := astraAgentBlackboardWriteTool(11, `{"key":"","content":"b"}`); err == nil {
		t.Fatal("empty key must fail")
	}
	if _, err := astraAgentBlackboardWriteTool(11, `{"key":"plan","content":""}`); err == nil {
		t.Fatal("empty content must fail")
	}
	if _, err := astraAgentBlackboardWriteTool(11, `{"key":"plan","content":"`+strings.Repeat("长", 4001)+`"}`); err == nil {
		t.Fatal("oversized content must fail")
	}
	out, err := astraAgentBlackboardWriteTool(11, `{"key":"plan","author":"researcher","content":"先读 controller/astra_agent.go"}`)
	if err != nil || !strings.Contains(out, "已写入") {
		t.Fatalf("write failed: %q %v", out, err)
	}
	// 同 key 覆盖更新。
	if _, err := astraAgentBlackboardWriteTool(11, `{"key":"plan","author":"coder","content":"已修改 astra_agent.go 并补测试"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := astraAgentBlackboardWriteTool(11, `{"key":"files","content":"controller/astra_agent.go"}`); err != nil {
		t.Fatal(err)
	}
	row, _ := model.GetAstraAgentBlackboardEntry(11, "plan")
	if row == nil || !strings.Contains(row.Content, "已修改") || row.Author != "coder" {
		t.Fatalf("upsert not applied: %+v", row)
	}
	read, err := astraAgentBlackboardReadTool(11, `{}`)
	if err != nil || !strings.Contains(read, "## plan") || !strings.Contains(read, "## files") {
		t.Fatalf("list read failed: %q %v", read, err)
	}
	one, err := astraAgentBlackboardReadTool(11, `{"key":"plan"}`)
	if err != nil || !strings.Contains(one, "已修改") || strings.Contains(one, "## files") {
		t.Fatalf("single read failed: %q %v", one, err)
	}
	// 任务隔离：其他任务读不到 11 的黑板。
	other, err := astraAgentBlackboardReadTool(12, `{}`)
	if err != nil || !strings.Contains(other, "为空") {
		t.Fatalf("task isolation failed: %q %v", other, err)
	}
}
