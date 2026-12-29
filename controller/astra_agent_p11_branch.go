package controller

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

// P11：项目内按分支隔离的工作树与受控合并。
// 约定：默认分支任务继续使用项目主工作区；其他分支任务使用独立 git worktree，
// 同一分支同时只允许一个活跃任务，不同分支可以并行；合并进默认分支时要求主工作区干净且默认分支空闲。

var (
	astraAgentProjectBranchOpsMu sync.Mutex
	astraAgentWorktreeNameRe     = regexp.MustCompile(`^wt-[0-9]+-[0-9a-f]{16}$`)
)

const astraAgentWorktreeDirName = ".worktrees"

type astraAgentBranchSetup struct {
	Branch      string
	BaseBranch  string
	Worktree    string
	WorktreeDir string
	MergeStatus string
}

type astraAgentBranchHTTPError struct {
	Status  int
	Message string
}

func (e *astraAgentBranchHTTPError) Error() string { return e.Message }

func astraAgentBranchConflictError(message string) *astraAgentBranchHTTPError {
	return &astraAgentBranchHTTPError{Status: http.StatusConflict, Message: message}
}

// astraAgentProjectWorktreesRoot 返回某项目的工作树根目录：/var/lib/astra-agent-runs/.worktrees/<project-workspace>。
func astraAgentProjectWorktreesRoot(project *model.AstraAgentProject) (string, bool) {
	if project == nil || project.Id <= 0 {
		return "", false
	}
	if _, ok := astraAgentProjectWorkspacePath(project.Id, project.Workspace); !ok {
		return "", false
	}
	base := filepath.Join(astraAgentSandboxRoot, astraAgentWorktreeDirName)
	root := filepath.Join(base, project.Workspace)
	rel, err := filepath.Rel(astraAgentSandboxRoot, root)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", false
	}
	return root, true
}

// astraAgentProjectWorktreePath 校验工作树目录名只能位于该项目专属的 .worktrees/<workspace>/wt-<projectId>-<16hex>。
func astraAgentProjectWorktreePath(project *model.AstraAgentProject, name string) (string, bool) {
	if project == nil || project.Id <= 0 || name == "" || filepath.Base(name) != name || !astraAgentWorktreeNameRe.MatchString(name) {
		return "", false
	}
	prefix := fmt.Sprintf("wt-%d-", project.Id)
	if !strings.HasPrefix(name, prefix) {
		return "", false
	}
	root, ok := astraAgentProjectWorktreesRoot(project)
	if !ok {
		return "", false
	}
	full := filepath.Join(root, name)
	rel, err := filepath.Rel(root, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", false
	}
	return full, true
}

func astraAgentProjectDefaultBranch(project *model.AstraAgentProject) string {
	if project == nil {
		return "main"
	}
	if b := strings.TrimSpace(project.Branch); b != "" {
		return b
	}
	if dir, ok := astraAgentProjectWorkspacePath(project.Id, project.Workspace); ok {
		if out, err := astraAgentRunGit(dir, 5*time.Second, "symbolic-ref", "--short", "HEAD"); err == nil && strings.TrimSpace(out) != "" {
			return strings.TrimSpace(out)
		}
	}
	return "main"
}

func astraAgentTaskEffectiveBranch(t *model.AstraAgentTask, project *model.AstraAgentProject) string {
	if t != nil {
		if b := strings.TrimSpace(t.Branch); b != "" {
			return b
		}
	}
	return astraAgentProjectDefaultBranch(project)
}

func astraAgentNormalizeTaskBranch(project *model.AstraAgentProject, raw string) (string, string, error) {
	base := astraAgentProjectDefaultBranch(project)
	branch := strings.TrimSpace(raw)
	if branch == "" {
		return base, base, nil
	}
	clean, err := astraAgentValidateGitBranch(branch)
	if err != nil || clean == "" {
		return "", "", fmt.Errorf("分支名不合法（仅支持字母、数字、斜杠、点、下划线和短横线）")
	}
	if clean == "HEAD" || strings.HasPrefix(clean, "-") {
		return "", "", fmt.Errorf("分支名不合法")
	}
	if len([]rune(clean)) > 100 {
		return "", "", fmt.Errorf("分支名不能超过 100 个字符")
	}
	return clean, base, nil
}

// astraAgentFindActiveTaskOnBranch 返回同项目同分支上已有的活跃任务（分支为空的历史任务按默认分支归属）。
func astraAgentFindActiveTaskOnBranch(project *model.AstraAgentProject, branch string, excludeTaskId int) *model.AstraAgentTask {
	if project == nil || project.Id <= 0 {
		return nil
	}
	list, err := model.ListActiveAstraAgentTasksByProjectAny(project.Id)
	if err != nil {
		return nil
	}
	def := astraAgentProjectDefaultBranch(project)
	for _, t := range list {
		if t == nil || t.Id == excludeTaskId {
			continue
		}
		tb := strings.TrimSpace(t.Branch)
		if tb == "" {
			tb = def
		}
		if tb == branch {
			return t
		}
	}
	return nil
}

