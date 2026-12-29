package controller

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/badhope/astra/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestAstraAgentSubagentRolesAndToolSchema(t *testing.T) {
	cases := []struct {
		role string
		ok   bool
		mode string
	}{
		{"", true, ""},
		{"general", true, ""},
		{"researcher", true, "read"},
		{"reviewer", true, "read"},
		{"coder", true, "write"},
		{"tester", true, "write"},
		{"unknown", false, ""},
	}
	for _, c := range cases {
		spec, ok := astraAgentSubagentLookupRole(c.role)
		if ok != c.ok {
			t.Fatalf("role %q ok=%v want %v", c.role, ok, c.ok)
		}
		if ok && spec.DefaultMode != c.mode {
			t.Fatalf("role %q mode=%q want %q", c.role, spec.DefaultMode, c.mode)
		}
	}
	planPrompt := astraAgentSubagentSystemPrompt(astraAgentSubagentRoles[1], astraAgentModePlan, false)
	if !strings.Contains(planPrompt, "只读模式") || !strings.Contains(planPrompt, "不能写文件") {
		t.Fatalf("read-only prompt missing restrictions: %s", planPrompt)
	}
	coderPrompt := astraAgentSubagentSystemPrompt(astraAgentSubagentRoles[3], astraAgentModeBuild, true)
	if !strings.Contains(coderPrompt, "隔离副本") || !strings.Contains(coderPrompt, "自动合并") {
		t.Fatalf("isolated prompt missing workspace note: %s", coderPrompt)
	}
	spec, ok := astraAgentToolSpecByName("spawn_subagent")
	if !ok {
		t.Fatal("spawn_subagent tool missing")
	}
	props, _ := spec.Parameters["properties"].(map[string]any)
	if _, ok := props["role"]; !ok {
		t.Fatalf("spawn_subagent schema missing role: %v", props)
	}
	if _, ok := props["context"]; !ok {
		t.Fatalf("spawn_subagent schema missing context: %v", props)
	}
	if !strings.Contains(spec.Description, "隔离工作区") {
		t.Fatalf("spawn_subagent description not updated: %s", spec.Description)
	}
}

