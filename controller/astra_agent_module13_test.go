package controller

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestAstraAgentCheckpointCaptureDiffAndDedupe(t *testing.T) {
	requireSandboxPrivileges(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "b.py"), []byte("print(1)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	taskId := 910000 + int(time.Now().UnixNano()%40000)
	artDir := filepath.Join(astraAgentArtifactRoot, fmt.Sprintf("%d", taskId))
	t.Cleanup(func() { _ = os.RemoveAll(artDir) })

	cp1, err := astraAgentCreateCheckpoint(taskId, dir, 1, "apply_patch", "第一次修改", false)
	if err != nil || cp1 == nil {
		t.Fatalf("create cp1: %+v err=%v", cp1, err)
	}
	if len(cp1.Files) != 2 || !cp1.Complete || cp1.Digest == "" {
		t.Fatalf("cp1 content wrong: %+v", cp1)
	}
	// 相同工作区 + dedupe 不应重复创建。
	if again, err := astraAgentCreateCheckpoint(taskId, dir, 2, "read_file", "read", true); err != nil || again != nil {
		t.Fatalf("dedupe should skip: %+v err=%v", again, err)
	}

	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\nTWO\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "src", "b.py")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "c.txt"), []byte("new-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cp2, err := astraAgentCreateCheckpoint(taskId, dir, 2, "apply_patch", "第二次修改", true)
	if err != nil || cp2 == nil {
		t.Fatalf("create cp2: %+v err=%v", cp2, err)
	}
	files, _, _, _, err := astraAgentCheckpointCapture(dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := astraAgentCheckpointDiff(taskId, cp1, files, func(rel string) ([]byte, error) {
		return astraAgentCheckpointCurrentBlob(dir, rel)
	}, "current")
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if res.ChangedFiles != 3 || res.Added == 0 || res.Deleted == 0 {
		t.Fatalf("diff summary wrong: %+v", res)
	}
	byPath := map[string]astraAgentCheckpointDiffFile{}
	for _, f := range res.Files {
		byPath[f.Path] = f
	}
	if byPath["a.txt"].Status != "modified" || !strings.Contains(byPath["a.txt"].Diff, "-two") || !strings.Contains(byPath["a.txt"].Diff, "+TWO") {
		t.Fatalf("a.txt diff wrong: %+v", byPath["a.txt"])
	}
	if byPath["src/b.py"].Status != "deleted" || byPath["c.txt"].Status != "added" {
		t.Fatalf("file status wrong: %+v", byPath)
	}
	if cp2.Digest == cp1.Digest {
		t.Fatal("different workspaces must have different digest")
	}
}

func TestAstraAgentCheckpointsDiffRestoreHTTP(t *testing.T) {
	requireSandboxPrivileges(t)
	gin.SetMode(gin.TestMode)
	tmp := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(tmp, "m13.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	defer func() { model.DB = oldDB }()
	if err := db.AutoMigrate(&model.AstraAgentTask{}, &model.AstraAgentTraceEvent{}, &model.AstraAgentTaskEvent{}, &model.AstraAgentSubtask{}); err != nil {
		t.Fatal(err)
	}
	taskId := 920000 + int(time.Now().UnixNano()%30000)
	wsName := fmt.Sprintf("task-%d-0123456789abcdef", taskId)
	wsDir := filepath.Join(astraAgentSandboxRoot, wsName)
	artDir := filepath.Join(astraAgentArtifactRoot, fmt.Sprintf("%d", taskId))
	t.Cleanup(func() { _ = os.RemoveAll(wsDir); _ = os.RemoveAll(artDir) })
	if err := os.MkdirAll(wsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wsDir, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, "report.md"), []byte("hello v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, "src", "app.py"), []byte("print('v1')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	task := &model.AstraAgentTask{
		Id: taskId, UserId: 78, Title: "模块13测试", Prompt: "test", Model: "m", Group: "free",
		PermissionMode: "build", Status: "done", StepCount: 2, Workspace: wsName,
		CreatedAt: 100, UpdatedAt: 110, FinishedAt: 110,
	}
	if err := db.Create(task).Error; err != nil {
		t.Fatal(err)
	}
	cp1, err := astraAgentCreateCheckpoint(taskId, wsDir, 1, "write_file", "第一次写入", false)
	if err != nil {
		t.Fatal(err)
	}
	// 后续步骤修改、新增、删除文件。
	if err := os.WriteFile(filepath.Join(wsDir, "report.md"), []byte("hello v2\nchanged\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(wsDir, "src", "app.py")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, "new.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	withUser := func(fn func(*gin.Context)) func(*gin.Context) {
		return func(c *gin.Context) { c.Set("id", 78); fn(c) }
	}
	code, out := astraPerformJSON(t, http.MethodGet, "/checkpoints", nil, withUser(AstraAgentCheckpoints), gin.Params{{Key: "id", Value: fmt.Sprintf("%d", taskId)}})
	if code != 200 || out["success"] != true {
		t.Fatalf("list checkpoints code=%d out=%v", code, out)
	}
	data, _ := out["data"].(map[string]any)
	list, _ := data["checkpoints"].([]any)
	if len(list) != 1 {
		t.Fatalf("want 1 checkpoint, got %v", data["checkpoints"])
	}
	first, _ := list[0].(map[string]any)
	if first["id"] != cp1.Id || first["step"].(float64) != 1 || first["file_count"].(float64) != 2 {
		t.Fatalf("checkpoint summary wrong: %v", first)
	}

	code, out = astraPerformJSON(t, http.MethodGet, "/diff", nil, withUser(AstraAgentCheckpointDiff), gin.Params{
		{Key: "id", Value: fmt.Sprintf("%d", taskId)}, {Key: "cid", Value: cp1.Id},
	})
	if code != 200 || out["success"] != true {
		t.Fatalf("diff code=%d out=%v", code, out)
	}
	diffData, _ := out["data"].(map[string]any)
	if diffData["changed_files"].(float64) != 3 || diffData["to"] != "current" {
		t.Fatalf("diff data wrong: %v", diffData)
	}

	// 删除所有工作区文件后再恢复，验证新增文件被移除、旧文件被写回。
	code, out = astraPerformJSON(t, http.MethodPost, "/restore", map[string]any{}, withUser(AstraAgentCheckpointRestore), gin.Params{
		{Key: "id", Value: fmt.Sprintf("%d", taskId)}, {Key: "cid", Value: cp1.Id},
	})
	if code != 200 || out["success"] != true {
		t.Fatalf("restore code=%d out=%v", code, out)
	}
	restoreData, _ := out["data"].(map[string]any)
	if restoreData["restored_files"].(float64) != 2 {
		t.Fatalf("restore count wrong: %v", restoreData)
	}
	gotReport, err := os.ReadFile(filepath.Join(wsDir, "report.md"))
	if err != nil || string(gotReport) != "hello v1\n" {
		t.Fatalf("report not restored: %q err=%v", gotReport, err)
	}
	gotPy, err := os.ReadFile(filepath.Join(wsDir, "src", "app.py"))
	if err != nil || string(gotPy) != "print('v1')\n" {
		t.Fatalf("app.py not restored: %q err=%v", gotPy, err)
	}
	if _, err := os.Lstat(filepath.Join(wsDir, "new.txt")); !os.IsNotExist(err) {
		t.Fatalf("new.txt should be removed after restore")
	}
	// 恢复前自动快照存在，列表应从 1 条增加到 2 条。
	code, out = astraPerformJSON(t, http.MethodGet, "/checkpoints", nil, withUser(AstraAgentCheckpoints), gin.Params{{Key: "id", Value: fmt.Sprintf("%d", taskId)}})
	if code != 200 {
		t.Fatalf("list after restore code=%d", code)
	}
	data, _ = out["data"].(map[string]any)
	list, _ = data["checkpoints"].([]any)
	if len(list) != 2 {
		t.Fatalf("want auto backup + original checkpoint, got %v", data["checkpoints"])
	}
	// 确认 trace 记录了 checkpoint_created / checkpoint_restored。
	var n int64
	_ = db.Model(&model.AstraAgentTraceEvent{}).Where("task_id = ? AND kind = ?", taskId, "checkpoint_restored").Count(&n).Error
	if n != 1 {
		t.Fatalf("checkpoint_restored trace count=%d", n)
	}
}