func astraAgentRunGitSandbox(dir string, timeout time.Duration, args ...string) (string, error) {
	uid, gid, err := astraAgentSandboxIDs()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	full := append([]string{"-c", "safe.directory=*", "-C", dir}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=/bin/true", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "HOME=/var/lib/astra-agent-runs")
	cmd.SysProcAttr = &syscall.SysProcAttr{}
	setProcessCredential(cmd.SysProcAttr, uid, gid)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	out := strings.TrimSpace(stdout.String())
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if out != "" && msg != "" {
			return out + ": " + msg, err
		}
		if msg != "" {
			return msg, err
		}
		return out, err
	}
	return out, nil
}

func astraAgentGitCommitIdentityArgs(msg string) []string {
	return []string{"-c", "user.name=Astra Agent", "-c", "user.email=agent@astra.local", "commit", "-q", "-m", msg}
}

func astraAgentEnsureGitExclude(projectDir string) error {
	gitDir := filepath.Join(projectDir, ".git")
	fi, err := os.Lstat(gitDir)
	if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("项目 Git 元数据不可用")
	}
	infoDir := filepath.Join(gitDir, "info")
	if e := os.MkdirAll(infoDir, 0o755); e != nil {
		return e
	}
	path := filepath.Join(infoDir, "exclude")
	existing := ""
	if raw, e := os.ReadFile(path); e == nil {
		existing = string(raw)
	}
	needed := []string{".astra/review-pr-*.diff", ".astra/*.tmp"}
	changed := false
	for _, line := range needed {
		if !strings.Contains(existing, line) {
			if existing != "" && !strings.HasSuffix(existing, "\n") {
				existing += "\n"
			}
			existing += line + "\n"
			changed = true
		}
	}
	if changed {
		if e := os.WriteFile(path, []byte(existing), 0o644); e != nil {
			return e
		}
	}
	if uid, gid, e := astraAgentSandboxIDs(); e == nil {
		_ = astraAgentChown(infoDir, uid, gid)
		_ = astraAgentChown(path, uid, gid)
	}
	return nil
}

// astraAgentGitCommitDirtySandbox 以沙箱用户提交工作区所有未提交改动（包括新增文件），没有改动时返回 nil。
func astraAgentGitCommitDirtySandbox(dir, message string) (bool, error) {
	status, err := astraAgentRunGitSandbox(dir, 10*time.Second, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return false, fmt.Errorf("读取 Git 状态失败：%s", astraAgentTruncateRunes(status, 180))
	}
	if strings.TrimSpace(status) == "" {
		return false, nil
	}
	if out, err := astraAgentRunGitSandbox(dir, 20*time.Second, "add", "-A"); err != nil {
		return false, fmt.Errorf("暂存改动失败：%s", astraAgentTruncateRunes(out, 180))
	}
	// 排除规则文件可能让暂存区仍然为空。
	if _, err := astraAgentRunGitSandbox(dir, 10*time.Second, "diff", "--cached", "--quiet"); err == nil {
		return false, nil
	}
	args := append([]string{"-c", "user.name=Astra Agent", "-c", "user.email=agent@astra.local"}, "commit", "-q", "-m", message)
	if out, err := astraAgentRunGitSandbox(dir, 20*time.Second, args...); err != nil {
		return false, fmt.Errorf("提交改动失败：%s", astraAgentTruncateRunes(out, 200))
	}
	return true, nil
}

// astraAgentSnapshotProjectBeforeBranch 在创建分支工作树前，确保主工作区当前文件有基线提交。
func astraAgentSnapshotProjectBeforeBranch(projectDir, branch string) error {
	if err := astraAgentEnsureGitExclude(projectDir); err != nil {
		return err
	}
	if _, err := astraAgentRunGitSandbox(projectDir, 10*time.Second, "rev-parse", "--verify", "HEAD"); err != nil {
		args := []string{"-c", "user.name=Astra Agent", "-c", "user.email=agent@astra.local", "commit", "--allow-empty", "-q", "-m", "chore: initialize project workspace"}
		if out, e := astraAgentRunGitSandbox(projectDir, 20*time.Second, args...); e != nil {
			return fmt.Errorf("初始化项目基线提交失败：%s", astraAgentTruncateRunes(out, 200))
		}
		return nil
	}
	if _, err := astraAgentGitCommitDirtySandbox(projectDir, fmt.Sprintf("chore: snapshot before branch %s", astraAgentTruncateRunes(branch, 80))); err != nil {
		return fmt.Errorf("保存主工作区基线失败：%v", err)
	}
	return nil
}

