package controller

import (
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
)

func xjP11TestProject(t *testing.T, id int) (*model.XjAgentProject, string) {
	t.Helper()
	uid, gid, err := xjAgentSandboxIDs()
	if err != nil {
		t.Skipf("sandbox user unavailable: %v", err)
	}
	if !xjAgentProjectGitExecutable() {
		t.Skip("git not installed")
	}
	raw := make([]byte, 8)
	for i := range raw {
		raw[i] = byte(i + 17)
	}
	ws := fmt.Sprintf("project-%d-%s", id, hex.EncodeToString(raw))
	dir := filepath.Join(xjAgentSandboxRoot, ws)
	_ = os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir project: %v", err)
	}
	project := &model.XjAgentProject{Id: id, Workspace: ws, Branch: "main"}
	initGit := func(args ...string) {
		t.Helper()
		full := append([]string{"-c", "safe.directory=*", "-C", dir}, args...)
		if out, err := runGitForP11Test(full...); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, out)
		}
	}
	initGit("init", "-q", "-b", "main")
	initGit("config", "user.name", "Xingji Test")
	initGit("config", "user.email", "test@xingji.local")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	initGit("add", "-A")
	initGit("commit", "-q", "-m", "init")
	if err := xjAgentChownTree(dir, uid, gid); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(dir, 0o700)
	t.Cleanup(func() {
		xjAgentRemoveProjectWorktrees(project)
		_ = os.RemoveAll(dir)
	})
	return project, dir
}

func runGitForP11Test(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func xjP11WriteFile(t *testing.T, path, content string) {
	t.Helper()
	uid, gid, err := xjAgentSandboxIDs()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(path, uid, gid); err != nil {
		t.Fatal(err)
	}
}

func TestXjAgentP11WorktreePathValidation(t *testing.T) {
	project := &model.XjAgentProject{Id: 777, Workspace: "project-777-0123456789abcdef", Branch: "main"}
	good := "wt-777-0123456789abcdef"
	path, ok := xjAgentProjectWorktreePath(project, good)
	if !ok || !strings.HasSuffix(path, "/.worktrees/project-777-0123456789abcdef/"+good) {
		t.Fatalf("expected valid worktree path, got %q ok=%v", path, ok)
	}
	for _, bad := range []string{"", "../evil", "wt-778-0123456789abcdef", "wt-777-../../x", "wt-777-XYZ", "wt-777-0123"} {
		if _, ok := xjAgentProjectWorktreePath(project, bad); ok {
			t.Fatalf("expected invalid worktree name %q", bad)
		}
	}
	for _, raw := range []string{"", "main", "feature/login", "fix-123"} {
		branch, base, err := xjAgentNormalizeTaskBranch(project, raw)
		if err != nil || base != "main" || branch == "" {
			t.Fatalf("normalize %q failed: branch=%q base=%q err=%v", raw, branch, base, err)
		}
	}
	for _, raw := range []string{"../x", "a..b", "a//b", "bad branch", "-x", "HEAD"} {
		if _, _, err := xjAgentNormalizeTaskBranch(project, raw); err == nil {
			t.Fatalf("expected invalid branch %q", raw)
		}
	}
}

func TestXjAgentP11BranchIsolationAndMerge(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("requires root to chown sandbox files")
	}
	project, projectDir := xjP11TestProject(t, 991)
	wtName, wtDir, err := xjAgentPrepareBranchWorktree(project, "feat-a")
	if err != nil {
		t.Fatalf("prepare worktree: %v", err)
	}
	if !xjAgentWorktreeNameRe.MatchString(wtName) {
		t.Fatalf("unexpected worktree name %q", wtName)
	}
	if _, err := os.Stat(filepath.Join(wtDir, "README.md")); err != nil {
		t.Fatalf("worktree missing tracked file: %v", err)
	}
	xjP11WriteFile(t, filepath.Join(wtDir, "a.txt"), "from feature a\n")
	if _, err := os.Stat(filepath.Join(projectDir, "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("main workspace should not see branch file before merge")
	}
	task := &model.XjAgentTask{Id: 1001, ProjectId: project.Id, Status: "done", Branch: "feat-a", BaseBranch: "main", Worktree: wtName, MergeStatus: "pending"}
	xjAgentProjectBranchOpsMu.Lock()
	commit, _, err := xjAgentMergeBranchIntoMain(project, task, false)
	xjAgentProjectBranchOpsMu.Unlock()
	if err != nil {
		t.Fatalf("merge branch: %v", err)
	}
	if commit == "" {
		t.Fatalf("expected merge commit")
	}
	raw, err := os.ReadFile(filepath.Join(projectDir, "a.txt"))
	if err != nil || string(raw) != "from feature a\n" {
		t.Fatalf("merged file mismatch: %q err=%v", string(raw), err)
	}
	if _, err := os.Lstat(wtDir); !os.IsNotExist(err) {
		t.Fatalf("worktree should be removed after merge")
	}
	branchOut, _ := xjAgentRunGitSandbox(projectDir, 5*time.Second, "branch", "--list", "feat-a")
	if strings.TrimSpace(branchOut) != "" {
		t.Fatalf("merged branch should be deleted, got %q", branchOut)
	}
}

func TestXjAgentP11BranchConflictAbortsCleanly(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("requires root to chown sandbox files")
	}
	project, projectDir := xjP11TestProject(t, 992)
	wtName, wtDir, err := xjAgentPrepareBranchWorktree(project, "feat-conflict")
	if err != nil {
		t.Fatalf("prepare worktree: %v", err)
	}
	xjP11WriteFile(t, filepath.Join(wtDir, "README.md"), "branch version\n")
	if _, err := xjAgentGitCommitDirtySandbox(wtDir, "test: branch conflict edit"); err != nil {
		t.Fatalf("commit branch edit: %v", err)
	}
	// 主工作区同文件产生不同提交，模拟并行修改后的冲突。
	xjP11WriteFile(t, filepath.Join(projectDir, "README.md"), "main version\n")
	if _, err := xjAgentGitCommitDirtySandbox(projectDir, "test: main conflict edit"); err != nil {
		t.Fatalf("commit main edit: %v", err)
	}
	task := &model.XjAgentTask{Id: 1002, ProjectId: project.Id, Status: "done", Branch: "feat-conflict", BaseBranch: "main", Worktree: wtName, MergeStatus: "pending"}
	xjAgentProjectBranchOpsMu.Lock()
	_, _, err = xjAgentMergeBranchIntoMain(project, task, true)
	xjAgentProjectBranchOpsMu.Unlock()
	if err == nil {
		t.Fatalf("expected merge conflict")
	}
	her, ok := err.(*xjAgentBranchHTTPError)
	if !ok || her.Status != 409 || !strings.Contains(her.Message, "README.md") {
		t.Fatalf("expected 409 conflict mentioning README.md, got %T %v", err, err)
	}
	raw, _ := os.ReadFile(filepath.Join(projectDir, "README.md"))
	if string(raw) != "main version\n" {
		t.Fatalf("main content should remain unchanged after aborted merge, got %q", string(raw))
	}
	if status, err := xjAgentRunGitSandbox(projectDir, 5*time.Second, "status", "--porcelain"); err != nil || strings.TrimSpace(status) != "" {
		t.Fatalf("main workspace should be clean after aborted merge, status=%q err=%v", status, err)
	}
	if fi, err := os.Lstat(wtDir); err != nil || !fi.IsDir() {
		t.Fatalf("conflicted worktree should be preserved for retry: %v", err)
	}
}
