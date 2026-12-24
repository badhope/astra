package controller

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

type xjAgentPRCreateReq struct {
	Title      string `json:"title"`
	Body       string `json:"body"`
	BaseBranch string `json:"base_branch"`
	Draft      bool   `json:"draft"`
	HookId     int    `json:"hook_id"`
}

type xjAgentPRCreated struct {
	Provider   string
	URL        string
	Number     int
	State      string
	Title      string
	HeadBranch string
	BaseBranch string
}

type xjAgentPRHTTPError struct {
	Status  int
	Message string
}

func (e *xjAgentPRHTTPError) Error() string { return e.Message }

func xjAgentPRProviderSupported(provider string) bool {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "github", "gitlab", "gitee":
		return true
	default:
		return false
	}
}

func xjAgentPRProviderBase(h *model.XjAgentGitHook) string {
	if h == nil {
		return ""
	}
	if base := strings.TrimRight(strings.TrimSpace(h.APIBase), "/"); base != "" {
		return base
	}
	switch strings.ToLower(strings.TrimSpace(h.Provider)) {
	case "github":
		return "https://api.github.com"
	case "gitlab":
		return "https://gitlab.com"
	case "gitee":
		return "https://gitee.com/api/v5"
	default:
		return ""
	}
}

func xjAgentPRHookReady(h *model.XjAgentGitHook) bool {
	if h == nil || !h.Enabled || !xjAgentPRProviderSupported(h.Provider) {
		return false
	}
	if strings.TrimSpace(h.Repo) == "" {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(h.Provider)) {
	case "github":
		return strings.TrimSpace(h.AccessToken) != "" || xjAgentGitHubAppConfigured(h)
	default:
		return strings.TrimSpace(h.AccessToken) != ""
	}
}

func xjAgentPRResolveRemoteURL(project *model.XjAgentProject, h *model.XjAgentGitHook) (string, error) {
	if project == nil || h == nil {
		return "", errors.New("缺少项目或仓库配置")
	}
	apiBase := xjAgentPRProviderBase(h)
	raw := strings.TrimSpace(project.RepoUrl)
	if raw == "" {
		repo := strings.Trim(strings.TrimSpace(h.Repo), "/")
		if repo == "" {
			return "", errors.New("项目未设置仓库地址，且仓库自动化未填写 owner/repo")
		}
		switch strings.ToLower(strings.TrimSpace(h.Provider)) {
		case "github":
			raw = "https://github.com/" + repo + ".git"
		case "gitlab":
			base := strings.TrimSuffix(strings.TrimRight(apiBase, "/"), "/api/v4")
			apiU, err := url.Parse(base)
			if err != nil || apiU.Host == "" {
				return "", errors.New("GitLab API 地址无效，无法推导仓库地址")
			}
			raw = strings.TrimRight(base, "/") + "/" + repo + ".git"
		case "gitee":
			raw = "https://gitee.com/" + repo + ".git"
		default:
			return "", errors.New("该 Git 平台暂不支持自动推送分支")
		}
	}
	return xjAgentP13ValidateCloneURL(raw, apiBase)
}

func xjAgentPRDefaultTitle(task *model.XjAgentTask) string {
	if task == nil {
		return "Astra Agent 变更"
	}
	title := strings.TrimSpace(task.Title)
	if title == "" {
		for _, line := range strings.Split(task.Prompt, "\n") {
			if s := strings.TrimSpace(line); s != "" {
				title = s
				break
			}
		}
	}
	if title == "" {
		title = fmt.Sprintf("Astra Agent 任务 #%d", task.Id)
	}
	return xjAgentTruncateRunes(title, 200)
}