func astraAgentEnsureWorktreesRoot(project *model.AstraAgentProject) (string, error) {
	uid, gid, err := astraAgentSandboxIDs()
	if err != nil {
		return "", err
	}
	base := filepath.Join(astraAgentSandboxRoot, astraAgentWorktreeDirName)
	if fi, err := os.Lstat(base); err == nil {
		if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("工作树根目录状态异常")
		}
	} else if os.IsNotExist(err) {
		if err := os.MkdirAll(base, 0o711); err != nil {
			return "", err
		}
	} else {
		return "", err
	}
	_ = os.Chmod(base, 0o711)
	root, ok := astraAgentProjectWorktreesRoot(project)
	if !ok {
		return "", fmt.Errorf("项目工作树根目录无效")
	}
	if fi, err := os.Lstat(root); err == nil {
		if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("项目工作树目录状态异常")
		}
	} else if os.IsNotExist(err) {
		if err := os.MkdirAll(root, 0o700); err != nil {
			return "", err
		}
	} else {
		return "", err
	}
	if err := astraAgentChown(root, uid, gid); err != nil {
		return "", err
	}
	_ = os.Chmod(root, 0o700)
	return root, nil
}

// astraAgentPrepareBranchWorktree 为分支任务创建独立 git worktree。调用方需持有 astraAgentProjectBranchOpsMu。
func astraAgentPrepareBranchWorktree(project *model.AstraAgentProject, branch string) (string, string, error) {
	if project == nil || project.Id <= 0 {
		return "", "", fmt.Errorf("项目不存在")
	}
	if !astraAgentProjectGitExecutable() {
		return "", "", fmt.Errorf("服务器未安装 git，无法创建分支工作树")
	}
	projectDir, ok := astraAgentProjectWorkspacePath(project.Id, project.Workspace)
	if !ok {
		return "", "", fmt.Errorf("项目工作区路径无效")
	}
	fi, err := os.Lstat(projectDir)
	if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return "", "", fmt.Errorf("项目工作区不存在或已丢失")
	}
	root, err := astraAgentEnsureWorktreesRoot(project)
	if err != nil {
		return "", "", err
	}
	if err := astraAgentSnapshotProjectBeforeBranch(projectDir, branch); err != nil {
		return "", "", err
	}
	name := ""
	wtDir := ""
	for i := 0; i < 3; i++ {
		raw := make([]byte, 8)
		if _, err := rand.Read(raw); err != nil {
			return "", "", err
		}
		name = fmt.Sprintf("wt-%d-%s", project.Id, hex.EncodeToString(raw))
		candidate, ok := astraAgentProjectWorktreePath(project, name)
		if !ok {
			continue
		}
		if _, err := os.Lstat(candidate); os.IsNotExist(err) {
			wtDir = candidate
			break
		}
	}
	if wtDir == "" {
		return "", "", fmt.Errorf("创建分支工作树目录失败，请重试")
	}
	// 已存在同名本地分支则直接检出；否则从当前 HEAD 新建分支。
	branchExists := false
	if _, err := astraAgentRunGitSandbox(projectDir, 10*time.Second, "show-ref", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		branchExists = true
	}
	var out string
	if branchExists {
		out, err = astraAgentRunGitSandbox(projectDir, 30*time.Second, "worktree", "add", wtDir, branch)
	} else {
		out, err = astraAgentRunGitSandbox(projectDir, 30*time.Second, "worktree", "add", "-b", branch, wtDir, "HEAD")
	}
	if err != nil {
		if _, e := os.Lstat(wtDir); e == nil {
			_ = os.RemoveAll(wtDir)
		}
		_, _ = astraAgentRunGitSandbox(projectDir, 10*time.Second, "worktree", "prune")
		msg := astraAgentTruncateRunes(strings.TrimSpace(out), 220)
		if strings.Contains(out, "already checked out") || strings.Contains(out, "already exists") {
			return "", "", fmt.Errorf("该分支已有工作树或已被检出（可能来自已停止的任务），请续跑原任务或合并/清理后再试")
		}
		return "", "", fmt.Errorf("创建分支工作树失败：%s", msg)
	}
	if fi, err := os.Lstat(wtDir); err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		_, _ = astraAgentRunGitSandbox(projectDir, 10*time.Second, "worktree", "remove", "--force", wtDir)
		return "", "", fmt.Errorf("分支工作树创建后校验失败")
	}
	_ = root
	return name, wtDir, nil
}

