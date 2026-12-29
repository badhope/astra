package controller

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

// 项目工作区与一次性任务工作区放在同一个沙箱根目录下，但名称前缀为 project-，
// 定时清理任务工作区的逻辑只匹配 task- 目录，因此项目目录不会被回收。
var astraAgentProjectWorkspaceRe = regexp.MustCompile(`^project-[0-9]+-[0-9a-f]{16}$`)

const (
	astraAgentMaxProjectsPerUser = 20
	astraAgentProjectMaxFiles    = 30000
	astraAgentProjectMaxBytes    = int64(300 << 20)
	astraAgentProjectCloneSec    = 150
	astraAgentProjectMaxMemory   = 8000
)

func astraAgentProjectWorkspacePath(projectId int, name string) (string, bool) {
	if projectId <= 0 || name == "" || filepath.Base(name) != name || !astraAgentProjectWorkspaceRe.MatchString(name) {
		return "", false
	}
	if !strings.HasPrefix(name, fmt.Sprintf("project-%d-", projectId)) {
		return "", false
	}
	return filepath.Join(astraAgentSandboxRoot, name), true
}

// astraAgentTaskWorkspace 返回任务当前实际使用的目录：关联项目时使用项目持久化工作区，否则使用任务临时工作区。
func astraAgentTaskWorkspace(task *model.AstraAgentTask) (string, bool) {
	if task == nil {
		return "", false
	}
	if task.ProjectId > 0 {
		p, _ := model.GetAstraAgentProjectById(task.ProjectId)
		if p == nil {
			return "", false
		}
		if strings.TrimSpace(task.Worktree) != "" {
			return astraAgentTaskWorktreePath(task, p)
		}
		return astraAgentProjectWorkspacePath(p.Id, p.Workspace)
	}
	return astraAgentWorkspacePath(task.Id, task.Workspace)
}

func astraAgentProjectWorkspaceAlive(project *model.AstraAgentProject) bool {
	if project == nil {
		return false
	}
	dir, ok := astraAgentProjectWorkspacePath(project.Id, project.Workspace)
	if !ok {
		return false
	}
	fi, err := os.Lstat(dir)
	return err == nil && fi.IsDir() && fi.Mode()&os.ModeSymlink == 0
}

func astraAgentChownTree(dir string, uid, gid int) error {
	return filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			_ = os.Lchown(path, uid, gid)
			return nil
		}
		if err := astraAgentChown(path, uid, gid); err != nil {
			return err
		}
		if d.IsDir() {
			_ = os.Chmod(path, 0o700)
		}
		return nil
	})
}

func astraAgentValidateProjectName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", fmt.Errorf("项目名称不能为空")
	}
	if utf8.RuneCountInString(name) > 60 {
		return "", fmt.Errorf("项目名称不能超过 60 字")
	}
	if strings.ContainsAny(name, "\x00\r\n\t") {
		return "", fmt.Errorf("项目名称包含非法字符")
	}
	return name, nil
}

var astraAgentGitBranchRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,79}$`)

func astraAgentValidateGitBranch(raw string) (string, error) {
	branch := strings.TrimSpace(raw)
	if branch == "" {
		return "", nil
	}
	if !astraAgentGitBranchRe.MatchString(branch) || strings.Contains(branch, "..") || strings.Contains(branch, "//") || strings.HasSuffix(branch, "/") || strings.HasSuffix(branch, ".lock") {
		return "", fmt.Errorf("分支名不合法")
	}
	return branch, nil
}

var astraAgentGitHostAllowlist = map[string]bool{
	"github.com":      true,
	"www.github.com":  true,
	"gitee.com":       true,
	"www.gitee.com":   true,
	"gitcode.com":     true,
	"www.gitcode.com": true,
	"gitlab.com":      true,
	"www.gitlab.com":  true,
	"codeberg.org":    true,
	"bitbucket.org":   true,
}

func astraAgentValidateRepoURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if len(raw) > 500 || strings.ContainsAny(raw, " \t\r\n\\") {
		return "", fmt.Errorf("仓库地址不合法")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("只支持 https:// 开头的公开仓库地址")
	}
	host := strings.ToLower(u.Hostname())
	if !astraAgentGitHostAllowlist[host] {
		return "", fmt.Errorf("暂只支持 GitHub、Gitee、GitCode、GitLab、Codeberg、Bitbucket 的公开仓库")
	}
	if u.Port() != "" && u.Port() != "443" {
		return "", fmt.Errorf("仓库地址端口不合法")
	}
	p := strings.TrimSuffix(u.Path, "/")
	if p == "" || !strings.Contains(strings.Trim(p, "/"), "/") || strings.Contains(p, "..") {
		return "", fmt.Errorf("仓库地址格式应为 https://github.com/用户名/仓库名")
	}
	clean := "https://" + host + p
	if !strings.HasSuffix(clean, ".git") {
		clean += ".git"
	}
	return clean, nil
}

func astraAgentRunGit(dir string, timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	full := append([]string{"-c", "safe.directory=*", "-C", dir}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=/bin/true", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func astraAgentProjectGitExecutable() bool {
	_, err := exec.LookPath("git")
	return err == nil
}

// astraAgentInitProjectWorkspace 创建项目目录；有 repo_url 时浅克隆公开仓库，否则初始化一个空 Git 仓库。
func astraAgentInitProjectWorkspace(project *model.AstraAgentProject) (string, string, error) {
	uid, gid, err := astraAgentSandboxIDs()
	if err != nil {
		return "", "", err
	}
	if err := os.MkdirAll(astraAgentSandboxRoot, 0o711); err != nil {
		return "", "", err
	}
	name := ""
	var dir string
	for i := 0; i < 3; i++ {
		raw := make([]byte, 8)
		if _, err := rand.Read(raw); err != nil {
			return "", "", err
		}
		name = fmt.Sprintf("project-%d-%s", project.Id, hex.EncodeToString(raw))
		dir = filepath.Join(astraAgentSandboxRoot, name)
		if e := os.Mkdir(dir, 0o700); e == nil {
			break
		} else if !os.IsExist(e) {
			return "", "", e
		}
		dir = ""
	}
	if dir == "" {
		return "", "", fmt.Errorf("创建项目工作区失败")
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	if project.RepoUrl != "" {
		if !astraAgentProjectGitExecutable() {
			cleanup()
			return "", "", fmt.Errorf("服务器未安装 git，无法克隆仓库")
		}
		cloneCtx, cancel := context.WithTimeout(context.Background(), astraAgentProjectCloneSec*time.Second)
		defer cancel()
		args := []string{"clone", "--depth", "1", "--single-branch", "--config", "core.symlinks=false", "--config", "core.autocrlf=false"}
		if project.Branch != "" {
			args = append(args, "--branch", project.Branch)
		}
		args = append(args, "--", project.RepoUrl, dir)
		cmd := exec.CommandContext(cloneCtx, "git", args...)
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=/bin/true", "GIT_CONFIG_NOSYSTEM=1",
			"GIT_HTTP_LOW_SPEED_LIMIT=1000", "GIT_HTTP_LOW_SPEED_TIME=30")
		out, e := cmd.CombinedOutput()
		if e != nil {
			cleanup()
			msg := strings.TrimSpace(string(out))
			if cloneCtx.Err() == context.DeadlineExceeded {
				return "", "", fmt.Errorf("克隆仓库超时（%d 秒），请检查仓库地址或分支", astraAgentProjectCloneSec)
			}
			if len(msg) > 200 {
				msg = msg[len(msg)-200:]
			}
			return "", "", fmt.Errorf("克隆仓库失败：%s", strings.ReplaceAll(msg, "\n", " "))
		}
		// 限制仓库体积与文件数量，避免一个超大仓库拖垮磁盘或任务上下文。
		fileCount := 0
		var total int64
		over := false
		_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				return nil
			}
			fileCount++
			if info, e := d.Info(); e == nil {
				total += info.Size()
			}
			if fileCount > astraAgentProjectMaxFiles || total > astraAgentProjectMaxBytes {
				over = true
				return fmt.Errorf("too large")
			}
			return nil
		})
		if over {
			cleanup()
			return "", "", fmt.Errorf("仓库过大（上限 %d 个文件 / %d MB），暂不支持直接克隆", astraAgentProjectMaxFiles, astraAgentProjectMaxBytes>>20)
		}
		if branchOut, e := astraAgentRunGit(dir, 10*time.Second, "rev-parse", "--abbrev-ref", "HEAD"); e == nil && branchOut != "" && branchOut != "HEAD" {
			project.Branch = branchOut
		}
	} else {
		if astraAgentProjectGitExecutable() {
			initCmd := exec.Command("git", "init", "-q", "-b", "main", dir)
			initCmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1")
			if out, e := initCmd.CombinedOutput(); e != nil {
				// 兼容不支持 -b 参数的旧版本 git。
				fallback := exec.Command("git", "init", "-q", dir)
				if out2, e2 := fallback.CombinedOutput(); e2 != nil {
					cleanup()
					return "", "", fmt.Errorf("初始化 Git 仓库失败：%s", strings.TrimSpace(string(out)+string(out2)))
				}
			}
			project.Branch = "main"
		}
	}
	if astraAgentProjectGitExecutable() {
		_, _ = astraAgentRunGit(dir, 10*time.Second, "config", "user.name", "Astra Agent")
		_, _ = astraAgentRunGit(dir, 10*time.Second, "config", "user.email", "agent@astra.local")
		_, _ = astraAgentRunGit(dir, 10*time.Second, "config", "core.quotepath", "off")
	}
	if err := astraAgentChownTree(dir, uid, gid); err != nil {
		cleanup()
		return "", "", err
	}
	_ = os.Chmod(dir, 0o700)
	return name, dir, nil
}

func astraAgentNormalizeProjectMemory(raw string) (string, error) {
	m := strings.ReplaceAll(raw, "\r\n", "\n")
	m = strings.ReplaceAll(m, "\r", "\n")
	m = strings.TrimSpace(m)
	if strings.ContainsRune(m, '\x00') {
		return "", fmt.Errorf("项目记忆包含非法字符")
	}
	if utf8.RuneCountInString(m) > astraAgentProjectMaxMemory {
		return "", fmt.Errorf("项目记忆不能超过 %d 字", astraAgentProjectMaxMemory)
	}
	return m, nil
}

// astraAgentProjectMemoryPrompt 汇总项目长期记忆与最近完成任务摘要，跨任务注入系统提示。
func astraAgentProjectMemoryPrompt(userId, projectId int) string {
	if projectId <= 0 {
		return ""
	}
	p, _ := model.GetAstraAgentProjectById(projectId)
	if p == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n【项目持续记忆（跨任务）】\n")
	b.WriteString("当前项目：")
	b.WriteString(p.Name)
	if desc := strings.TrimSpace(p.Description); desc != "" {
		b.WriteString("\n项目说明：")
		b.WriteString(astraTruncate(desc, 1000))
	}
	if mem := strings.TrimSpace(p.Memory); mem != "" {
		b.WriteString("\n\n项目长期约定与笔记（用户维护，优先参考）：\n")
		b.WriteString(astraTruncate(mem, 4000))
	}
	b.WriteString("\n\n提示：如发现跨任务可复用的测试命令、代码约定、架构要点或坑点，请调用 remember_project 追加到项目记忆（单条最多 500 字，不要记录临时状态、密钥或敏感信息）。")
	if tasks, err := model.ListAstraAgentTasksByProjectAny(projectId, 30); err == nil {
		lines := make([]string, 0, 5)
		for _, t := range tasks {
			if t == nil || t.Status != "done" {
				continue
			}
			if len(lines) >= 5 {
				break
			}
			summary := strings.Join(strings.Fields(strings.TrimSpace(t.Result)), " ")
			summary = astraTruncate(summary, 280)
			if summary == "" {
				summary = "（无文字结果）"
			}
			ts := t.FinishedAt
			if ts <= 0 {
				ts = t.UpdatedAt
			}
			date := ""
			if ts > 0 {
				date = time.Unix(ts, 0).Format("2006-01-02 15:04")
			}
			title := strings.TrimSpace(t.Title)
			if title == "" {
				title = astraTruncate(strings.Join(strings.Fields(t.Prompt), " "), 60)
			}
			lines = append(lines, fmt.Sprintf("- %s %s：%s", date, title, summary))
		}
		if len(lines) > 0 {
			b.WriteString("\n\n最近已完成的任务（自动记忆，用于衔接上下文）：\n")
			b.WriteString(strings.Join(lines, "\n"))
		}
	}
	b.WriteString("\n\n请把以上内容当作项目背景参考：延续已确认的约定和已完成的工作，不要重复做已经完成的部分；如与用户当前要求或仓库内 AGENTS.md 冲突，以当前要求和 AGENTS.md 为准。开始前仍应先查看项目文件和 git log 确认现状。")
	return b.String()
}

func astraAgentProjectDTO(p *model.AstraAgentProject) gin.H {
	if p == nil {
		return nil
	}
	teamName := ""
	if p.TeamId > 0 {
		if t, _ := model.GetAstraAgentTeam(p.TeamId); t != nil {
			teamName = t.Name
		}
	}
	return gin.H{
		"id":              p.Id,
		"user_id":         p.UserId,
		"team_id":         p.TeamId,
		"team_name":       teamName,
		"name":            p.Name,
		"description":     p.Description,
		"memory":          p.Memory,
		"repo_url":        p.RepoUrl,
		"branch":          p.Branch,
		"task_count":      p.TaskCount,
		"last_task_at":    p.LastTaskAt,
		"created_at":      p.CreatedAt,
		"updated_at":      p.UpdatedAt,
		"workspace_alive": astraAgentProjectWorkspaceAlive(p),
	}
}

func astraAgentProjectDTOWithRole(p *model.AstraAgentProject, role string) gin.H {
	d := astraAgentProjectDTO(p)
	if d != nil {
		d["access_role"] = role
	}
	return d
}

// AstraAgentListProjects 列出用户可访问的持久化项目工作区（个人 + 所在团队）。
func AstraAgentListProjects(c *gin.Context) {
	userId := c.GetInt("id")
	list, roles, err := model.ListAstraAgentProjectsAccessible(userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取项目失败"})
		return
	}
	out := make([]gin.H, 0, len(list))
	for _, p := range list {
		p.TaskCount = model.CountAstraAgentTasksByProjectAny(p.Id)
		out = append(out, astraAgentProjectDTOWithRole(p, roles[p.Id]))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": out})
}

// AstraAgentCreateProject 创建持久化项目并按需克隆公开 Git 仓库；可指定归属团队。
func AstraAgentCreateProject(c *gin.Context) {
	userId := c.GetInt("id")
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		RepoUrl     string `json:"repo_url"`
		Branch      string `json:"branch"`
		TeamId      int    `json:"team_id"`
	}
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	if req.TeamId < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "团队参数无效"})
		return
	}
	teamRole := ""
	if req.TeamId > 0 {
		if t, _ := model.GetAstraAgentTeam(req.TeamId); t == nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "所选团队不存在"})
			return
		}
		teamRole = model.GetAstraAgentTeamRole(req.TeamId, userId)
		if model.AstraAgentTeamRoleRank(teamRole) < 2 {
			c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只读成员不能在团队中创建项目"})
			return
		}
	}
	name, err := astraAgentValidateProjectName(req.Name)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	desc := strings.TrimSpace(req.Description)
	if utf8.RuneCountInString(desc) > 2000 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "项目说明不能超过 2000 字"})
		return
	}
	repoURL, err := astraAgentValidateRepoURL(req.RepoUrl)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	branch, err := astraAgentValidateGitBranch(req.Branch)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	accessible, _, _ := model.ListAstraAgentProjectsAccessible(userId)
	personalCount := 0
	for _, ap := range accessible {
		if ap != nil && ap.TeamId == 0 && ap.UserId == userId {
			personalCount++
		}
	}
	maxProjects := model.AstraAgentUserMaxProjects(userId)
	if maxProjects >= 0 && req.TeamId == 0 && personalCount >= maxProjects {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": fmt.Sprintf("个人项目数量已达上限（%d 个），请先删除不用的项目", maxProjects)})
		return
	}
	if len(accessible) >= 50 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "可访问项目数量已达上限（50 个），请先删除不用的项目"})
		return
	}
	now := common.GetTimestamp()
	p := &model.AstraAgentProject{
		UserId: userId, TeamId: req.TeamId, Name: name, Description: desc, RepoUrl: repoURL, Branch: branch,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := model.CreateAstraAgentProject(p); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "创建项目失败"})
		return
	}
	wsName, _, err := astraAgentInitProjectWorkspace(p)
	if err != nil {
		_ = model.DeleteAstraAgentProjectById(p.Id)
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	if err := model.UpdateAstraAgentProjectById(p.Id, map[string]any{"workspace": wsName, "branch": p.Branch, "updated_at": common.GetTimestamp()}); err != nil {
		_ = model.DeleteAstraAgentProjectById(p.Id)
		if dir, ok := astraAgentProjectWorkspacePath(p.Id, wsName); ok {
			_ = os.RemoveAll(dir)
		}
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存项目失败"})
		return
	}
	p.Workspace = wsName
	p.UpdatedAt = common.GetTimestamp()
	p.TaskCount = 0
	if req.TeamId > 0 {
		astraAgentTeamAudit(c, req.TeamId, userId, "project.create", "project", p.Id, "创建团队项目："+name)
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraAgentProjectDTOWithRole(p, roleForOwnProject(req.TeamId, teamRole))})
}

func roleForOwnProject(teamId int, teamRole string) string {
	if teamId > 0 {
		return teamRole
	}
	return model.AstraTeamRoleOwner
}

// AstraAgentGetProject 返回单个项目详情（个人或所在团队）。
func AstraAgentGetProject(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	p, role := model.GetAstraAgentProjectAccess(id, userId)
	if p == nil || role == "" {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "项目不存在"})
		return
	}
	p.TaskCount = model.CountAstraAgentTasksByProjectAny(p.Id)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraAgentProjectDTOWithRole(p, role)})
}

// AstraAgentUpdateProjectMemory 更新项目长期记忆；团队成员（member 及以上）可编辑，viewer 只读。
func AstraAgentUpdateProjectMemory(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	p, role := model.GetAstraAgentProjectAccess(id, userId)
	if p == nil || role == "" {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "项目不存在"})
		return
	}
	if model.AstraAgentTeamRoleRank(role) < 2 {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只读成员不能编辑项目记忆"})
		return
	}
	var req struct {
		Memory string `json:"memory"`
	}
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	mem, err := astraAgentNormalizeProjectMemory(req.Memory)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	now := common.GetTimestamp()
	if err := model.UpdateAstraAgentProjectById(p.Id, map[string]any{"memory": mem, "updated_at": now}); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存项目记忆失败"})
		return
	}
	p.Memory = mem
	p.UpdatedAt = now
	p.TaskCount = model.CountAstraAgentTasksByProjectAny(p.Id)
	if p.TeamId > 0 {
		astraAgentTeamAudit(c, p.TeamId, userId, "project.memory_update", "project", p.Id, "更新项目记忆："+p.Name)
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraAgentProjectDTOWithRole(p, role)})
}

// AstraAgentProjectTasks 列出项目下的历史任务（团队项目对所有成员可见）。
func AstraAgentProjectTasks(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	p, role := model.GetAstraAgentProjectAccess(id, userId)
	if p == nil || role == "" {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "项目不存在"})
		return
	}
	tasks, err := model.ListAstraAgentTasksByProjectAny(p.Id, 60)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取项目任务失败"})
		return
	}
	p.TaskCount = int64(len(tasks))
	out := make([]gin.H, 0, len(tasks))
	for _, t := range tasks {
		out = append(out, astraTaskDTO(t, false))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"project": astraAgentProjectDTOWithRole(p, role), "tasks": out}})
}

// AstraAgentDeleteProject 删除项目工作区；团队项目仅 owner/admin 可删，有活跃任务时拒绝。
func AstraAgentDeleteProject(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	p, role := model.GetAstraAgentProjectAccess(id, userId)
	if p == nil || role == "" {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "项目不存在"})
		return
	}
	if p.TeamId > 0 && model.AstraAgentTeamRoleRank(role) < 3 {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只有团队所有者或管理员可以删除团队项目"})
		return
	}
	if n, _ := model.CountActiveAstraAgentTasksByProjectAny(p.Id); n > 0 {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "该项目还有排队或运行中的任务，请先停止后再删除"})
		return
	}
	if p.TeamId > 0 {
		astraAgentTeamAudit(c, p.TeamId, userId, "project.delete", "project", p.Id, "删除团队项目："+p.Name)
	}
	astraAgentRemoveProjectWorktrees(p)
	if dir, ok := astraAgentProjectWorkspacePath(p.Id, p.Workspace); ok {
		if fi, err := os.Lstat(dir); err == nil && fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 {
			_ = os.RemoveAll(dir)
		}
	}
	_ = model.ClearProjectFromAstraAgentTasksAny(p.Id)
	if err := model.DeleteAstraAgentProjectAutomationCascade(p.Id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "清理项目自动化配置失败"})
		return
	}
	if err := model.DeleteAstraAgentProjectById(p.Id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "删除项目失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"deleted": true}})
}

// astraAgentProjectGitPrompt 把项目工作区的 Git 状态注入系统提示，让新任务先了解已有工程再动手。
func astraAgentProjectGitPrompt(workDir string) string {
	if strings.TrimSpace(workDir) == "" {
		return ""
	}
	gitDir := filepath.Join(workDir, ".git")
	if fi, err := os.Lstat(gitDir); err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return ""
	}
	status, _ := astraAgentRunGit(workDir, 8*time.Second, "status", "--short", "--branch")
	log, _ := astraAgentRunGit(workDir, 8*time.Second, "log", "-n", "5", "--oneline", "--decorate")
	status = astraTruncate(strings.TrimSpace(status), 1200)
	log = astraTruncate(strings.TrimSpace(log), 800)
	var b strings.Builder
	b.WriteString("\n\n【持久化项目工作区（跨任务复用）】\n")
	b.WriteString("当前工作区是用户保存的项目工程，不是一次性临时目录：这里的文件和 Git 历史会在后续任务继续复用。\n")
	b.WriteString("开始修改前先用 list_files / read_file / search_files 或 run_command 查看现有目录、git status、git log，尽量在已有代码上做增量修改，不要无故覆盖或删除用户已有文件。\n")
	if status != "" {
		b.WriteString("当前 Git 状态：\n```\n")
		b.WriteString(status)
		b.WriteString("\n```\n")
	}
	if log != "" {
		b.WriteString("最近提交：\n```\n")
		b.WriteString(log)
		b.WriteString("\n```\n")
	}
	b.WriteString("完成后建议运行 git diff 自查改动，并在答复中说明改了什么文件。\n")
	return b.String()
}