func xjAgentPRDefaultBody(task *model.XjAgentTask, project *model.XjAgentProject, head, base string) string {
	if task == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Astra Agent 任务\n\n")
	b.WriteString(fmt.Sprintf("- 任务：#%d %s\n", task.Id, xjAgentPRDefaultTitle(task)))
	if project != nil && strings.TrimSpace(project.Name) != "" {
		b.WriteString(fmt.Sprintf("- 项目：%s\n", strings.TrimSpace(project.Name)))
	}
	b.WriteString(fmt.Sprintf("- 分支：`%s` → `%s`\n", head, base))
	if g := strings.TrimSpace(task.Goal); g != "" {
		b.WriteString(fmt.Sprintf("- 目标：%s\n", xjAgentTruncateRunes(g, 500)))
	}
	if a := strings.TrimSpace(task.AcceptanceCriteria); a != "" {
		b.WriteString(fmt.Sprintf("- 验收标准：%s\n", xjAgentTruncateRunes(a, 700)))
	}
	if status := strings.TrimSpace(task.GoalStatus); status != "" {
		label := status
		if status == "passed" {
			label = "已通过"
		} else if status == "failed" {
			label = "未通过"
		}
		b.WriteString(fmt.Sprintf("- 验收状态：%s\n", label))
	}
	if res := strings.TrimSpace(task.Result); res != "" {
		b.WriteString("\n### 结果摘要\n\n")
		b.WriteString(xjAgentTruncateRunes(res, 1500))
		b.WriteString("\n")
	}
	b.WriteString("\n---\n由 Astra 分支任务自动创建。")
	return b.String()
}

func xjAgentPRPostJSON(client *http.Client, endpoint string, headers map[string]string, payload any) (map[string]any, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "astra-agent-pr")
	for k, v := range headers {
		if strings.TrimSpace(v) != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求远端失败：%w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var parsed map[string]any
	_ = json.Unmarshal(body, &parsed)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := ""
		if parsed != nil {
			for _, k := range []string{"message", "error", "errors", "error_description"} {
				if v, ok := parsed[k]; ok {
					if s := strings.TrimSpace(fmt.Sprint(v)); s != "" && s != "<nil>" {
						msg = s
						break
					}
				}
			}
		}
		if msg == "" {
			msg = xjAgentTruncateRunes(strings.TrimSpace(string(body)), 300)
		}
		status := resp.StatusCode
		if status >= 500 {
			status = http.StatusBadGateway
		}
		return nil, &xjAgentPRHTTPError{Status: status, Message: fmt.Sprintf("远端返回 HTTP %d：%s", resp.StatusCode, xjAgentTruncateRunes(msg, 300))}
	}
	if parsed == nil {
		return nil, errors.New("远端返回的 PR/MR 信息不是合法 JSON")
	}
	return parsed, nil
}

func xjAgentPRString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s := strings.TrimSpace(fmt.Sprint(v)); s != "" && s != "<nil>" {
				return s
			}
		}
	}
	return ""
}

func xjAgentPRInt(m map[string]any, keys ...string) int {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			switch n := v.(type) {
			case float64:
				return int(n)
			case int:
				return n
			case int64:
				return int(n)
			case json.Number:
				if i, err := n.Int64(); err == nil {
					return int(i)
				}
			case string:
				if i, err := strconv.Atoi(strings.TrimSpace(n)); err == nil {
					return i
				}
			}
		}
	}
	return 0
}