// astraAgentSetupTaskBranch 在项目锁内校验分支占用并准备工作树。调用方需持有 astraAgentProjectBranchOpsMu。
func astraAgentSetupTaskBranch(project *model.AstraAgentProject, requested string) (*astraAgentBranchSetup, error) {
	branch, base, err := astraAgentNormalizeTaskBranch(project, requested)
	if err != nil {
		return nil, &astraAgentBranchHTTPError{Status: http.StatusBadRequest, Message: err.Error()}
	}
	if busy := astraAgentFindActiveTaskOnBranch(project, branch, 0); busy != nil {
		if branch == base {
			return nil, astraAgentBranchConflictError("默认分支已有进行中的任务，请等待完成或先停止后再发起新任务")
		}
		return nil, astraAgentBranchConflictError(fmt.Sprintf("分支 %s 已有进行中的任务（任务 #%d），请等待完成或先停止", branch, busy.Id))
	}
	setup := &astraAgentBranchSetup{Branch: branch, BaseBranch: base}
	if branch != base {
		if defBusy := astraAgentFindActiveTaskOnBranch(project, base, 0); defBusy != nil {
			return nil, astraAgentBranchConflictError(fmt.Sprintf("默认分支 %s 有进行中的任务（任务 #%d），请等待完成后再创建新的分支任务", base, defBusy.Id))
		}
		wtName, wtDir, werr := astraAgentPrepareBranchWorktree(project, branch)
		if werr != nil {
			return nil, &astraAgentBranchHTTPError{Status: http.StatusConflict, Message: werr.Error()}
		}
		setup.Worktree = wtName
		setup.WorktreeDir = wtDir
		setup.MergeStatus = "pending"
	}
	return setup, nil
}

// astraAgentPrepareBranchWorktreeAtRef 从指定提交/引用创建新的分支工作树（用于远端 PR/MR 源分支修复）。
func astraAgentPrepareBranchWorktreeAtRef(project *model.AstraAgentProject, branch, startRef string) (string, string, error) {
	if project == nil || project.Id <= 0 {
		return "", "", fmt.Errorf("项目不存在")
	}
	if !astraAgentProjectGitExecutable() {
		return "", "", fmt.Errorf("服务器未安装 git，无法创建分支工作树")
	}
	projectDir, ok := astraAgentProjectWorkspacePath(project.Id, project.Workspace)
	if !ok {
		return "", "", fmt.Errorf("项目工作区路径无效")
	}
	fi, err := os.Lstat(projectDir)
	if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return "", "", fmt.Errorf("项目工作区不存在或已丢失")
	}
	if _, err := astraAgentEnsureWorktreesRoot(project); err != nil {
		return "", "", err
	}
	if _, err := astraAgentRunGitSandbox(projectDir, 10*time.Second, "rev-parse", "--verify", startRef+"^{commit}"); err != nil {
		return "", "", fmt.Errorf("起始提交 %s 不存在，无法创建分支工作树", astraAgentTruncateRunes(startRef, 80))
	}
	if _, err := astraAgentRunGitSandbox(projectDir, 10*time.Second, "show-ref", "--verify", "--quiet", "refs/heads/"+branch); err == nil {
		return "", "", fmt.Errorf("本地分支 %s 已存在，请先清理旧分支工作树或换一个分支名", branch)
	}
	name := ""
	wtDir := ""
	for i := 0; i < 3; i++ {
		raw := make([]byte, 8)
		if _, err := rand.Read(raw); err != nil {
			return "", "", err
		}
		name = fmt.Sprintf("wt-%d-%s", project.Id, hex.EncodeToString(raw))
		candidate, ok := astraAgentProjectWorktreePath(project, name)
		if !ok {
			continue
		}
		if _, err := os.Lstat(candidate); os.IsNotExist(err) {
			wtDir = candidate
			break
		}
	}
	if wtDir == "" {
		return "", "", fmt.Errorf("创建分支工作树目录失败，请重试")
	}
	out, err := astraAgentRunGitSandbox(projectDir, 40*time.Second, "worktree", "add", "-b", branch, wtDir, startRef)
	if err != nil {
		if _, e := os.Lstat(wtDir); e == nil {
			_ = os.RemoveAll(wtDir)
		}
		_, _ = astraAgentRunGitSandbox(projectDir, 10*time.Second, "worktree", "prune")
		return "", "", fmt.Errorf("从指定提交创建分支工作树失败：%s", astraAgentTruncateRunes(strings.TrimSpace(out), 220))
	}
	if fi, err := os.Lstat(wtDir); err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		_, _ = astraAgentRunGitSandbox(projectDir, 10*time.Second, "worktree", "remove", "--force", wtDir)
		return "", "", fmt.Errorf("分支工作树创建后校验失败")
	}
	return name, wtDir, nil
}