func TestAstraAgentSubagentCopyAndMerge(t *testing.T) {
	requireSandboxPrivileges(t)
	tmp := t.TempDir()
	parent := filepath.Join(tmp, "parent")
	shadow := filepath.Join(tmp, "shadow")
	if err := os.MkdirAll(filepath.Join(parent, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(rel, body string) {
		t.Helper()
		full := filepath.Join(parent, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "v1\n")
	write("b.txt", "keep\n")
	write("c.txt", "delete-me\n")
	write("sub/n.txt", "n1\n")
	write(".hidden", "secret\n")
	write("main.py", "print('main')\n")
	_ = os.Symlink(filepath.Join(parent, "a.txt"), filepath.Join(parent, "link.txt"))

	baseline, skipped, err := astraAgentSubagentCopyWorkspace(parent, shadow)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"a.txt", "b.txt", "c.txt", "sub/n.txt"} {
		if _, ok := baseline[key]; !ok {
			t.Fatalf("baseline missing %s: %v", key, baseline)
		}
	}
	for _, key := range []string{".hidden", "main.py", "link.txt"} {
		if _, ok := baseline[key]; ok {
			t.Fatalf("baseline must exclude %s", key)
		}
	}
	if skipped < 1 {
		t.Fatalf("expected symlink skipped, skipped=%d", skipped)
	}
	if got, err := os.ReadFile(filepath.Join(shadow, "a.txt")); err != nil || string(got) != "v1\n" {
		t.Fatalf("shadow copy wrong: %q err=%v", got, err)
	}

	// 修改、新增、删除、未改动混合。
	if err := os.WriteFile(filepath.Join(shadow, "a.txt"), []byte("v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shadow, "d.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(shadow, "c.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shadow, "sub", "n.txt"), []byte("n2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	taskId := 950000 + int(time.Now().UnixNano()%20000)
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Join(astraAgentArtifactRoot, fmt.Sprintf("%d", taskId))) })
	res, err := astraAgentSubagentMerge(taskId, parent, shadow, 7, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.Written, ",") != "a.txt,d.txt,sub/n.txt" {
		t.Fatalf("written=%v", res.Written)
	}
	if strings.Join(res.Deleted, ",") != "c.txt" || len(res.Conflicts) != 0 {
		t.Fatalf("deleted=%v conflicts=%v", res.Deleted, res.Conflicts)
	}
	for rel, want := range map[string]string{"a.txt": "v2\n", "b.txt": "keep\n", "d.txt": "new\n", "sub/n.txt": "n2\n"} {
		got, err := os.ReadFile(filepath.Join(parent, rel))
		if err != nil || string(got) != want {
			t.Fatalf("merged %s=%q want %q err=%v", rel, got, want, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(parent, "c.txt")); !os.IsNotExist(err) {
		t.Fatalf("c.txt should be deleted, err=%v", err)
	}
	if len(res.Artifacts) != 3 {
		t.Fatalf("want 3 merged artifacts, got %v", res.Artifacts)
	}
	if !strings.Contains(res.Summary(1), "写入 3 个文件") {
		t.Fatalf("summary wrong: %s", res.Summary(1))
	}

	// 冲突场景：第二个子 Agent 基于合并后的工作区启动，期间主工作区被并行修改。
	shadow2 := filepath.Join(tmp, "shadow2")
	baseline2, _, err := astraAgentSubagentCopyWorkspace(parent, shadow2)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shadow2, "a.txt"), []byte("sub-version\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parent, "a.txt"), []byte("main-concurrent\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 子 Agent 想删除 d.txt，但主工作区同时修改了 d.txt。
	if err := os.Remove(filepath.Join(shadow2, "d.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parent, "d.txt"), []byte("main-d\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res2, err := astraAgentSubagentMerge(taskId, parent, shadow2, 99, baseline2)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res2.Conflicts, ",") != "a.txt,d.txt" {
		t.Fatalf("conflicts=%v", res2.Conflicts)
	}
	if strings.Join(res2.ConflictFiles, ",") != "a.txt.sub99.conflict" {
		t.Fatalf("conflict files=%v", res2.ConflictFiles)
	}
	if got, _ := os.ReadFile(filepath.Join(parent, "a.txt")); string(got) != "main-concurrent\n" {
		t.Fatalf("conflict must not overwrite main a.txt: %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(parent, "d.txt")); string(got) != "main-d\n" {
		t.Fatalf("conflict must not delete main d.txt: %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(parent, "a.txt.sub99.conflict")); string(got) != "sub-version\n" {
		t.Fatalf("conflict copy a wrong: %q", got)
	}
	if _, err := os.Lstat(filepath.Join(parent, "d.txt.sub99.conflict")); !os.IsNotExist(err) {
		t.Fatalf("deletion conflict should not create a copy, err=%v", err)
	}
}

func TestAstraAgentSubtaskDTOFields(t *testing.T) {
	tmp := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(tmp, "m14.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	defer func() { model.DB = oldDB }()
	if err := db.AutoMigrate(&model.AstraAgentTask{}, &model.AstraAgentTraceEvent{}, &model.AstraAgentTaskEvent{}, &model.AstraAgentSubtask{}); err != nil {
		t.Fatal(err)
	}
	sub := &model.AstraAgentSubtask{
		ParentTaskId: 770001, UserId: 1, Prompt: "review code", Role: "reviewer", Mode: "read",
		Status: "done", Result: "ok", StepCount: 2, Isolated: false, ChangedFiles: 0,
		FilesJson: `[]`, ConflictsJson: `["conflict.txt"]`, DurationMs: 1234,
		CreatedAt: 100, FinishedAt: 101,
	}
	if err := model.CreateAstraAgentSubtask(sub); err != nil {
		t.Fatal(err)
	}
	task := &model.AstraAgentTask{Id: 770001, UserId: 1, Title: "t", Prompt: "p", Model: "m", Group: "free", PermissionMode: "build", Status: "done"}
	dto := astraTaskDTO(task, true)
	raw, _ := json.Marshal(dto)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	subs, _ := m["subtasks"].([]any)
	if len(subs) != 1 {
		t.Fatalf("subtasks missing: %v", m["subtasks"])
	}
	got, _ := subs[0].(map[string]any)
	if got["role"] != "reviewer" || got["role_label"] != "审查" || got["duration_ms"].(float64) != 1234 {
		t.Fatalf("subtask dto wrong: %v", got)
	}
	if conf, _ := got["conflicts"].([]any); len(conf) != 1 || conf[0] != "conflict.txt" {
		t.Fatalf("subtask conflicts wrong: %v", got["conflicts"])
	}
}

func TestAstraAgentSubagentReserveLimit(t *testing.T) {
	tmp := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(tmp, "m14_limit.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	defer func() { model.DB = oldDB }()
	if err := db.AutoMigrate(&model.AstraAgentSubtask{}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < astraAgentSubagentMaxTotal; i++ {
		if err := model.CreateAstraAgentSubtask(&model.AstraAgentSubtask{ParentTaskId: 880001, UserId: 1, Prompt: "x", Status: "done"}); err != nil {
			t.Fatal(err)
		}
	}
	extra := &model.AstraAgentSubtask{ParentTaskId: 880001, UserId: 1, Prompt: "overflow", Status: "running"}
	if err := astraAgentSubagentReserveRow(extra); err == nil {
		t.Fatal("expected subtask limit error")
	}
	okSub := &model.AstraAgentSubtask{ParentTaskId: 880002, UserId: 1, Prompt: "ok", Status: "running"}
	if err := astraAgentSubagentReserveRow(okSub); err != nil || okSub.Id <= 0 {
		t.Fatalf("reserve failed: %v id=%d", err, okSub.Id)
	}
}

func TestAstraAgentSubagentPrepareShadowInSandboxRoot(t *testing.T) {
	requireSandboxPrivileges(t)
	parent := t.TempDir()
	if err := os.WriteFile(filepath.Join(parent, "hello.txt"), []byte("hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	shadow, baseline, _, err := astraAgentSubagentPrepareShadow(parent, 990001, 3)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(shadow) })
	if !strings.HasPrefix(shadow, astraAgentSandboxRoot+string(os.PathSeparator)+"astra-sub-990001-3-") {
		t.Fatalf("unexpected shadow path: %s", shadow)
	}
	if _, ok := baseline["hello.txt"]; !ok {
		t.Fatalf("baseline missing hello.txt: %v", baseline)
	}
	if got, err := os.ReadFile(filepath.Join(shadow, "hello.txt")); err != nil || string(got) != "hi\n" {
		t.Fatalf("shadow file wrong: %q err=%v", got, err)
	}
	if err := astraAgentPrepareSandboxWork(shadow); err != nil {
		t.Fatalf("shadow workspace not usable by sandbox: %v", err)
	}
}
