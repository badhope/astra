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

	"github.com/badhope/astra/model"
)

func astraP11TestProject(t *testing.T, id int) (*model.AstraAgentProject, string) {
	t.Helper()
	uid, gid, err := astraAgentSandboxIDs()
	if err != nil {
		t.Skipf("sandbox user unavailable: %v", err)
	}
	if !astraAgentProjectGitExecutable() {
		t.Skip("git not installed")
	}
	raw := make([]byte, 8)
	for i := range raw {
		raw[i] = byte(i + 17)
	}
	ws := fmt.Sprintf("project-%d-%s", id, hex.EncodeToString(raw))
	dir := filepath.Join(astraAgentSandboxRoot, ws)
	_ = os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir project: %v", err)
	}
	project := &model.AstraAgentProject{Id: id, Workspace: ws, Branch: "main"}
	initGit := func(args ...string) {
		t.Helper()
		full := append([]string{"-c", "safe.directory=*", "-C", dir}, args...)
		if out, err := runGitForP11Test(full...); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, out)
		}
	}
	initGit("init", "-q", "-b", "main")
	initGit("config", "user.name", "Astra Test")
	initGit("config", "user.email", "test@astra.local")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	initGit("add", "-A")
	initGit("commit", "-q", "-m", "init")
	if err := astraAgentChownTree(dir, uid, gid); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(dir, 0o700)
	t.Cleanup(func() {
		astraAgentRemoveProjectWorktrees(project)
		_ = os.RemoveAll(dir)
	})
	return project, dir
}

func runGitForP11Test(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func astraP11WriteFile(t *testing.T, path, content string) {
	t.Helper()
	uid, gid, err := astraAgentSandboxIDs()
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

func TestAstraAgentP11WorktreePathValidation(t *testing.T) {
	project := &model.AstraAgentProject{Id: 777, Workspace: "project-777-0123456789abcdef", Branch: "main"}
	good := "wt-777-0123456789abcdef"
	path, ok := astraAgentProjectWorktreePath(project, good)
	if !ok || !strings.HasSuffix(path, "/.worktrees/project-777-0123456789abcdef/"+good) {
		t.Fatalf("expected valid worktree path, got %q ok=%v", path, ok)
	}
	for _, bad := range []string{"", "../evil", "wt-778-0123456789abcdef", "wt-777-../../x", "wt-777-XYZ", "wt-777-0123"} {
		if _, ok := astraAgentProjectWorktreePath(project, bad); ok {
			t.Fatalf("expected invalid worktree name %q", bad)
		}
	}
	for _, raw := range []string{"", "main", "feature/login", "fix-123"} {
		branch, base, err := astraAgentNormalizeTaskBranch(project, raw)
		if err != nil || base != "main" || branch == "" {
			t.Fatalf("normalize %q failed: branch=%q base=%q err=%v", raw, branch, base, err)
		}
	}
	for _, raw := range []string{"../x", "a..b", "a//b", "bad branch", "-x", "HEAD"} {
		if _, _, err := astraAgentNormalizeTaskBranch(project, raw); err == nil {
			t.Fatalf("expected invalid branch %q", raw)
		}
	}
}

func TestAstraAgentP11BranchIsolationAndMerge(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("requires root to chown sandbox files")
	}
	project, projectDir := astraP11TestProject(t, 991)
	wtName, wtDir, err := astraAgentPrepareBranchWorktree(project, "feat-a")
	if err != nil {
		t.Fatalf("prepare worktree: %v", err)
	}
	if !astraAgentWorktreeNameRe.MatchString(wtName) {
		t.Fatalf("unexpected worktree name %q", wtName)
	}
	if _, err := os.Stat(filepath.Join(wtDir, "README.md")); err != nil {
		t.Fatalf("worktree missing tracked file: %v", err)
	}
	astraP11WriteFile(t, filepath.Join(wtDir, "a.txt"), "from feature a\n")
	if _, err := os.Stat(filepath.Join(projectDir, "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("main workspace should not see branch file before merge")
	}
	task := &model.AstraAgentTask{Id: 1001, ProjectId: project.Id, Status: "done", Branch: "feat-a", BaseBranch: "main", Worktree: wtName, MergeStatus: "pending"}
	astraAgentProjectBranchOpsMu.Lock()
	commit, _, err := astraAgentMergeBranchIntoMain(project, task, false)
	astraAgentProjectBranchOpsMu.Unlock()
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
	branchOut, _ := astraAgentRunGitSandbox(projectDir, 5*time.Second, "branch", "--list", "feat-a")
	if strings.TrimSpace(branchOut) != "" {
		t.Fatalf("merged branch should be deleted, got %q", branchOut)
	}
}

func TestAstraAgentP11BranchConflictAbortsCleanly(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("requires root to chown sandbox files")
	}
	project, projectDir := astraP11TestProject(t, 992)
	wtName, wtDir, err := astraAgentPrepareBranchWorktree(project, "feat-conflict")
	if err != nil {
		t.Fatalf("prepare worktree: %v", err)
	}
	astraP11WriteFile(t, filepath.Join(wtDir, "README.md"), "branch version\n")
	if _, err := astraAgentGitCommitDirtySandbox(wtDir, "test: branch conflict edit"); err != nil {
		t.Fatalf("commit branch edit: %v", err)
	}
	// 主工作区同文件产生不同提交，模拟并行修改后的冲突。
	astraP11WriteFile(t, filepath.Join(projectDir, "README.md"), "main version\n")
	if _, err := astraAgentGitCommitDirtySandbox(projectDir, "test: main conflict edit"); err != nil {
		t.Fatalf("commit main edit: %v", err)
	}
	task := &model.AstraAgentTask{Id: 1002, ProjectId: project.Id, Status: "done", Branch: "feat-conflict", BaseBranch: "main", Worktree: wtName, MergeStatus: "pending"}
	astraAgentProjectBranchOpsMu.Lock()
	_, _, err = astraAgentMergeBranchIntoMain(project, task, true)
	astraAgentProjectBranchOpsMu.Unlock()
	if err == nil {
		t.Fatalf("expected merge conflict")
	}
	her, ok := err.(*astraAgentBranchHTTPError)
	if !ok || her.Status != 409 || !strings.Contains(her.Message, "README.md") {
		t.Fatalf("expected 409 conflict mentioning README.md, got %T %v", err, err)
	}
	raw, _ := os.ReadFile(filepath.Join(projectDir, "README.md"))
	if string(raw) != "main version\n" {
		t.Fatalf("main content should remain unchanged after aborted merge, got %q", string(raw))
	}
	if status, err := astraAgentRunGitSandbox(projectDir, 5*time.Second, "status", "--porcelain"); err != nil || strings.TrimSpace(status) != "" {
		t.Fatalf("main workspace should be clean after aborted merge, status=%q err=%v", status, err)
	}
	if fi, err := os.Lstat(wtDir); err != nil || !fi.IsDir() {
		t.Fatalf("conflicted worktree should be preserved for retry: %v", err)
	}
}