func xjAgentPRCreateRemote(h *model.XjAgentGitHook, token, head, base, title, body string, draft bool) (*xjAgentPRCreated, error) {
	if h == nil {
		return nil, errors.New("缺少仓库自动化配置")
	}
	provider := strings.ToLower(strings.TrimSpace(h.Provider))
	baseURL := xjAgentPRProviderBase(h)
	repo := strings.Trim(strings.TrimSpace(h.Repo), "/")
	if baseURL == "" || repo == "" {
		return nil, errors.New("仓库自动化未配置 API 地址或 owner/repo")
	}
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("仓库自动化未配置访问令牌")
	}
	client := &http.Client{Timeout: 30 * time.Second}
	switch provider {
	case "github":
		endpoint := fmt.Sprintf("%s/repos/%s/pulls", strings.TrimRight(baseURL, "/"), repo)
		headers := map[string]string{
			"Authorization":        "Bearer " + token,
			"Accept":               "application/vnd.github+json",
			"X-GitHub-Api-Version": "2022-11-28",
		}
		parsed, err := xjAgentPRPostJSON(client, endpoint, headers, map[string]any{
			"title": title, "head": head, "base": base, "body": body, "draft": draft,
		})
		if err != nil {
			return nil, err
		}
		u := xjAgentPRString(parsed, "html_url", "url")
		if u == "" {
			return nil, errors.New("GitHub 未返回 PR 链接")
		}
		state := strings.ToLower(xjAgentPRString(parsed, "state"))
		if state == "" {
			state = "open"
		}
		return &xjAgentPRCreated{Provider: provider, URL: u, Number: xjAgentPRInt(parsed, "number"), State: state, Title: title, HeadBranch: head, BaseBranch: base}, nil
	case "gitlab":
		endpoint := fmt.Sprintf("%s/api/v4/projects/%s/merge_requests", strings.TrimRight(baseURL, "/"), url.PathEscape(repo))
		parsed, err := xjAgentPRPostJSON(client, endpoint, map[string]string{"PRIVATE-TOKEN": token}, map[string]any{
			"source_branch": head, "target_branch": base, "title": title, "description": body,
		})
		if err != nil {
			return nil, err
		}
		u := xjAgentPRString(parsed, "web_url", "html_url")
		if u == "" {
			return nil, errors.New("GitLab 未返回 MR 链接")
		}
		state := strings.ToLower(xjAgentPRString(parsed, "state"))
		if state == "" {
			state = "opened"
		}
		if state == "opened" {
			state = "open"
		}
		return &xjAgentPRCreated{Provider: provider, URL: u, Number: xjAgentPRInt(parsed, "iid", "id"), State: state, Title: title, HeadBranch: head, BaseBranch: base}, nil
	case "gitee":
		endpoint := fmt.Sprintf("%s/repos/%s/pulls", strings.TrimRight(baseURL, "/"), repo)
		parsed, err := xjAgentPRPostJSON(client, endpoint, nil, map[string]any{
			"access_token": token, "title": title, "head": head, "base": base, "body": body,
		})
		if err != nil {
			return nil, err
		}
		u := xjAgentPRString(parsed, "html_url", "url")
		if u == "" {
			return nil, errors.New("Gitee 未返回 PR 链接")
		}
		state := strings.ToLower(xjAgentPRString(parsed, "state"))
		if state == "" || state == "opened" {
			state = "open"
		}
		return &xjAgentPRCreated{Provider: provider, URL: u, Number: xjAgentPRInt(parsed, "number", "id"), State: state, Title: title, HeadBranch: head, BaseBranch: base}, nil
	default:
		return nil, fmt.Errorf("%s 暂不支持自动创建 PR/MR", h.Provider)
	}
}

func xjAgentPRPickHook(project *model.XjAgentProject, hookId int) (*model.XjAgentGitHook, error) {
	hooks, err := model.ListXjAgentGitHooksByProject(project.Id)
	if err != nil {
		return nil, err
	}
	if hookId > 0 {
		for _, h := range hooks {
			if h != nil && h.Id == hookId {
				if !xjAgentPRHookReady(h) {
					return nil, errors.New("所选仓库自动化未启用、平台不支持或未配置访问令牌")
				}
				return h, nil
			}
		}
		return nil, errors.New("所选仓库自动化不属于当前项目")
	}
	for _, h := range hooks {
		if xjAgentPRHookReady(h) {
			return h, nil
		}
	}
	return nil, errors.New("项目未配置可用的 GitHub / GitLab / Gitee 仓库自动化（需要启用并配置访问令牌）")
}

