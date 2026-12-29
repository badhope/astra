package controller

import (
	"fmt"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func astraPromptWithUser(userId int, fn func(*gin.Context)) func(*gin.Context) {
	return func(c *gin.Context) { c.Set("id", userId); fn(c) }
}

func TestAstraPromptTemplateCRUDAndBuiltinsHTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "m15.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	defer func() { model.DB = oldDB }()
	if err := db.AutoMigrate(&model.AstraPromptTemplate{}); err != nil {
		t.Fatal(err)
	}

	code, out := astraPerformJSON(t, http.MethodGet, "/prompts", nil, astraPromptWithUser(78, AstraAgentListPromptTemplates), nil)
	if code != 200 || out["success"] != true {
		t.Fatalf("list builtins code=%d out=%v", code, out)
	}
	data, _ := out["data"].(map[string]any)
	items, _ := data["items"].([]any)
	if len(items) != len(astraPromptBuiltins) {
		t.Fatalf("want %d builtins, got %d", len(astraPromptBuiltins), len(items))
	}
	foundReview := false
	for _, it := range items {
		m, _ := it.(map[string]any)
		if m["name"] == "review" && m["builtin"] == true && m["readonly"] == true && m["source"] == "builtin" {
			foundReview = true
		}
	}
	if !foundReview {
		t.Fatalf("builtin review missing: %v", items)
	}

	// 非法指令名
	code, out = astraPerformJSON(t, http.MethodPost, "/prompts", map[string]any{
		"name": "Bad Name", "title": "x", "content": "hello",
	}, astraPromptWithUser(78, AstraAgentCreatePromptTemplate), nil)
	if code != http.StatusBadRequest {
		t.Fatalf("invalid name should 400, got %d %v", code, out)
	}
	// 与内置指令冲突
	code, out = astraPerformJSON(t, http.MethodPost, "/prompts", map[string]any{
		"name": "review", "title": "x", "content": "hello",
	}, astraPromptWithUser(78, AstraAgentCreatePromptTemplate), nil)
	if code != http.StatusConflict {
		t.Fatalf("builtin name conflict should 409, got %d %v", code, out)
	}
	// 与对话系统命令冲突（模块 16 起系统命令名保留）
	for _, reserved := range []string{"compact", "fork", "rewind", "new", "export", "help"} {
		code, out = astraPerformJSON(t, http.MethodPost, "/prompts", map[string]any{
			"name": reserved, "title": "x", "content": "hello",
		}, astraPromptWithUser(78, AstraAgentCreatePromptTemplate), nil)
		if code != http.StatusConflict {
			t.Fatalf("reserved system command %s should 409, got %d %v", reserved, code, out)
		}
	}
	// 正常创建
	code, out = astraPerformJSON(t, http.MethodPost, "/prompts", map[string]any{
		"name": "Weekly", "title": "周报整理", "description": "把本周内容整理成周报", "content": "请整理周报：\n{{args}}",
	}, astraPromptWithUser(78, AstraAgentCreatePromptTemplate), nil)
	if code != 200 || out["success"] != true {
		t.Fatalf("create code=%d out=%v", code, out)
	}
	tpl, _ := out["data"].(map[string]any)["template"].(map[string]any)
	if tpl["name"] != "weekly" || tpl["title"] != "周报整理" || tpl["source"] != "user" || tpl["builtin"] != false {
		t.Fatalf("created template wrong: %v", tpl)
	}
	id := int(tpl["id"].(float64))
	if id <= 0 {
		t.Fatalf("template id invalid: %v", tpl)
	}
	// 重复创建
	code, out = astraPerformJSON(t, http.MethodPost, "/prompts", map[string]any{
		"name": "weekly", "title": "重复", "content": "x",
	}, astraPromptWithUser(78, AstraAgentCreatePromptTemplate), nil)
	if code != http.StatusConflict {
		t.Fatalf("duplicate should 409, got %d %v", code, out)
	}
	// 列表包含自定义 + 内置
	code, out = astraPerformJSON(t, http.MethodGet, "/prompts", nil, astraPromptWithUser(78, AstraAgentListPromptTemplates), nil)
	if code != 200 {
		t.Fatalf("list code=%d", code)
	}
	items, _ = out["data"].(map[string]any)["items"].([]any)
	if len(items) != len(astraPromptBuiltins)+1 {
		t.Fatalf("want %d items, got %d", len(astraPromptBuiltins)+1, len(items))
	}
	first, _ := items[0].(map[string]any)
	if first["name"] != "weekly" || first["source"] != "user" {
		t.Fatalf("user template should come first: %v", first)
	}
	// 其他用户不能改
	params := gin.Params{{Key: "id", Value: fmt.Sprintf("%d", id)}}
	code, _ = astraPerformJSON(t, http.MethodPut, "/prompts/1", map[string]any{
		"name": "weekly", "title": "hack", "content": "x",
	}, astraPromptWithUser(79, AstraAgentUpdatePromptTemplate), params)
	if code != http.StatusNotFound {
		t.Fatalf("other user update should 404, got %d", code)
	}
	// 本人更新（改名）
	code, out = astraPerformJSON(t, http.MethodPut, "/prompts/1", map[string]any{
		"name": "weekly-report", "title": "周报整理 2", "description": "新说明", "content": "请整理成周报：\n{{args}}",
	}, astraPromptWithUser(78, AstraAgentUpdatePromptTemplate), params)
	if code != 200 || out["success"] != true {
		t.Fatalf("update code=%d out=%v", code, out)
	}
	got, _ := model.GetAstraPromptTemplateById(id, 78)
	if got == nil || got.Name != "weekly-report" || got.Title != "周报整理 2" {
		t.Fatalf("updated row wrong: %+v", got)
	}
	// 改名撞内置
	code, _ = astraPerformJSON(t, http.MethodPut, "/prompts/1", map[string]any{
		"name": "polish", "title": "x", "content": "x",
	}, astraPromptWithUser(78, AstraAgentUpdatePromptTemplate), params)
	if code != http.StatusConflict {
		t.Fatalf("rename to builtin should 409, got %d", code)
	}
	// 改名撞对话系统命令
	code, out = astraPerformJSON(t, http.MethodPut, "/prompts/1", map[string]any{
		"name": "compact", "title": "x", "content": "x",
	}, astraPromptWithUser(78, AstraAgentUpdatePromptTemplate), params)
	if code != http.StatusConflict {
		t.Fatalf("rename to system command should 409, got %d %v", code, out)
	}
	// 其他用户不能删
	code, _ = astraPerformJSON(t, http.MethodDelete, "/prompts/1", nil, astraPromptWithUser(79, AstraAgentDeletePromptTemplate), params)
	if code != http.StatusNotFound {
		t.Fatalf("other user delete should 404, got %d", code)
	}
	// 本人删除
	code, out = astraPerformJSON(t, http.MethodDelete, "/prompts/1", nil, astraPromptWithUser(78, AstraAgentDeletePromptTemplate), params)
	if code != 200 || out["success"] != true {
		t.Fatalf("delete code=%d out=%v", code, out)
	}
	if row, _ := model.GetAstraPromptTemplateById(id, 78); row != nil {
		t.Fatalf("row should be deleted: %+v", row)
	}
}

