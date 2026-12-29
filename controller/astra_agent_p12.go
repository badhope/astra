package controller

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

// P12：分支生命周期清理、冲突解决协助任务、PR 审查发现问题一键转修复分支任务。

func astraAgentP12ReadOptionalJSON(c *gin.Context, dst any) error {
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, 64*1024))
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	return json.Unmarshal(raw, dst)
}

func astraAgentP12WriteAccess(taskId int, userId int) (*model.AstraAgentTask, *model.AstraAgentProject, int, string) {
	task, _ := model.GetAstraAgentTask(taskId, userId)
	if task == nil {
		return nil, nil, http.StatusNotFound, "任务不存在"
	}
	if task.ProjectId <= 0 {
		return task, nil, http.StatusBadRequest, "该任务没有关联项目工作区"
	}
	project, role := model.GetAstraAgentProjectAccess(task.ProjectId, userId)
	if project == nil || role == "" {
		return nil, nil, http.StatusNotFound, "项目不存在或无权访问"
	}
	if model.AstraAgentTeamRoleRank(role) < 2 {
		return task, project, http.StatusForbidden, "只读成员不能执行该操作"
	}
	return task, project, 0, ""
}

// AstraAgentDiscardTaskBranch 放弃任务分支：停止后未合并/冲突的工作树可一键清理，默认同时删除本地分支。
func AstraAgentDiscardTaskBranch(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	var req struct {
		KeepBranch bool `json:"keep_branch"`
	}
	if err := astraAgentP12ReadOptionalJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求体不是合法 JSON"})
		return
	}
	task, project, status, msg := astraAgentP12WriteAccess(id, userId)
	if status != 0 {
		c.JSON(status, gin.H{"success": false, "message": msg})
		return
	}
	if task.Status == "queued" || task.Status == "running" || task.Status == "waiting_approval" {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务仍在进行中，请先停止任务再放弃分支"})
		return
	}
	def := astraAgentProjectDefaultBranch(project)
	if strings.TrimSpace(task.Worktree) == "" || strings.TrimSpace(task.Branch) == "" || task.Branch == def {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "该任务没有可放弃的独立分支工作树"})
		return
	}
	if task.MergeStatus == "merged" {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "该分支已合并，无需放弃"})
		return
	}
	astraAgentProjectBranchOpsMu.Lock()
	defer astraAgentProjectBranchOpsMu.Unlock()
	fresh, _ := model.GetAstraAgentTaskById(task.Id)
	if fresh == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	if busy := astraAgentFindActiveTaskOnBranch(project, fresh.Branch, 0); busy != nil {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": fmt.Sprintf("分支 %s 有进行中的任务（任务 #%d），请先停止或等待完成后再放弃", fresh.Branch, busy.Id)})
		return
	}
	projectDir, ok := astraAgentProjectWorkspacePath(project.Id, project.Workspace)
	if !ok {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "项目工作区路径无效"})
		return
	}
	wtDir, wtOK := astraAgentTaskWorktreePath(fresh, project)
	worktreeRemoved := false
	if wtOK {
		if fi, err := os.Lstat(wtDir); err == nil {
			if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
				c.JSON(http.StatusConflict, gin.H{"success": false, "message": "工作树路径状态异常，已拒绝清理"})
				return
			}
			if _, err := astraAgentRunGitSandbox(projectDir, 30*time.Second, "worktree", "remove", "--force", wtDir); err != nil {
				_ = os.RemoveAll(wtDir)
			}
			_, _ = astraAgentRunGitSandbox(projectDir, 10*time.Second, "worktree", "prune")
			if _, err := os.Lstat(wtDir); os.IsNotExist(err) {
				worktreeRemoved = true
			} else {
				c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "清理分支工作树失败，请稍后重试"})
				return
			}
		}
	}
	branchDeleted := false
	if !req.KeepBranch {
		if out, err := astraAgentRunGitSandbox(projectDir, 15*time.Second, "branch", "-D", fresh.Branch); err != nil {
			if !strings.Contains(out, "not found") {
				c.JSON(http.StatusConflict, gin.H{"success": false, "message": "删除本地分支失败：" + astraAgentTruncateRunes(out, 160)})
				return
			}
		} else {
			branchDeleted = true
		}
	}
	if err := model.ClearAstraAgentWorktreeTasks(project.Id, fresh.Worktree); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "更新任务状态失败"})
		return
	}
	astraAgentTeamAudit(c, project.TeamId, userId, "task.discard_branch", "task", fresh.Id, fmt.Sprintf("放弃分支 %s 的工作树%s", fresh.Branch, map[bool]string{true: "并删除本地分支", false: "（保留本地分支）"}[branchDeleted]))
	refreshed, _ := model.GetAstraAgentTaskById(fresh.Id)
	if refreshed == nil {
		refreshed = fresh
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"task": astraTaskDTO(refreshed, false), "branch": fresh.Branch, "worktree_removed": worktreeRemoved,
		"branch_deleted": branchDeleted, "kept_branch": req.KeepBranch,
	}, "message": "已放弃该分支工作树"})
}