// XjAgentCreateTaskPR 将已完成任务的分支推送到远端仓库，并创建 PR/MR。
func XjAgentCreateTaskPR(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	task, err := model.GetXjAgentTask(id, userId)
	if err != nil || task == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	if task.ProjectId <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "该任务没有关联项目工作区，无法创建 PR/MR"})
		return
	}
	project, role := model.GetXjAgentProjectAccess(task.ProjectId, userId)
	if project == nil || role == "" {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "项目不存在或无权访问"})
		return
	}
	if model.XjAgentTeamRoleRank(role) < 2 {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只读成员不能创建 PR/MR"})
		return
	}
	var req xjAgentPRCreateReq
	if raw, rerr := io.ReadAll(io.LimitReader(c.Request.Body, 64*1024)); rerr == nil && len(bytes.TrimSpace(raw)) > 0 {
		if jerr := json.Unmarshal(raw, &req); jerr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求体不是合法 JSON"})
			return
		}
	}
	if task.Status != "done" {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "只有已完成的任务才能创建 PR/MR"})
		return
	}
	def := xjAgentProjectDefaultBranch(project)
	head := xjAgentTaskEffectiveBranch(task, project)
	if strings.TrimSpace(task.Branch) == "" || head == def {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "该任务没有独立分支，无法创建 PR/MR"})
		return
	}
	if task.MergeStatus == "merged" {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "该任务分支已经合并，无需创建 PR/MR"})
		return
	}
	if task.MergeStatus == "discarded" {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "该任务分支已放弃，无法创建 PR/MR"})
		return
	}
	if strings.TrimSpace(task.PRUrl) != "" {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "该任务已经创建过 PR/MR：" + task.PRUrl, "data": gin.H{"pr_url": task.PRUrl, "pr_number": task.PRNumber, "task": xjTaskDTO(task, false)}})
		return
	}
	base := strings.TrimSpace(req.BaseBranch)
	if base == "" {
		base = strings.TrimSpace(task.BaseBranch)
	}
	if base == "" {
		base = def
	}
	cleanBase, berr := xjAgentValidateGitBranch(base)
	if berr != nil || cleanBase == "" || cleanBase == head {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "目标分支不合法"})
		return
	}
	base = cleanBase
	hook, herr := xjAgentPRPickHook(project, req.HookId)
	if herr != nil {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": herr.Error()})
		return
	}
	remoteURL, uerr := xjAgentPRResolveRemoteURL(project, hook)
	if uerr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": uerr.Error()})
		return
	}
	token := strings.TrimSpace(hook.AccessToken)
	if strings.EqualFold(hook.Provider, "github") {
		if tok, terr := xjAgentGitHubAuthToken(hook); terr == nil {
			token = tok
		}
	}
	if token == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "仓库自动化未配置访问令牌"})
		return
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = xjAgentPRDefaultTitle(task)
	}
	title = xjAgentTruncateRunes(title, 200)
	body := strings.TrimSpace(req.Body)
	if body == "" {
		body = xjAgentPRDefaultBody(task, project, head, base)
	}
	body = xjAgentTruncateRunes(body, 12000)

	wtDir, ok := xjAgentTaskWorktreePath(task, project)
	if !ok {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务工作树路径无效"})
		return
	}

	xjAgentProjectBranchOpsMu.Lock()
	fresh, _ := model.GetXjAgentTaskById(task.Id)
	if fresh == nil {
		xjAgentProjectBranchOpsMu.Unlock()
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "任务不存在"})
		return
	}
	if strings.TrimSpace(fresh.PRUrl) != "" {
		xjAgentProjectBranchOpsMu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "该任务已经创建过 PR/MR：" + fresh.PRUrl, "data": gin.H{"pr_url": fresh.PRUrl, "pr_number": fresh.PRNumber, "task": xjTaskDTO(fresh, false)}})
		return
	}
	if busy := xjAgentFindActiveTaskOnBranch(project, head, 0); busy != nil {
		xjAgentProjectBranchOpsMu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": fmt.Sprintf("分支 %s 有进行中的任务（任务 #%d），请等待完成后再创建 PR/MR", head, busy.Id)})
		return
	}
	if fi, lerr := os.Lstat(wtDir); lerr != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		xjAgentProjectBranchOpsMu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务分支工作树已不存在（可能已合并、放弃或清理），无法创建 PR/MR"})
		return
	}
	curBranch, gerr := xjAgentRunGitSandbox(wtDir, 8*time.Second, "symbolic-ref", "--short", "HEAD")
	if gerr != nil || strings.TrimSpace(curBranch) != head {
		xjAgentProjectBranchOpsMu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "任务工作树当前分支与记录不一致，已中止创建 PR/MR"})
		return
	}
	if dirty := xjAgentGitDirtyCount(wtDir); dirty > 0 {
		xjAgentProjectBranchOpsMu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": fmt.Sprintf("任务分支还有 %d 个未提交文件，请先完成任务或提交改动", dirty)})
		return
	}
	ahead, _ := xjAgentGitAheadBehind(wtDir, base, head)
	if ahead <= 0 {
		xjAgentProjectBranchOpsMu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": fmt.Sprintf("分支 %s 相对 %s 没有新提交，无法创建 PR/MR", head, base)})
		return
	}
	commit, cerr := xjAgentRunGitSandbox(wtDir, 10*time.Second, "rev-parse", "HEAD")
	commit = strings.TrimSpace(commit)
	if cerr != nil || commit == "" {
		xjAgentProjectBranchOpsMu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "读取任务分支提交失败"})
		return
	}
	authURL := xjAgentP13AuthGitURL(remoteURL, hook.Provider, token)
	refspec := "HEAD:refs/heads/" + head
	pushOut, pushErr := xjAgentRunGitSandbox(wtDir, 120*time.Second, "push", authURL, refspec)
	if pushErr != nil {
		msg := xjAgentP13SanitizeGit(pushOut, token)
		if msg == "" {
			msg = xjAgentP13SanitizeGit(pushErr.Error(), token)
		}
		xjAgentProjectBranchOpsMu.Unlock()
		status := http.StatusBadGateway
		lower := strings.ToLower(msg)
		if strings.Contains(lower, "rejected") || strings.Contains(lower, "non-fast-forward") || strings.Contains(lower, "fetch first") || strings.Contains(lower, "protected branch") {
			status = http.StatusConflict
		}
		c.JSON(status, gin.H{"success": false, "message": "推送任务分支失败：" + msg})
		return
	}
	created, perr := xjAgentPRCreateRemote(hook, token, head, base, title, body, req.Draft)
	if perr != nil {
		xjAgentProjectBranchOpsMu.Unlock()
		status := http.StatusBadGateway
		var he *xjAgentPRHTTPError
		if errors.As(perr, &he) && (he.Status == http.StatusConflict || he.Status == http.StatusUnprocessableEntity) {
			status = http.StatusConflict
		}
		c.JSON(status, gin.H{"success": false, "message": "任务分支已推送，但创建 PR/MR 失败：" + xjAgentTruncateRunes(perr.Error(), 400), "data": gin.H{"branch": head, "commit": commit, "pushed": true}})
		return
	}
	now := common.GetTimestamp()
	state := created.State
	if state == "" {
		state = "open"
	}
	_ = model.UpdateXjAgentTask(fresh.Id, map[string]any{
		"pr_url": created.URL, "pr_number": created.Number, "pr_provider": created.Provider,
		"pr_state": state, "pr_base_branch": base, "pr_commit": commit, "pr_created_at": now, "updated_at": now,
	})
	xjAgentProjectBranchOpsMu.Unlock()
	refreshed, _ := model.GetXjAgentTaskById(fresh.Id)
	if refreshed == nil {
		refreshed = fresh
	}
	xjAgentTeamAudit(c, project.TeamId, userId, "task.create_pr", "task", fresh.Id, fmt.Sprintf("从分支 %s 创建 %s #%d → %s", head, strings.ToUpper(hook.Provider), created.Number, base))
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"task": xjTaskDTO(refreshed, false), "pr_url": created.URL, "pr_number": created.Number,
		"pr_provider": created.Provider, "pr_state": state, "pr_base_branch": base,
		"pr_commit": commit, "branch": head, "provider": hook.Provider,
	}, "message": fmt.Sprintf("已创建 %s：%s", map[string]string{"github": "PR", "gitlab": "MR", "gitee": "PR"}[strings.ToLower(hook.Provider)], created.URL)})
}