func TestAstraPromptTemplateValidationAndLimit(t *testing.T) {
	if _, _, _, _, msg := astraPromptValidateTemplate("a", "t", "", "c"); msg == "" {
		t.Fatal("1-char name should fail")
	}
	if _, _, _, _, msg := astraPromptValidateTemplate("has space", "t", "", "c"); msg == "" {
		t.Fatal("name with space should fail")
	}
	if _, _, _, _, msg := astraPromptValidateTemplate("ok-name", "t", "", "   "); msg == "" {
		t.Fatal("empty content should fail")
	}
	name, title, desc, content, msg := astraPromptValidateTemplate("OK_Name-1", "", "", "你好 {{args}}")
	if msg != "" || name != "ok_name-1" || title != "ok_name-1" || desc != "" || content != "你好 {{args}}" {
		t.Fatalf("normalize wrong: %q %q %q %q %q", name, title, desc, content, msg)
	}

	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "m15_limit.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	defer func() { model.DB = oldDB }()
	if err := db.AutoMigrate(&model.AstraPromptTemplate{}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < astraPromptTemplateMaxCount; i++ {
		if err := model.CreateAstraPromptTemplate(&model.AstraPromptTemplate{
			UserId: 79, Name: fmt.Sprintf("cmd-%02d", i), Title: "t", Content: "c", CreatedAt: 1, UpdatedAt: 1,
		}); err != nil {
			t.Fatal(err)
		}
	}
	code, out := astraPerformJSON(t, http.MethodPost, "/prompts", map[string]any{
		"name": "overflow", "title": "t", "content": "c",
	}, astraPromptWithUser(79, AstraAgentCreatePromptTemplate), nil)
	if code != http.StatusBadRequest {
		t.Fatalf("51st template should 400, got %d %v", code, out)
	}
}
