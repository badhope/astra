package controller

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestXjAgentBgMetadataPersistenceAndRecovery(t *testing.T) {
	work := t.TempDir()
	if err := os.Mkdir(filepath.Join(work, ".xj_bg"), 0o700); err != nil {
		t.Fatalf("mkdir .xj_bg: %v", err)
	}
	const taskId = 918273
	meta := &xjAgentBgProc{
		ID:        "918273-1",
		TaskID:    taskId,
		Unit:      xjAgentBgUnit(taskId, "918273-1"),
		LogRel:    ".xj_bg/918273-1.log",
		StartedAt: 1766600000,
	}
	if err := xjAgentBgMetaWrite(work, meta); err != nil {
		t.Fatalf("write metadata: %v", err)
	}
	if err := os.WriteFile(filepath.Join(work, meta.LogRel), []byte("hello line\n"), 0o600); err != nil {
		t.Fatalf("write log: %v", err)
	}

	// 模拟 Worker 重启：清空进程内缓存后仍应从工作区元数据恢复。
	xjAgentBgMu.Lock()
	old := xjAgentBgProcs
	xjAgentBgProcs = map[string]*xjAgentBgProc{}
	xjAgentBgMu.Unlock()
	defer func() {
		xjAgentBgMu.Lock()
		xjAgentBgProcs = old
		xjAgentBgMu.Unlock()
	}()

	got, err := xjAgentBgLookup(taskId, work, meta.ID)
	if err != nil {
		t.Fatalf("lookup from disk failed: %v", err)
	}
	if got.Unit != meta.Unit || got.StartedAt != meta.StartedAt {
		t.Fatalf("unexpected recovered proc: %+v", got)
	}
	// 其他任务不能读取该任务的元数据。
	if _, err := xjAgentBgLookup(taskId+1, work, meta.ID); err == nil {
		t.Fatalf("expected cross-task lookup to fail")
	}

	// 发现任务后台进程并正确排除其他任务。
	other := &xjAgentBgProc{
		ID:        "918274-1",
		TaskID:    taskId + 1,
		Unit:      xjAgentBgUnit(taskId+1, "918274-1"),
		LogRel:    ".xj_bg/918274-1.log",
		StartedAt: 1766600001,
	}
	if err := xjAgentBgMetaWrite(work, other); err != nil {
		t.Fatalf("write other metadata: %v", err)
	}
	list := xjAgentBgAllForTask(taskId, work)
	if len(list) != 1 || list[0].ID != meta.ID {
		t.Fatalf("unexpected task bg list: %+v", list)
	}
	if tail := xjAgentBgTail(filepath.Join(work, meta.LogRel), 100); tail != "hello line" {
		t.Fatalf("unexpected log tail: %q", tail)
	}
}

func TestXjAgentBgMetadataRejectsTamperingAndSymlinkDir(t *testing.T) {
	work := t.TempDir()
	if err := os.Mkdir(filepath.Join(work, ".xj_bg"), 0o700); err != nil {
		t.Fatalf("mkdir .xj_bg: %v", err)
	}
	const taskId = 42
	meta := &xjAgentBgProc{
		ID: "42-1", TaskID: taskId, Unit: xjAgentBgUnit(taskId, "42-1"),
		LogRel: ".xj_bg/42-1.log", StartedAt: 1766600000,
	}
	if err := xjAgentBgMetaWrite(work, meta); err != nil {
		t.Fatalf("write metadata: %v", err)
	}
	// 篡改 unit 指向其他 unit 必须被拒绝。
	meta.Unit = "xj-agent-bg-t42-99"
	raw := []byte(`{"id":"42-1","task_id":42,"unit":"xj-agent-bg-t42-99","log_rel":".xj_bg/42-1.log","started_at":1766600000}`)
	if err := os.WriteFile(xjAgentBgMetaPath(work, meta.ID), raw, 0o600); err != nil {
		t.Fatalf("tamper metadata: %v", err)
	}
	if _, err := xjAgentBgMetaRead(work, taskId, meta.ID); err == nil || !strings.Contains(err.Error(), "无效") {
		t.Fatalf("expected tampered metadata rejected, got %v", err)
	}

	// .xj_bg 被替换为符号链接时，元数据读取与日志读取都必须拒绝。
	outside := t.TempDir()
	linkWork := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(linkWork, ".xj_bg")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if _, err := xjAgentBgMetaRead(linkWork, taskId, meta.ID); err == nil {
		t.Fatalf("expected symlink .xj_bg rejected")
	}
	if tail := xjAgentBgTail(filepath.Join(linkWork, ".xj_bg", "42-1.log"), 100); tail != "" {
		t.Fatalf("expected symlink log path rejected, got %q", tail)
	}
}

func TestXjAgentBgNextIDLocked(t *testing.T) {
	work := t.TempDir()
	bgDir := filepath.Join(work, ".xj_bg")
	if err := os.Mkdir(bgDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	// 旧版无任务前缀的数字文件不应影响新 ID；同任务已有文件则取最大序号 +1。
	for _, name := range []string{"1.log", "42-2.log", "42-5.sh", "42-3.json", "99-9.log"} {
		if err := os.WriteFile(filepath.Join(bgDir, name), []byte("x"), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	xjAgentBgMu.Lock()
	got := xjAgentBgNextIDLocked(42, bgDir)
	xjAgentBgMu.Unlock()
	if got != "42-6" {
		t.Fatalf("expected 42-6, got %q", got)
	}
}