// astraAgentSetupTaskBranchFromRef 与 astraAgentSetupTaskBranch 一致，但分支起点可指定为已拉取的远端提交。
func astraAgentSetupTaskBranchFromRef(project *model.AstraAgentProject, requested, startRef string) (*astraAgentBranchSetup, error) {
	if strings.TrimSpace(startRef) == "" {
		return astraAgentSetupTaskBranch(project, requested)
	}
	branch, base, err := astraAgentNormalizeTaskBranch(project, requested)
	if err != nil {
		return nil, &astraAgentBranchHTTPError{Status: http.StatusBadRequest, Message: err.Error()}
	}
	if branch == base {
		return nil, &astraAgentBranchHTTPError{Status: http.StatusBadRequest, Message: "从远端提交创建任务必须指定非默认分支"}
	}
	if busy := astraAgentFindActiveTaskOnBranch(project, branch, 0); busy != nil {
		return nil, astraAgentBranchConflictError(fmt.Sprintf("分支 %s 已有进行中的任务（任务 #%d），请等待完成或先停止", branch, busy.Id))
	}
	if defBusy := astraAgentFindActiveTaskOnBranch(project, base, 0); defBusy != nil {
		return nil, astraAgentBranchConflictError(fmt.Sprintf("默认分支 %s 有进行中的任务（任务 #%d），请等待完成后再创建新的分支任务", base, defBusy.Id))
	}
	wtName, wtDir, werr := astraAgentPrepareBranchWorktreeAtRef(project, branch, startRef)
	if werr != nil {
		return nil, &astraAgentBranchHTTPError{Status: http.StatusConflict, Message: werr.Error()}
	}
	return &astraAgentBranchSetup{Branch: branch, BaseBranch: base, Worktree: wtName, WorktreeDir: wtDir, MergeStatus: "pending"}, nil
}

func astraAgentCleanupPreparedBranch(project *model.AstraAgentProject, setup *astraAgentBranchSetup) {
	if project == nil || setup == nil || setup.Worktree == "" {
		return
	}
	projectDir, ok := astraAgentProjectWorkspacePath(project.Id, project.Workspace)
	if !ok {
		return
	}
	wtDir, ok := astraAgentProjectWorktreePath(project, setup.Worktree)
	if !ok {
		return
	}
	_, _ = astraAgentRunGitSandbox(projectDir, 20*time.Second, "worktree", "remove", "--force", wtDir)
	if _, err := os.Lstat(wtDir); err == nil {
		_ = os.RemoveAll(wtDir)
	}
	_, _ = astraAgentRunGitSandbox(projectDir, 10*time.Second, "worktree", "prune")
}

// astraAgentRemoveProjectWorktrees 删除项目时清理该项目全部工作树目录。
func astraAgentRemoveProjectWorktrees(project *model.AstraAgentProject) {
	root, ok := astraAgentProjectWorktreesRoot(project)
	if !ok {
		return
	}
	if fi, err := os.Lstat(root); err == nil && fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 {
		_ = os.RemoveAll(root)
	}
}

func astraAgentTaskWorktreePath(task *model.AstraAgentTask, project *model.AstraAgentProject) (string, bool) {
	if task == nil || project == nil || strings.TrimSpace(task.Worktree) == "" {
		return "", false
	}
	return astraAgentProjectWorktreePath(project, task.Worktree)
}

func astraAgentGitAheadBehind(dir, baseBranch, branch string) (ahead, behind int) {
	if out, err := astraAgentRunGitSandbox(dir, 8*time.Second, "rev-list", "--count", baseBranch+".."+branch); err == nil {
		ahead, _ = strconv.Atoi(strings.TrimSpace(out))
	}
	if out, err := astraAgentRunGitSandbox(dir, 8*time.Second, "rev-list", "--count", branch+".."+baseBranch); err == nil {
		behind, _ = strconv.Atoi(strings.TrimSpace(out))
	}
	return ahead, behind
}

func astraAgentGitDirtyCount(dir string) int {
	out, err := astraAgentRunGitSandbox(dir, 8*time.Second, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return -1
	}
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	return n
}

// astraAgentFinalizeTaskWorktree 在任务成功完成时把工作树中的改动提交到任务分支，供后续合并。
func astraAgentFinalizeTaskWorktree(task *model.AstraAgentTask) {
	if task == nil || task.ProjectId <= 0 || strings.TrimSpace(task.Worktree) == "" {
		return
	}
	project, _ := model.GetAstraAgentProjectById(task.ProjectId)
	if project == nil {
		return
	}
	wtDir, ok := astraAgentTaskWorktreePath(task, project)
	if !ok {
		return
	}
	if fi, err := os.Lstat(wtDir); err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return
	}
	_, _ = astraAgentGitCommitDirtySandbox(wtDir, fmt.Sprintf("astra-agent: task #%d", task.Id))
}