// AstraAgentResolveTaskConflict 在分支工作树内合入默认分支并创建冲突解决任务：Agent 解决冲突后由 Worker 自动提交 merge commit。
func AstraAgentResolveTaskConflict(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	var req struct {
		Model   string  `json:"model"`
		Group   string  `json:"group"`
		MaxCost float64 `json:"max_cost"`
	}
	if err := astraAgentP12ReadOptionalJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求体不是合法 JSON"})
		return
	}
	task, project, status, msg := astraAgentP12WriteAccess(id, userId)
	if status != 0 {
		c.JSON(status, gin.H{"success": false, "message": msg})
		return
	}
	if task.Status != "done" {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "只有已完成的任务才能处理合并冲突"})
		return
	}
	if task.MergeStatus != "conflict" {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "该任务当前没有待解决的合并冲突"})
		return
	}
	def := astraAgentProjectDefaultBranch(project)
	if strings.TrimSpace(task.Worktree) == "" || strings.TrimSpace(task.Branch) == "" || task.Branch == def {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "该任务没有独立分支工作树"})
		return
	}
	projectDir, ok := astraAgentProjectWorkspacePath(project.Id, project.Workspace)
	if !ok {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "项目工作区路径无效"})
		return
	}
	wtDir, ok := astraAgentTaskWorktreePath(task, project)
	if !ok {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务工作树路径无效"})
		return
	}
	if fi, err := os.Lstat(wtDir); err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务工作树已不存在，无法解决冲突；可先放弃分支"})
		return
	}

	conflictFiles := []string{}
	alreadyResolved := false
	astraAgentProjectBranchOpsMu.Lock()
	fresh, _ := model.GetAstraAgentTaskById(task.Id)
	if fresh == nil {
		astraAgentProjectBranchOpsMu.Unlock()
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	if busy := astraAgentFindActiveTaskOnBranch(project, fresh.Branch, 0); busy != nil {
		astraAgentProjectBranchOpsMu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": fmt.Sprintf("分支 %s 有进行中的任务（任务 #%d），请等待完成后再解决冲突", fresh.Branch, busy.Id)})
		return
	}
	if defBusy := astraAgentFindActiveTaskOnBranch(project, def, 0); defBusy != nil {
		astraAgentProjectBranchOpsMu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": fmt.Sprintf("默认分支有进行中的任务（任务 #%d），请等待完成后再解决冲突", defBusy.Id)})
		return
	}
	if err := astraAgentEnsureGitExclude(projectDir); err != nil {
		astraAgentProjectBranchOpsMu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": err.Error()})
		return
	}
	if mainStatus, err := astraAgentRunGitSandbox(projectDir, 8*time.Second, "status", "--porcelain", "--untracked-files=all"); err == nil && strings.TrimSpace(mainStatus) != "" {
		if _, err := astraAgentGitCommitDirtySandbox(projectDir, fmt.Sprintf("chore: snapshot before conflict resolution %s", fresh.Branch)); err != nil {
			astraAgentProjectBranchOpsMu.Unlock()
			c.JSON(http.StatusConflict, gin.H{"success": false, "message": "保存主工作区基线失败：" + err.Error()})
			return
		}
	}
	curBranch, berr := astraAgentRunGitSandbox(wtDir, 8*time.Second, "symbolic-ref", "--short", "HEAD")
	if berr != nil || strings.TrimSpace(curBranch) != fresh.Branch {
		astraAgentProjectBranchOpsMu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务工作树当前分支与记录不一致，已中止"})
		return
	}
	_, mergeHeadErr := astraAgentRunGitSandbox(wtDir, 8*time.Second, "rev-parse", "-q", "--verify", "MERGE_HEAD")
	if mergeHeadErr != nil {
		if out, err := astraAgentRunGitSandbox(wtDir, 40*time.Second, "merge", "--no-ff", "--no-commit", def); err != nil {
			confOut, _ := astraAgentRunGitSandbox(wtDir, 10*time.Second, "diff", "--name-only", "--diff-filter=U")
			for _, line := range strings.Split(strings.TrimSpace(confOut), "\n") {
				if f := strings.TrimSpace(line); f != "" {
					conflictFiles = append(conflictFiles, f)
				}
			}
			if len(conflictFiles) == 0 {
				astraAgentGitAbortMerge(wtDir)
				astraAgentProjectBranchOpsMu.Unlock()
				c.JSON(http.StatusConflict, gin.H{"success": false, "message": "自动合入默认分支失败，已回滚：" + astraAgentTruncateRunes(strings.TrimSpace(out), 180)})
				return
			}
		}
	}
	// 已处于合并中且没有未解决文件（例如上次修复任务已改完但未提交）：直接补 merge commit。
	_, mergeHeadNow := astraAgentRunGitSandbox(wtDir, 8*time.Second, "rev-parse", "-q", "--verify", "MERGE_HEAD")
	if len(conflictFiles) == 0 {
		conflictFiles = nil
		confOut, _ := astraAgentRunGitSandbox(wtDir, 10*time.Second, "diff", "--name-only", "--diff-filter=U")
		for _, line := range strings.Split(strings.TrimSpace(confOut), "\n") {
			if f := strings.TrimSpace(line); f != "" {
				conflictFiles = append(conflictFiles, f)
			}
		}
	}
	if mergeHeadNow == nil && len(conflictFiles) == 0 {
		args := append([]string{"-c", "user.name=Astra Agent", "-c", "user.email=agent@astra.local"}, "commit", "-q", "-m", fmt.Sprintf("merge: %s into %s (auto)", def, fresh.Branch))
		if out, err := astraAgentRunGitSandbox(wtDir, 30*time.Second, args...); err != nil {
			astraAgentGitAbortMerge(wtDir)
			astraAgentProjectBranchOpsMu.Unlock()
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "提交已解决的合并失败：" + astraAgentTruncateRunes(out, 180)})
			return
		}
		_ = model.UpdateAstraAgentTaskMergeFields(fresh.Id, map[string]any{"merge_status": "pending", "merge_conflict_json": ""})
		alreadyResolved = true
	}
	astraAgentProjectBranchOpsMu.Unlock()

	if alreadyResolved {
		refreshed, _ := model.GetAstraAgentTaskById(fresh.Id)
		astraAgentTeamAudit(c, project.TeamId, userId, "task.resolve_conflict", "task", fresh.Id, "冲突已自动消失，已在分支完成合并提交")
		c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"resolved": true, "task_id": 0, "branch": fresh.Branch, "conflicts": []string{}, "task": astraTaskDTO(refreshed, false)}, "message": "分支已自动合入默认分支，无需修复；请重新点击合并"})
		return
	}

	modelName := strings.TrimSpace(req.Model)
	group := strings.TrimSpace(req.Group)
	if modelName == "" || group == "" {
		defModel, defGroup := astraAgentGitDefaultRoute()
		if modelName == "" {
			modelName = defModel
		}
		if group == "" {
			group = defGroup
		}
	}
	maxCostQuota := int64(0)
	if req.MaxCost > 0 {
		mc := math.Round(req.MaxCost*100) / 100
		if mc < 0.5 || mc > astraAgentMaxCostCNY {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "单任务金额上限需在 ¥0.5 到 ¥20 之间"})
			return
		}
		maxCostQuota = int64(math.Ceil(mc * astraAgentQuotaPerCNY))
	}
	var pb strings.Builder
	pb.WriteString("你正在解决分支合并冲突。\n")
	fmt.Fprintf(&pb, "当前分支：%s\n默认分支：%s\n", fresh.Branch, def)
	fmt.Fprintf(&pb, "冲突文件：%s\n", strings.Join(conflictFiles, ", "))
	pb.WriteString("冲突文件已带 Git 冲突标记（<<<<<<< / ======= / >>>>>>>）。请逐一检查并解决所有冲突：保留双方合理改动、移除冲突标记、保持代码可编译并运行可用测试/检查。不要执行 git merge --abort，不要切换分支。完成后调用 finish 总结冲突处理结果；系统会自动提交并完成合并。")
	prompt := pb.String()
	if len([]rune(prompt)) > 4000 {
		prompt = string([]rune(prompt)[:3980]) + "…"
	}
	title := astraAgentTruncateRunes(fmt.Sprintf("解决冲突：分支 %s 合并 %s", fresh.Branch, def), 40)
	newTask, err := astraAgentCreateAutomationTask(astraAgentAutoTaskSpec{
		UserId: userId, ProjectId: project.Id, Branch: fresh.Branch, ReuseWorktree: fresh.Worktree,
		Title: title, Prompt: prompt, Model: modelName, Group: group, PermissionMode: "build", MaxCostQuotaCap: maxCostQuota,
		QueueWeight: astraAgentQueueWeightFix,
	})
	if err != nil {
		astraAgentProjectBranchOpsMu.Lock()
		astraAgentGitAbortMerge(wtDir)
		astraAgentProjectBranchOpsMu.Unlock()
		code := http.StatusBadRequest
		if strings.Contains(err.Error(), "已有进行中的任务") || strings.Contains(err.Error(), "默认分支") || strings.Contains(err.Error(), "最多同时保留") {
			code = http.StatusConflict
		}
		c.JSON(code, gin.H{"success": false, "message": err.Error()})
		return
	}
	confJSON, _ := json.Marshal(conflictFiles)
	_ = model.UpdateAstraAgentTaskMergeFields(fresh.Id, map[string]any{"merge_conflict_json": string(confJSON)})
	astraAgentTeamAudit(c, project.TeamId, userId, "task.resolve_conflict", "task", fresh.Id, fmt.Sprintf("创建冲突修复任务 #%d（分支 %s，冲突文件：%s）", newTask.Id, fresh.Branch, strings.Join(conflictFiles, ", ")))
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"resolved": false, "parent_task_id": fresh.Id, "task": astraTaskDTO(newTask, true),
		"task_id": newTask.Id, "branch": fresh.Branch, "conflicts": conflictFiles,
	}, "message": fmt.Sprintf("已创建冲突修复任务 #%d，完成后请重新点击合并", newTask.Id)})
}

