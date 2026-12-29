package controller

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAstraAgentBgMetadataPersistenceAndRecovery(t *testing.T) {
	work := t.TempDir()
	if err := os.Mkdir(filepath.Join(work, ".astra_bg"), 0o700); err != nil {
		t.Fatalf("mkdir .astra_bg: %v", err)
	}
	const taskId = 918273
	meta := &astraAgentBgProc{
		ID:        "918273-1",
		TaskID:    taskId,
		Unit:      astraAgentBgUnit(taskId, "918273-1"),
		LogRel:    ".astra_bg/918273-1.log",
		StartedAt: 1766600000,
	}
	if err := astraAgentBgMetaWrite(work, meta); err != nil {
		t.Fatalf("write metadata: %v", err)
	}
	if err := os.WriteFile(filepath.Join(work, meta.LogRel), []byte("hello line\n"), 0o600); err != nil {
		t.Fatalf("write log: %v", err)
	}

	// 模拟 Worker 重启：清空进程内缓存后仍应从工作区元数据恢复。
	astraAgentBgMu.Lock()
	old := astraAgentBgProcs
	astraAgentBgProcs = map[string]*astraAgentBgProc{}
	astraAgentBgMu.Unlock()
	defer func() {
		astraAgentBgMu.Lock()
		astraAgentBgProcs = old
		astraAgentBgMu.Unlock()
	}()

	got, err := astraAgentBgLookup(taskId, work, meta.ID)
	if err != nil {
		t.Fatalf("lookup from disk failed: %v", err)
	}
	if got.Unit != meta.Unit || got.StartedAt != meta.StartedAt {
		t.Fatalf("unexpected recovered proc: %+v", got)
	}
	// 其他任务不能读取该任务的元数据。
	if _, err := astraAgentBgLookup(taskId+1, work, meta.ID); err == nil {
		t.Fatalf("expected cross-task lookup to fail")
	}

	// 发现任务后台进程并正确排除其他任务。
	other := &astraAgentBgProc{
		ID:        "918274-1",
		TaskID:    taskId + 1,
		Unit:      astraAgentBgUnit(taskId+1, "918274-1"),
		LogRel:    ".astra_bg/918274-1.log",
		StartedAt: 1766600001,
	}
	if err := astraAgentBgMetaWrite(work, other); err != nil {
		t.Fatalf("write other metadata: %v", err)
	}
	list := astraAgentBgAllForTask(taskId, work)
	if len(list) != 1 || list[0].ID != meta.ID {
		t.Fatalf("unexpected task bg list: %+v", list)
	}
	if tail := astraAgentBgTail(filepath.Join(work, meta.LogRel), 100); tail != "hello line" {
		t.Fatalf("unexpected log tail: %q", tail)
	}
}

func TestAstraAgentBgMetadataRejectsTamperingAndSymlinkDir(t *testing.T) {
	work := t.TempDir()
	if err := os.Mkdir(filepath.Join(work, ".astra_bg"), 0o700); err != nil {
		t.Fatalf("mkdir .astra_bg: %v", err)
	}
	const taskId = 42
	meta := &astraAgentBgProc{
		ID: "42-1", TaskID: taskId, Unit: astraAgentBgUnit(taskId, "42-1"),
		LogRel: ".astra_bg/42-1.log", StartedAt: 1766600000,
	}
	if err := astraAgentBgMetaWrite(work, meta); err != nil {
		t.Fatalf("write metadata: %v", err)
	}
	// 篡改 unit 指向其他 unit 必须被拒绝。
	meta.Unit = "bogus-bg-t42-99"
	raw := []byte(`{"id":"42-1","task_id":42,"unit":"bogus-bg-t42-99","log_rel":".astra_bg/42-1.log","started_at":1766600000}`)
	if err := os.WriteFile(astraAgentBgMetaPath(work, meta.ID), raw, 0o600); err != nil {
		t.Fatalf("tamper metadata: %v", err)
	}
	if _, err := astraAgentBgMetaRead(work, taskId, meta.ID); err == nil || !strings.Contains(err.Error(), "无效") {
		t.Fatalf("expected tampered metadata rejected, got %v", err)
	}

	// .astra_bg 被替换为符号链接时，元数据读取与日志读取都必须拒绝。
	outside := t.TempDir()
	linkWork := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(linkWork, ".astra_bg")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if _, err := astraAgentBgMetaRead(linkWork, taskId, meta.ID); err == nil {
		t.Fatalf("expected symlink .astra_bg rejected")
	}
	if tail := astraAgentBgTail(filepath.Join(linkWork, ".astra_bg", "42-1.log"), 100); tail != "" {
		t.Fatalf("expected symlink log path rejected, got %q", tail)
	}
}

func TestAstraAgentBgNextIDLocked(t *testing.T) {
	work := t.TempDir()
	bgDir := filepath.Join(work, ".astra_bg")
	if err := os.Mkdir(bgDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	// 旧版无任务前缀的数字文件不应影响新 ID；同任务已有文件则取最大序号 +1。
	for _, name := range []string{"1.log", "42-2.log", "42-5.sh", "42-3.json", "99-9.log"} {
		if err := os.WriteFile(filepath.Join(bgDir, name), []byte("x"), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	astraAgentBgMu.Lock()
	got := astraAgentBgNextIDLocked(42, bgDir)
	astraAgentBgMu.Unlock()
	if got != "42-6" {
		t.Fatalf("expected 42-6, got %q", got)
	}
}