func astraAgentTaskBranchDTO(t *model.AstraAgentTask, project *model.AstraAgentProject) gin.H {
	def := astraAgentProjectDefaultBranch(project)
	branch := astraAgentTaskEffectiveBranch(t, project)
	worktreeExists := false
	ahead, behind, dirty := 0, 0, 0
	if wtDir, ok := astraAgentTaskWorktreePath(t, project); ok {
		if fi, err := os.Lstat(wtDir); err == nil && fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 {
			worktreeExists = true
			dirty = astraAgentGitDirtyCount(wtDir)
			if branch != def {
				ahead, behind = astraAgentGitAheadBehind(wtDir, def, branch)
			}
		}
	}
	conflicts := []string{}
	if strings.TrimSpace(t.MergeConflictJson) != "" {
		_ = json.Unmarshal([]byte(t.MergeConflictJson), &conflicts)
	}
	mergeable := t.Status == "done" && strings.TrimSpace(t.Worktree) != "" && t.MergeStatus != "merged" && worktreeExists
	creator, _ := astraAgentUserDisplayName(t.UserId)
	return gin.H{
		"task_id": t.Id, "title": t.Title, "status": t.Status,
		"branch": branch, "base_branch": t.BaseBranch,
		"is_default_branch": branch == def,
		"worktree_exists":   worktreeExists,
		"merge_status":      t.MergeStatus, "mergeable": mergeable,
		"ahead": ahead, "behind": behind, "dirty_files": dirty,
		"conflicts": conflicts, "merged_at": t.MergedAt, "merge_commit": t.MergeCommit,
		"pr_url": t.PRUrl, "pr_number": t.PRNumber, "pr_provider": t.PRProvider, "pr_state": t.PRState,
		"pr_base_branch": t.PRBaseBranch, "pr_commit": t.PRCommit, "pr_created_at": t.PRCreatedAt,
		"user_id": t.UserId, "creator_name": creator,
		"created_at": t.CreatedAt, "updated_at": t.UpdatedAt, "finished_at": t.FinishedAt,
	}
}

// AstraAgentProjectBranches 返回项目的分支任务与合并状态。
func AstraAgentProjectBranches(c *gin.Context) {
	userId := c.GetInt("id")
	projectId, _ := strconv.Atoi(c.Param("id"))
	project, role := model.GetAstraAgentProjectAccess(projectId, userId)
	if project == nil || role == "" {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "项目不存在或无权访问"})
		return
	}
	def := astraAgentProjectDefaultBranch(project)
	allBranches := []string{}
	if projectDir, ok := astraAgentProjectWorkspacePath(project.Id, project.Workspace); ok {
		if out, err := astraAgentRunGit(projectDir, 8*time.Second, "for-each-ref", "--format=%(refname:short)", "refs/heads"); err == nil {
			for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
				if b := strings.TrimSpace(line); b != "" && len(allBranches) < 100 {
					allBranches = append(allBranches, b)
				}
			}
		}
		sort.Strings(allBranches)
	}
	tasks, _ := model.ListAstraAgentTasksByProjectAny(project.Id, 100)
	activeByBranch := map[string]int{}
	if activeList, _ := model.ListActiveAstraAgentTasksByProjectAny(project.Id); len(activeList) > 0 {
		for _, at := range activeList {
			if at == nil {
				continue
			}
			activeByBranch[astraAgentTaskEffectiveBranch(at, project)] = at.Id
		}
	}
	items := make([]gin.H, 0)
	for _, t := range tasks {
		if t == nil {
			continue
		}
		if strings.TrimSpace(t.Branch) == "" && strings.TrimSpace(t.Worktree) == "" {
			continue
		}
		item := astraAgentTaskBranchDTO(t, project)
		if busyId, ok := activeByBranch[t.Branch]; ok && busyId > 0 {
			item["branch_busy_task_id"] = busyId
			item["mergeable"] = false
		}
		items = append(items, item)
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"project_id": project.Id, "project_name": project.Name,
		"default_branch": def, "branches": allBranches, "tasks": items,
		"can_write": model.AstraAgentTeamRoleRank(role) >= 2,
	}})
}

func astraAgentGitAbortMerge(projectDir string) {
	if _, err := astraAgentRunGitSandbox(projectDir, 15*time.Second, "merge", "--abort"); err != nil {
		_, _ = astraAgentRunGitSandbox(projectDir, 15*time.Second, "reset", "--merge")
	}
}

