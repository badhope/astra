package controller

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func astraSkillTestDB(t *testing.T) func() {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "m17.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	if err := db.AutoMigrate(&model.AstraAgentSkill{}, &model.AstraAgentSkillFile{}); err != nil {
		t.Fatal(err)
	}
	return func() { model.DB = oldDB }
}

func TestAstraAgentSkillPackageHTTP(t *testing.T) {
	defer astraSkillTestDB(t)()

	// 保存技能 + 参考文件
	code, out := astraPerformJSON(t, http.MethodPost, "/skills", map[string]any{
		"name": "合同审查", "description": "审查合同风险", "content": "按步骤审查合同，先看清单。",
		"files": []map[string]any{
			{"path": "references/checklist.md", "content": "# 审查清单\n- 付款条款\n- 违约条款"},
			{"path": "templates/reply.md", "content": "回复模板：{{args}}"},
		},
	}, astraPromptWithUser(81, AstraAgentSaveSkill), nil)
	if code != 200 || out["success"] != true {
		t.Fatalf("save skill code=%d out=%v", code, out)
	}
	data, _ := out["data"].(map[string]any)
	files, _ := data["files"].([]any)
	if len(files) != 2 {
		t.Fatalf("want 2 files in save response, got %v", files)
	}
	id := int(data["id"].(float64))
	if id <= 0 {
		t.Fatalf("invalid skill id: %v", data)
	}

	// 列表也返回文件内容
	code, out = astraPerformJSON(t, http.MethodGet, "/skills", nil, astraPromptWithUser(81, AstraAgentListSkills), nil)
	if code != 200 {
		t.Fatalf("list code=%d", code)
	}
	items, _ := out["data"].(map[string]any)["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("want 1 skill, got %v", items)
	}
	first, _ := items[0].(map[string]any)
	if len(first["files"].([]any)) != 2 {
		t.Fatalf("list should include 2 files: %v", first)
	}

	// 非法路径 / 重复 / 空内容 / 非文本扩展名 均 400
	bad := []map[string]any{
		{"path": "../evil.md", "content": "x"},
		{"path": ".hidden/a.md", "content": "x"},
		{"path": "refs/a.exe", "content": "x"},
		{"path": "refs/a.md", "content": "   "},
	}
	for _, f := range bad {
		code, out = astraPerformJSON(t, http.MethodPost, "/skills", map[string]any{
			"name": "坏技能", "content": "body", "files": []map[string]any{f},
		}, astraPromptWithUser(81, AstraAgentSaveSkill), nil)
		if code != http.StatusBadRequest {
			t.Fatalf("bad file %v should 400, got %d %v", f, code, out)
		}
	}
	code, out = astraPerformJSON(t, http.MethodPost, "/skills", map[string]any{
		"name": "坏技能", "content": "body", "files": []map[string]any{
			{"path": "a.md", "content": "1"}, {"path": "a.md", "content": "2"},
		},
	}, astraPromptWithUser(81, AstraAgentSaveSkill), nil)
	if code != http.StatusBadRequest {
		t.Fatalf("duplicate path should 400, got %d %v", code, out)
	}

	// Agent 加载：load_skill 返回文件清单，read_skill_file 按需读取，越界路径报错
	loaded, err := astraAgentLoadSkillByNameFor(81, "", "合同审查")
	if err != nil {
		t.Fatalf("load_skill: %v", err)
	}
	if !strings.Contains(loaded, "references/checklist.md") || !strings.Contains(loaded, "templates/reply.md") {
		t.Fatalf("load_skill should list files: %s", loaded)
	}
	ref, err := astraAgentReadSkillFileByNameFor(81, "", "合同审查", "references/checklist.md")
	if err != nil || !strings.Contains(ref, "付款条款") {
		t.Fatalf("read_skill_file: %v %s", err, ref)
	}
	if _, err := astraAgentReadSkillFileByNameFor(81, "", "合同审查", "../secret.md"); err == nil {
		t.Fatal("path traversal must fail")
	}
	if _, err := astraAgentReadSkillFileByNameFor(82, "", "合同审查", "references/checklist.md"); err == nil {
		t.Fatal("other user must not read skill")
	}

	// 更新时 files 传空数组 => 清空参考文件
	code, out = astraPerformJSON(t, http.MethodPost, "/skills", map[string]any{
		"name": "合同审查", "description": "审查合同风险", "content": "更新正文", "files": []map[string]any{},
	}, astraPromptWithUser(81, AstraAgentSaveSkill), nil)
	if code != 200 {
		t.Fatalf("update clear files code=%d out=%v", code, out)
	}
	if rows, _ := model.ListAstraAgentSkillFiles(id); len(rows) != 0 {
		t.Fatalf("files should be cleared, got %d", len(rows))
	}

	// 删除技能连带删除参考文件
	_, _ = astraPerformJSON(t, http.MethodPost, "/skills", map[string]any{
		"name": "待删除", "content": "body", "files": []map[string]any{{"path": "refs/a.md", "content": "x"}},
	}, astraPromptWithUser(81, AstraAgentSaveSkill), nil)
	sk, _ := model.GetAstraAgentSkillByName(81, "待删除")
	if sk == nil {
		t.Fatal("skill should exist")
	}
	params := gin.Params{{Key: "id", Value: "1"}}
	_ = params
	code, _ = astraPerformJSON(t, http.MethodDelete, "/skills/1", nil, astraPromptWithUser(81, AstraAgentDeleteSkill), gin.Params{{Key: "id", Value: itoa(sk.Id)}})
	if code != 200 {
		t.Fatalf("delete failed: %d", code)
	}
	if rows, _ := model.ListAstraAgentSkillFiles(sk.Id); len(rows) != 0 {
		t.Fatalf("skill files should be deleted with skill, got %d", len(rows))
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func TestAstraAgentWorkspaceSkillPackageFiles(t *testing.T) {
	ws := t.TempDir()
	dir := filepath.Join(ws, ".agents", "skills", "review")
	if err := os.MkdirAll(filepath.Join(dir, "references"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: review\ndescription: 审查流程\n---\n按清单审查。\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "references", "style.md"), []byte("风格清单内容"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "scripts", "check.py"), []byte("print('ok')\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "secret.txt")
	_ = os.WriteFile(outside, []byte("outside"), 0o600)
	_ = os.Symlink(outside, filepath.Join(dir, "references", "link.md"))

	skills := astraAgentLoadSkillsForUser(0, ws)
	found := false
	for _, sk := range skills {
		if sk.Name == "review" {
			found = true
			if _, ok := sk.Files["references/style.md"]; !ok {
				t.Fatalf("workspace skill should load style.md: %v", sk.Files)
			}
			if _, ok := sk.Files["scripts/check.py"]; !ok {
				t.Fatalf("workspace skill should load check.py: %v", sk.Files)
			}
			if _, ok := sk.Files["references/link.md"]; ok {
				t.Fatalf("symlink must be skipped")
			}
		}
	}
	if !found {
		t.Fatalf("workspace skill not loaded: %+v", skills)
	}
	got, err := astraAgentReadSkillFileByNameFor(0, ws, "review", "references/style.md")
	if err != nil || !strings.Contains(got, "风格清单内容") {
		t.Fatalf("read workspace skill file: %v %s", err, got)
	}
}

func TestAstraAgentSkillFileToolSchemaAndPermission(t *testing.T) {
	spec, ok := astraAgentToolSpecByName("read_skill_file")
	if !ok || spec.Permission != "read" {
		t.Fatalf("read_skill_file spec wrong: %+v ok=%v", spec, ok)
	}
	for _, mode := range []string{astraAgentModePlan, astraAgentModeEdit, astraAgentModeBuild} {
		if !astraAgentModeAllowsTool(mode, "read_skill_file") {
			t.Fatalf("read_skill_file should be allowed in %s", mode)
		}
	}
	tc, err := astraAgentNativeToolToCall(astraAgentNativeToolCall{Name: "read_skill_file", Arguments: `{"name":"合同审查","path":"references/checklist.md"}`})
	if err != nil {
		t.Fatalf("native parse: %v", err)
	}
	in := astraAgentInputString(tc.Input)
	if !strings.Contains(in, "references/checklist.md") || !strings.Contains(in, "合同审查") {
		t.Fatalf("native input wrong: %s", in)
	}
	if _, err := astraAgentNativeToolToCall(astraAgentNativeToolCall{Name: "read_skill_file", Arguments: `{"name":"x"}`}); err == nil {
		t.Fatal("missing path should fail")
	}
}