// AstraAgentReviewFixTask 将 PR/MR 审查发现一键转成项目修复分支任务；有仓库自动化时拉取 PR/MR 源分支作为起点，供后续推送回评。
func AstraAgentReviewFixTask(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	var req struct {
		Model   string  `json:"model"`
		Group   string  `json:"group"`
		MaxCost float64 `json:"max_cost"`
	}
	if err := astraAgentP12ReadOptionalJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求体不是合法 JSON"})
		return
	}
	review, _ := model.GetAstraAgentReviewById(id)
	if review == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "审查记录不存在"})
		return
	}
	project, role := model.GetAstraAgentProjectAccess(review.ProjectId, userId)
	if project == nil || role == "" {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "审查记录不存在"})
		return
	}
	if model.AstraAgentTeamRoleRank(role) < 2 {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只读成员不能创建修复任务"})
		return
	}
	if review.Status != "done" {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "只有已完成审查且产生结论的记录才能创建修复任务"})
		return
	}
	findings := []astraAgentReviewFinding{}
	if strings.TrimSpace(review.FindingsJson) != "" {
		_ = json.Unmarshal([]byte(review.FindingsJson), &findings)
	}
	if review.Verdict == "pass" && len(findings) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "本次审查通过且没有发现需要修复的问题"})
		return
	}
	if review.FixTaskId > 0 {
		if existing, _ := model.GetAstraAgentTaskById(review.FixTaskId); existing != nil {
			c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
				"reused": true, "review_id": review.Id, "task_id": existing.Id, "branch": existing.Branch,
				"task": astraTaskDTO(existing, false), "fix_remote_ref": review.FixRemoteRef, "fix_remote_sha": review.FixRemoteSha,
			}, "message": fmt.Sprintf("该审查已有修复任务 #%d", existing.Id)})
			return
		}
	}
	if !astraAgentProjectWorkspaceAlive(project) {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "项目工作区不存在或已丢失"})
		return
	}
	modelName := strings.TrimSpace(req.Model)
	group := strings.TrimSpace(req.Group)
	if modelName == "" || group == "" {
		defModel, defGroup := astraAgentGitDefaultRoute()
		if modelName == "" {
			modelName = defModel
		}
		if group == "" {
			group = defGroup
		}
	}
	maxCostQuota := int64(0)
	if req.MaxCost > 0 {
		mc := math.Round(req.MaxCost*100) / 100
		if mc < 0.5 || mc > astraAgentMaxCostCNY {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "单任务金额上限需在 ¥0.5 到 ¥20 之间"})
			return
		}
		maxCostQuota = int64(math.Ceil(mc * astraAgentQuotaPerCNY))
	}
	branch := fmt.Sprintf("fix/pr-%d-%d", review.Number, review.Id)
	if review.Number <= 0 {
		branch = fmt.Sprintf("fix/review-%d", review.Id)
	}
	var remotePR *astraAgentP13RemotePR
	startRef := ""
	var hook *model.AstraAgentGitHook
	if review.HookId > 0 {
		hook, _ = model.GetAstraAgentGitHook(review.HookId)
		if hook != nil {
			pr, ferr := astraAgentP13FetchPRSource(hook, review.Number)
			if ferr != nil {
				c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "读取 PR/MR 源分支失败：" + ferr.Error()})
				return
			}
			cloneURL, verr := astraAgentP13ValidateCloneURL(pr.CloneURL, astraAgentReviewProviderBase(hook))
			if verr != nil {
				c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "PR/MR 源仓库地址不可用：" + verr.Error()})
				return
			}
			pr.CloneURL = cloneURL
			projectDir, ok := astraAgentProjectWorkspacePath(project.Id, project.Workspace)
			if !ok {
				c.JSON(http.StatusConflict, gin.H{"success": false, "message": "项目工作区路径无效"})
				return
			}
			startRef = fmt.Sprintf("refs/astra/pr-review-%d", review.Id)
			if ferr := astraAgentP13FetchRemoteStartRef(projectDir, pr, hook.Provider, hook.AccessToken, startRef); ferr != nil {
				c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": ferr.Error()})
				return
			}
			remotePR = pr
		}
	}
	var pb strings.Builder
	pb.WriteString("你在项目仓库的修复分支中处理一次 PR/MR 审查发现的问题。\n")
	if remotePR != nil {
		fmt.Fprintf(&pb, "当前修复分支已拉取 PR/MR 源分支：%s @ %s\n", remotePR.HeadRef, astraAgentTruncateRunes(remotePR.HeadSHA, 12))
	}
	fmt.Fprintf(&pb, "仓库：%s\nPR/MR：#%d %s\n审查结论：%s\n", review.Repo, review.Number, review.Title, review.Verdict)
	if strings.TrimSpace(review.Summary) != "" {
		fmt.Fprintf(&pb, "审查摘要：%s\n", astraAgentTruncateRunes(review.Summary, 500))
	}
	pb.WriteString("审查发现：\n")
	limit := 8
	for i, f := range findings {
		if i >= limit {
			fmt.Fprintf(&pb, "- ……其余 %d 条发现已省略\n", len(findings)-limit)
			break
		}
		loc := astraAgentTruncateRunes(strings.TrimSpace(f.Path), 120)
		if f.Line > 0 {
			loc += ":" + strconv.Itoa(f.Line)
		}
		line := fmt.Sprintf("- [%s] %s %s", astraAgentReviewNormalizeSeverity(f.Severity), loc, astraAgentTruncateRunes(f.Title, 120))
		if strings.TrimSpace(f.Body) != "" {
			line += " — " + astraAgentTruncateRunes(f.Body, 260)
		}
		pb.WriteString(line + "\n")
	}
	pb.WriteString("请结合上述文件、行号和问题描述排查并修复；不要只回复建议，要直接改代码。修复后尽量运行相关测试或静态检查，完成后调用 finish 总结修复项与验证结果。不要自行执行 git push；完成后可在审查面板将修复分支推送到远端 PR/MR 并回评。")
	prompt := pb.String()
	if len([]rune(prompt)) > 4000 {
		prompt = string([]rune(prompt)[:3980]) + "…"
	}
	title := astraAgentTruncateRunes(fmt.Sprintf("修复 PR #%d 审查问题", review.Number), 40)
	task, err := astraAgentCreateAutomationTask(astraAgentAutoTaskSpec{
		UserId: userId, ProjectId: project.Id, Branch: branch, StartRef: startRef, Title: title, Prompt: prompt,
		Model: modelName, Group: group, PermissionMode: "build", MaxCostQuotaCap: maxCostQuota,
		QueueWeight: astraAgentQueueWeightFix,
	})
	if err != nil {
		code := http.StatusBadRequest
		if strings.Contains(err.Error(), "已有进行中的任务") || strings.Contains(err.Error(), "默认分支") || strings.Contains(err.Error(), "最多同时保留") {
			code = http.StatusConflict
		}
		c.JSON(code, gin.H{"success": false, "message": err.Error()})
		return
	}
	fields := map[string]any{
		"fix_task_id": task.Id, "fix_branch": branch, "fix_pushed": false, "fix_push_error": "",
		"fix_remote_url": "", "fix_remote_ref": "", "fix_remote_sha": "",
	}
	if remotePR != nil {
		fields["fix_remote_url"] = remotePR.CloneURL
		fields["fix_remote_ref"] = remotePR.HeadRef
		fields["fix_remote_sha"] = remotePR.HeadSHA
	}
	_ = model.UpdateAstraAgentReviewFields(review.Id, fields)
	astraAgentTeamAudit(c, project.TeamId, userId, "review.fix_task", "review", review.Id, fmt.Sprintf("审查记录 #%d 创建修复分支任务 #%d（分支 %s）", review.Id, task.Id, branch))
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"reused": false, "review_id": review.Id, "task_id": task.Id, "branch": branch,
		"fix_remote_ref": func() string {
			if remotePR != nil {
				return remotePR.HeadRef
			}
			return ""
		}(), "task": astraTaskDTO(task, true),
	}, "message": fmt.Sprintf("已创建修复分支任务 #%d（分支 %s）", task.Id, branch)})
}