// astraAgentMergeBranchIntoMain 将已完成任务的独立分支合并回项目默认分支。调用方需持有 astraAgentProjectBranchOpsMu。
func astraAgentMergeBranchIntoMain(project *model.AstraAgentProject, task *model.AstraAgentTask, keepBranch bool) (string, bool, error) {
	if project == nil || task == nil {
		return "", false, astraAgentBranchConflictError("参数无效")
	}
	def := astraAgentProjectDefaultBranch(project)
	if strings.TrimSpace(task.Worktree) == "" || strings.TrimSpace(task.Branch) == "" || task.Branch == def {
		return "", false, astraAgentBranchConflictError("该任务没有独立分支，无需合并")
	}
	if task.Status != "done" {
		return "", false, astraAgentBranchConflictError("只有已完成的审查/开发任务才能合并")
	}
	if task.MergeStatus == "merged" {
		return "", false, astraAgentBranchConflictError("该任务分支已经合并过")
	}
	projectDir, ok := astraAgentProjectWorkspacePath(project.Id, project.Workspace)
	if !ok {
		return "", false, astraAgentBranchConflictError("项目工作区路径无效")
	}
	if fi, err := os.Lstat(projectDir); err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return "", false, astraAgentBranchConflictError("项目工作区不存在或已丢失")
	}
	if busy := astraAgentFindActiveTaskOnBranch(project, def, task.Id); busy != nil {
		return "", false, astraAgentBranchConflictError(fmt.Sprintf("默认分支有进行中的任务（任务 #%d），请等待完成后再合并", busy.Id))
	}
	if busy := astraAgentFindActiveTaskOnBranch(project, task.Branch, 0); busy != nil {
		return "", false, astraAgentBranchConflictError(fmt.Sprintf("分支 %s 有进行中的任务（任务 #%d），请等待完成或先停止后再合并", task.Branch, busy.Id))
	}
	wtDir, ok := astraAgentTaskWorktreePath(task, project)
	if !ok {
		return "", false, astraAgentBranchConflictError("任务工作树路径无效")
	}
	if fi, err := os.Lstat(wtDir); err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return "", false, astraAgentBranchConflictError("任务工作树已不存在（可能已合并或清理）")
	}
	if status, err := astraAgentRunGitSandbox(projectDir, 8*time.Second, "status", "--porcelain", "--untracked-files=all"); err != nil {
		return "", false, astraAgentBranchConflictError("读取主工作区 Git 状态失败：" + astraAgentTruncateRunes(status, 160))
	} else if strings.TrimSpace(status) != "" {
		// 主工作区可能存在默认分支任务留下的未提交改动：先快照提交，保留全部文件后再合并。
		if err := astraAgentEnsureGitExclude(projectDir); err != nil {
			return "", false, astraAgentBranchConflictError(err.Error())
		}
		if _, err := astraAgentGitCommitDirtySandbox(projectDir, fmt.Sprintf("chore: snapshot before merging %s", task.Branch)); err != nil {
			return "", false, astraAgentBranchConflictError("保存主工作区基线失败：" + err.Error())
		}
	}
	if _, err := astraAgentGitCommitDirtySandbox(wtDir, fmt.Sprintf("astra-agent: task #%d", task.Id)); err != nil {
		return "", false, &astraAgentBranchHTTPError{Status: http.StatusInternalServerError, Message: "提交任务分支改动失败：" + err.Error()}
	}
	curBranch, err := astraAgentRunGitSandbox(wtDir, 8*time.Second, "symbolic-ref", "--short", "HEAD")
	if err != nil || strings.TrimSpace(curBranch) != task.Branch {
		return "", false, astraAgentBranchConflictError("任务工作树当前分支与记录不一致，已中止合并")
	}
	ahead, _ := astraAgentGitAheadBehind(wtDir, def, task.Branch)
	if ahead <= 0 {
		return "", false, astraAgentBranchConflictError("该任务分支没有可合并的新提交")
	}
	// 在默认分支的主工作区执行受控合并；冲突时自动中止，保持主工作区干净。
	if out, err := astraAgentRunGitSandbox(projectDir, 40*time.Second, "merge", "--no-ff", "--no-commit", task.Branch); err != nil {
		confOut, _ := astraAgentRunGitSandbox(projectDir, 10*time.Second, "diff", "--name-only", "--diff-filter=U")
		conflicts := []string{}
		for _, line := range strings.Split(strings.TrimSpace(confOut), "\n") {
			if f := strings.TrimSpace(line); f != "" {
				conflicts = append(conflicts, f)
			}
		}
		astraAgentGitAbortMerge(projectDir)
		cj, _ := json.Marshal(conflicts)
		_ = model.UpdateAstraAgentTaskMergeFields(task.Id, map[string]any{
			"merge_status": "conflict", "merge_conflict_json": string(cj), "updated_at": common.GetTimestamp(),
		})
		if len(conflicts) > 0 {
			return "", false, &astraAgentBranchHTTPError{Status: http.StatusConflict, Message: "合并存在冲突，已自动中止合并；请解决冲突后再重试（冲突文件：" + strings.Join(conflicts, ", ") + "）"}
		}
		return "", false, &astraAgentBranchHTTPError{Status: http.StatusConflict, Message: "合并失败，已自动中止：" + astraAgentTruncateRunes(strings.TrimSpace(out), 200)}
	}
	// 有 MERGE_HEAD 时提交 merge commit。
	if _, err := astraAgentRunGitSandbox(projectDir, 10*time.Second, "rev-parse", "-q", "--verify", "MERGE_HEAD"); err == nil {
		args := append([]string{"-c", "user.name=Astra Agent", "-c", "user.email=agent@astra.local"}, "commit", "-q", "-m", fmt.Sprintf("merge: astra task #%d (%s)", task.Id, task.Branch))
		if out, err := astraAgentRunGitSandbox(projectDir, 30*time.Second, args...); err != nil {
			astraAgentGitAbortMerge(projectDir)
			return "", false, &astraAgentBranchHTTPError{Status: http.StatusInternalServerError, Message: "提交合并结果失败：" + astraAgentTruncateRunes(out, 200)}
		}
	}
	commit, _ := astraAgentRunGitSandbox(projectDir, 10*time.Second, "rev-parse", "HEAD")
	commit = strings.TrimSpace(commit)
	deleted := false
	// 合并成功后移除工作树；默认同时删除已合并的分支，保留则可通过 keep_branch=true 控制。
	if _, err := astraAgentRunGitSandbox(projectDir, 30*time.Second, "worktree", "remove", "--force", wtDir); err != nil {
		if fi, e := os.Lstat(wtDir); e == nil && fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 {
			_ = os.RemoveAll(wtDir)
		}
		_, _ = astraAgentRunGitSandbox(projectDir, 10*time.Second, "worktree", "prune")
	}
	if !keepBranch {
		if _, err := astraAgentRunGitSandbox(projectDir, 15*time.Second, "branch", "-d", task.Branch); err == nil {
			deleted = true
		}
	}
	now := common.GetTimestamp()
	_ = model.UpdateAstraAgentTaskMergeFields(task.Id, map[string]any{
		"merge_status": "merged", "merge_conflict_json": "", "merged_at": now, "merge_commit": commit, "updated_at": now,
	})
	task.MergeStatus = "merged"
	task.MergedAt = now
	task.MergeCommit = commit
	task.MergeConflictJson = ""
	return commit, deleted, nil
}

func AstraAgentMergeTaskBranch(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	task, err := model.GetAstraAgentTask(id, userId)
	if err != nil || task == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	if task.ProjectId <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "该任务没有关联项目工作区，无法合并"})
		return
	}
	project, role := model.GetAstraAgentProjectAccess(task.ProjectId, userId)
	if project == nil || role == "" {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "项目不存在或无权访问"})
		return
	}
	if model.AstraAgentTeamRoleRank(role) < 2 {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只读成员不能合并任务分支"})
		return
	}
	keepBranch := false
	if raw, rerr := io.ReadAll(io.LimitReader(c.Request.Body, 64*1024)); rerr == nil && len(bytes.TrimSpace(raw)) > 0 {
		var req struct {
			KeepBranch bool `json:"keep_branch"`
		}
		if jerr := json.Unmarshal(raw, &req); jerr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求体不是合法 JSON"})
			return
		}
		keepBranch = req.KeepBranch
	}
	astraAgentProjectBranchOpsMu.Lock()
	defer astraAgentProjectBranchOpsMu.Unlock()
	fresh, _ := model.GetAstraAgentTaskById(task.Id)
	if fresh == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	commit, deletedBranch, merr := astraAgentMergeBranchIntoMain(project, fresh, keepBranch)
	if merr != nil {
		var herr *astraAgentBranchHTTPError
		if errors.As(merr, &herr) {
			payload := gin.H{"success": false, "message": herr.Message}
			if refreshed, _ := model.GetAstraAgentTaskById(task.Id); refreshed != nil {
				payload["data"] = gin.H{"task": astraTaskDTO(refreshed, false), "merge_status": refreshed.MergeStatus}
				if strings.TrimSpace(refreshed.MergeConflictJson) != "" {
					var conflicts []string
					if json.Unmarshal([]byte(refreshed.MergeConflictJson), &conflicts) == nil {
						payload["conflicts"] = conflicts
					}
				}
			}
			c.JSON(herr.Status, payload)
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": merr.Error()})
		return
	}
	refreshed, _ := model.GetAstraAgentTaskById(task.Id)
	if refreshed == nil {
		refreshed = fresh
	}
	astraAgentTeamAudit(c, project.TeamId, userId, "task.merge", "task", task.Id, fmt.Sprintf("合并任务分支 %s 到 %s（%s）", task.Branch, astraAgentProjectDefaultBranch(project), astraAgentTruncateRunes(commit, 12)))
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"task": astraTaskDTO(refreshed, false), "merge_status": "merged", "merge_commit": commit,
		"branch": task.Branch, "deleted_branch": deletedBranch, "keep_branch": keepBranch,
	}, "message": "已合并到 " + astraAgentProjectDefaultBranch(project)})
}

// astraAgentApplyBranchFields 供任务创建流程填入分支字段。
func astraAgentApplyBranchFields(task *model.AstraAgentTask, setup *astraAgentBranchSetup) {
	if task == nil || setup == nil {
		return
	}
	task.Branch = setup.Branch
	task.BaseBranch = setup.BaseBranch
	task.Worktree = setup.Worktree
	task.MergeStatus = setup.MergeStatus
}
