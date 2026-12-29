package controller

import (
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

// P13：GitLab 行级 discussions、远端 PR/MR 修复分支拉取与推送回评、队列可观测性。

func astraAgentReviewPostGitLab(h *model.AstraAgentGitHook, review *model.AstraAgentReview, findings []astraAgentReviewFinding, body string) error {
	base := astraAgentReviewProviderBase(h)
	repo := strings.Trim(strings.TrimSpace(h.Repo), "/")
	if base == "" || repo == "" {
		return errors.New("仓库或 API 地址为空")
	}
	headers := map[string]string{"PRIVATE-TOKEN": h.AccessToken}
	noteEndpoint := fmt.Sprintf("%s/api/v4/projects/%s/merge_requests/%d/notes", base, url.PathEscape(repo), review.Number)
	if err := astraAgentReviewPostJSON(http.MethodPost, noteEndpoint, headers, map[string]any{"body": astraAgentTruncateRunes(body, 60000)}); err != nil {
		return fmt.Errorf("发布 GitLab 汇总评论失败：%v", err)
	}
	inline := make([]astraAgentReviewFinding, 0)
	for _, f := range findings {
		if f.Inline && strings.TrimSpace(f.Path) != "" && f.Line > 0 {
			inline = append(inline, f)
		}
	}
	if len(inline) == 0 {
		return nil
	}
	versionsURL := fmt.Sprintf("%s/api/v4/projects/%s/merge_requests/%d/versions", base, url.PathEscape(repo), review.Number)
	req, err := http.NewRequest(http.MethodGet, versionsURL, nil)
	if err != nil {
		return fmt.Errorf("汇总评论已发布；读取 MR versions 失败：%v", err)
	}
	req.Header.Set("PRIVATE-TOKEN", h.AccessToken)
	req.Header.Set("User-Agent", "astra-agent-review")
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return fmt.Errorf("汇总评论已发布；读取 MR versions 失败：%v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("汇总评论已发布；读取 MR versions 失败：HTTP %d %s", resp.StatusCode, astraAgentTruncateRunes(strings.TrimSpace(string(raw)), 160))
	}
	var versions []struct {
		BaseSha  string `json:"base_sha"`
		HeadSha  string `json:"head_sha"`
		StartSha string `json:"start_sha"`
	}
	if err := json.Unmarshal(raw, &versions); err != nil || len(versions) == 0 {
		return errors.New("汇总评论已发布；MR 未返回可用 versions 信息，无法发布行级讨论")
	}
	var baseSha, headSha, startSha string
	for _, v := range versions {
		if strings.TrimSpace(v.BaseSha) != "" && strings.TrimSpace(v.HeadSha) != "" && strings.TrimSpace(v.StartSha) != "" {
			baseSha, headSha, startSha = v.BaseSha, v.HeadSha, v.StartSha
			break
		}
	}
	if baseSha == "" {
		return errors.New("汇总评论已发布；MR versions 缺少 base/head/start SHA，无法发布行级讨论")
	}
	discURL := fmt.Sprintf("%s/api/v4/projects/%s/merge_requests/%d/discussions", base, url.PathEscape(repo), review.Number)
	failures := make([]string, 0)
	for _, f := range inline {
		text := fmt.Sprintf("**[%s] %s**\n\n%s", strings.ToUpper(astraAgentReviewNormalizeSeverity(f.Severity)), f.Title, f.Body)
		if f.Rule != "" {
			text += "\n\n规则：" + f.Rule
		}
		payload := map[string]any{
			"body": astraAgentTruncateRunes(text, 2500),
			"position": map[string]any{
				"position_type": "text", "base_sha": baseSha, "head_sha": headSha, "start_sha": startSha,
				"new_path": astraAgentReviewNormalizeFindingPath(f.Path), "new_line": f.Line,
			},
		}
		if err := astraAgentReviewPostJSON(http.MethodPost, discURL, headers, payload); err != nil {
			failures = append(failures, fmt.Sprintf("%s:%d %v", f.Path, f.Line, err))
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("汇总评论已发布，但有 %d 条 GitLab 行级讨论发布失败：%s", len(failures), astraAgentTruncateRunes(strings.Join(failures, "；"), 320))
	}
	return nil
}

type astraAgentP13RemotePR struct {
	CloneURL string
	HeadRef  string
	HeadSHA  string
	FetchRef string
}

func astraAgentP13IsLoopback(host string) bool {
	h := strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

func astraAgentP13ValidateCloneURL(raw, apiBase string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", errors.New("远端仓库地址无效")
	}
	if u.User != nil {
		return "", errors.New("远端仓库地址不能包含账号密码")
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
	case "http":
		apiU, _ := url.Parse(apiBase)
		if !astraAgentP13IsLoopback(u.Hostname()) || apiU == nil || !astraAgentP13IsLoopback(apiU.Hostname()) {
			return "", errors.New("仅允许 HTTPS 远端仓库地址（本机回环测试地址除外）")
		}
	default:
		return "", errors.New("远端仓库地址仅支持 HTTPS")
	}
	return u.String(), nil
}

func astraAgentP13AuthGitURL(cloneURL, provider, token string) string {
	u, err := url.Parse(cloneURL)
	if err != nil || strings.TrimSpace(token) == "" {
		return cloneURL
	}
	user := "oauth2"
	if provider == "github" {
		user = "x-access-token"
	}
	u.User = url.UserPassword(user, token)
	return u.String()
}

func astraAgentP13SanitizeGit(out, token string) string {
	s := out
	if token != "" {
		s = strings.ReplaceAll(s, token, "***")
		s = strings.ReplaceAll(s, url.QueryEscape(token), "***")
	}
	return astraAgentTruncateRunes(strings.TrimSpace(s), 360)
}

func astraAgentP13FetchPRSource(h *model.AstraAgentGitHook, number int) (*astraAgentP13RemotePR, error) {
	if h == nil || number <= 0 {
		return nil, errors.New("缺少 PR/MR 编号")
	}
	base := astraAgentReviewProviderBase(h)
	repo := strings.Trim(strings.TrimSpace(h.Repo), "/")
	if base == "" || repo == "" {
		return nil, errors.New("仓库或 API 地址为空")
	}
	client := &http.Client{Timeout: 30 * time.Second}
	switch h.Provider {
	case "github":
		endpoint := fmt.Sprintf("%s/repos/%s/pulls/%d", base, repo, number)
		req, err := http.NewRequest(http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "astra-agent-review")
		if token := astraAgentGitHubOptionalBearer(h); token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("读取 GitHub PR 源分支信息失败：HTTP %d %s", resp.StatusCode, astraAgentTruncateRunes(strings.TrimSpace(string(raw)), 160))
		}
		var payload struct {
			Head struct {
				Ref  string `json:"ref"`
				SHA  string `json:"sha"`
				Repo struct {
					CloneURL string `json:"clone_url"`
				} `json:"repo"`
			} `json:"head"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, fmt.Errorf("解析 GitHub PR 信息失败：%v", err)
		}
		if payload.Head.Ref == "" || payload.Head.Repo.CloneURL == "" {
			return nil, errors.New("GitHub PR 缺少源分支或源仓库地址")
		}
		return &astraAgentP13RemotePR{CloneURL: payload.Head.Repo.CloneURL, HeadRef: payload.Head.Ref, HeadSHA: strings.TrimSpace(payload.Head.SHA), FetchRef: fmt.Sprintf("refs/pull/%d/head", number)}, nil
	case "gitlab":
		endpoint := fmt.Sprintf("%s/api/v4/projects/%s/merge_requests/%d", base, url.PathEscape(repo), number)
		req, err := http.NewRequest(http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("PRIVATE-TOKEN", h.AccessToken)
		req.Header.Set("User-Agent", "astra-agent-review")
		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("读取 GitLab MR 源分支信息失败：HTTP %d %s", resp.StatusCode, astraAgentTruncateRunes(strings.TrimSpace(string(raw)), 160))
		}
		var payload struct {
			SourceBranch    string `json:"source_branch"`
			SHA             string `json:"sha"`
			SourceProjectId int    `json:"source_project_id"`
			WebURL          string `json:"web_url"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, fmt.Errorf("解析 GitLab MR 信息失败：%v", err)
		}
		if payload.SourceBranch == "" {
			return nil, errors.New("GitLab MR 缺少源分支")
		}
		cloneURL := ""
		projEndpoints := []string{fmt.Sprintf("%s/api/v4/projects/%s", base, url.PathEscape(repo))}
		if payload.SourceProjectId > 0 {
			projEndpoints = append([]string{fmt.Sprintf("%s/api/v4/projects/%d", base, payload.SourceProjectId)}, projEndpoints...)
		}
		for _, ep := range projEndpoints {
			pr, e := http.NewRequest(http.MethodGet, ep, nil)
			if e != nil {
				continue
			}
			pr.Header.Set("PRIVATE-TOKEN", h.AccessToken)
			pr.Header.Set("User-Agent", "astra-agent-review")
			r2, e := client.Do(pr)
			if e != nil {
				continue
			}
			b2, _ := io.ReadAll(io.LimitReader(r2.Body, 1<<20))
			r2.Body.Close()
			if r2.StatusCode >= 200 && r2.StatusCode < 300 {
				var pj struct {
					HttpURLToRepo string `json:"http_url_to_repo"`
					WebURL        string `json:"web_url"`
				}
				if json.Unmarshal(b2, &pj) == nil {
					cloneURL = strings.TrimSpace(pj.HttpURLToRepo)
					if cloneURL == "" && pj.WebURL != "" {
						cloneURL = strings.TrimRight(pj.WebURL, "/") + ".git"
					}
					if cloneURL != "" {
						break
					}
				}
			}
		}
		if cloneURL == "" && payload.WebURL != "" {
			cloneURL = strings.TrimRight(payload.WebURL, "/") + ".git"
		}
		if cloneURL == "" {
			return nil, errors.New("GitLab MR 缺少可用的仓库 Clone 地址")
		}
		return &astraAgentP13RemotePR{CloneURL: cloneURL, HeadRef: payload.SourceBranch, HeadSHA: strings.TrimSpace(payload.SHA), FetchRef: fmt.Sprintf("refs/merge-requests/%d/head", number)}, nil
	default:
		return nil, fmt.Errorf("%s 不支持拉取 PR/MR 源分支", h.Provider)
	}
}

func astraAgentP13FetchRemoteStartRef(projectDir string, pr *astraAgentP13RemotePR, provider, token, dstRef string) error {
	if pr == nil || pr.CloneURL == "" || pr.FetchRef == "" {
		return errors.New("远端 PR/MR 信息不完整")
	}
	if _, err := astraAgentRunGitSandbox(projectDir, 10*time.Second, "rev-parse", "--git-dir"); err != nil {
		return errors.New("项目不是 Git 仓库，无法拉取远端分支")
	}
	authURL := astraAgentP13AuthGitURL(pr.CloneURL, provider, token)
	out, err := astraAgentRunGitSandbox(projectDir, 120*time.Second, "fetch", "--no-tags", authURL, pr.FetchRef+":"+dstRef)
	if err != nil {
		return fmt.Errorf("拉取 PR/MR 源分支失败：%s", astraAgentP13SanitizeGit(out, token))
	}
	shaOut, err := astraAgentRunGitSandbox(projectDir, 10*time.Second, "rev-parse", "--verify", dstRef+"^{commit}")
	if err != nil || strings.TrimSpace(shaOut) == "" {
		return errors.New("拉取 PR/MR 源分支后未能解析提交")
	}
	if pr.HeadSHA != "" && !strings.EqualFold(strings.TrimSpace(shaOut), strings.TrimSpace(pr.HeadSHA)) {
		return fmt.Errorf("拉取到的 PR/MR 提交 %s 与远端源提交 %s 不一致", astraAgentTruncateRunes(strings.TrimSpace(shaOut), 12), astraAgentTruncateRunes(pr.HeadSHA, 12))
	}
	return nil
}

func astraAgentP13PostFixComment(h *model.AstraAgentGitHook, review *model.AstraAgentReview, branch, commit string) error {
	base := astraAgentReviewProviderBase(h)
	repo := strings.Trim(strings.TrimSpace(h.Repo), "/")
	if base == "" || repo == "" {
		return errors.New("仓库或 API 地址为空")
	}
	short := commit
	if len(short) > 12 {
		short = short[:12]
	}
	body := fmt.Sprintf("### Astra Agent 修复分支已推送\n\n- 原审查记录：#%d\n- 修复分支：`%s`\n- 已推送提交：`%s` → `%s`\n\n请查看最新提交并重新触发审查/合并；如需调整可在审查面板再次创建修复任务。", review.Id, branch, short, review.FixRemoteRef)
	switch h.Provider {
	case "github":
		endpoint := fmt.Sprintf("%s/repos/%s/issues/%d/comments", base, repo, review.Number)
		headers := map[string]string{"Authorization": "Bearer " + h.AccessToken, "Accept": "application/vnd.github+json", "X-GitHub-Api-Version": "2022-11-28"}
		return astraAgentReviewPostJSON(http.MethodPost, endpoint, headers, map[string]any{"body": body})
	case "gitlab":
		endpoint := fmt.Sprintf("%s/api/v4/projects/%s/merge_requests/%d/notes", base, url.PathEscape(repo), review.Number)
		return astraAgentReviewPostJSON(http.MethodPost, endpoint, map[string]string{"PRIVATE-TOKEN": h.AccessToken}, map[string]any{"body": body})
	default:
		return fmt.Errorf("%s 暂不支持回评", h.Provider)
	}
}

// AstraAgentReviewFixPush 将已完成的修复分支推送到远端 PR/MR 源分支，并在 PR/MR 上发布回评。
func AstraAgentReviewFixPush(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	var pushReq struct {
		RetriggerReview bool `json:"retrigger_review"`
	}
	if err := astraAgentP12ReadOptionalJSON(c, &pushReq); err != nil {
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
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只读成员不能推送修复分支"})
		return
	}
	if review.FixTaskId <= 0 {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "该审查记录还没有修复任务"})
		return
	}
	task, _ := model.GetAstraAgentTaskById(review.FixTaskId)
	if task == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "修复任务不存在"})
		return
	}
	if task.Status != "done" {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "修复任务尚未完成，完成后才能推送到远端"})
		return
	}
	if strings.TrimSpace(review.FixRemoteUrl) == "" || strings.TrimSpace(review.FixRemoteRef) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "该修复任务未绑定远端 PR/MR 源分支，只能在本地合并"})
		return
	}
	if review.FixPushed {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "该修复分支已推送过，无需重复推送"})
		return
	}
	h, _ := model.GetAstraAgentGitHook(review.HookId)
	if h == nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "仓库自动化配置不存在，无法推送"})
		return
	}
	if strings.TrimSpace(h.AccessToken) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "仓库自动化未配置访问令牌，无法推送"})
		return
	}
	wtDir, ok := astraAgentTaskWorktreePath(task, project)
	if !ok {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "修复任务没有可用的分支工作树"})
		return
	}
	astraAgentProjectBranchOpsMu.Lock()
	refreshed, _ := model.GetAstraAgentReviewById(review.Id)
	if refreshed == nil {
		astraAgentProjectBranchOpsMu.Unlock()
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "审查记录不存在"})
		return
	}
	if refreshed.FixPushed {
		astraAgentProjectBranchOpsMu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "该修复分支已推送过，无需重复推送"})
		return
	}
	if busy := astraAgentFindActiveTaskOnBranch(project, task.Branch, 0); busy != nil {
		astraAgentProjectBranchOpsMu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": fmt.Sprintf("分支 %s 有进行中的任务（任务 #%d），请等待完成后再推送", task.Branch, busy.Id)})
		return
	}
	if fi, err := os.Lstat(wtDir); err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		astraAgentProjectBranchOpsMu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "修复分支工作树已不存在（可能已合并或放弃），无法推送"})
		return
	}
	commitOut, err := astraAgentRunGitSandbox(wtDir, 10*time.Second, "rev-parse", "HEAD")
	commit := strings.TrimSpace(commitOut)
	if err != nil || commit == "" {
		astraAgentProjectBranchOpsMu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "读取修复分支提交失败"})
		return
	}
	if refreshed.FixRemoteSha != "" && strings.EqualFold(commit, refreshed.FixRemoteSha) {
		astraAgentProjectBranchOpsMu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "修复分支没有新提交，无需推送"})
		return
	}
	authURL := astraAgentP13AuthGitURL(refreshed.FixRemoteUrl, h.Provider, h.AccessToken)
	refspec := "HEAD:refs/heads/" + refreshed.FixRemoteRef
	out, pushErr := astraAgentRunGitSandbox(wtDir, 120*time.Second, "push", authURL, refspec)
	if pushErr != nil {
		msg := astraAgentP13SanitizeGit(out, h.AccessToken)
		if msg == "" {
			msg = pushErr.Error()
		}
		_ = model.UpdateAstraAgentReviewFields(refreshed.Id, map[string]any{"fix_push_error": astraAgentTruncateRunes("推送失败："+msg, 500), "updated_at": common.GetTimestamp()})
		astraAgentProjectBranchOpsMu.Unlock()
		status := http.StatusBadGateway
		if strings.Contains(strings.ToLower(msg), "rejected") || strings.Contains(strings.ToLower(msg), "non-fast-forward") || strings.Contains(strings.ToLower(msg), "fetch first") {
			status = http.StatusConflict
		}
		c.JSON(status, gin.H{"success": false, "message": "推送修复分支失败：" + msg})
		return
	}
	now := common.GetTimestamp()
	_ = model.UpdateAstraAgentReviewFields(refreshed.Id, map[string]any{
		"fix_commit": commit, "fix_pushed": true, "fix_push_error": "", "updated_at": now,
	})
	refreshed.FixCommit = commit
	refreshed.FixPushed = true
	refreshed.FixPushError = ""
	astraAgentProjectBranchOpsMu.Unlock()

	commentErr := astraAgentP13PostFixComment(h, refreshed, refreshed.FixBranch, commit)
	commentPosted := commentErr == nil
	if commentErr != nil {
		_ = model.UpdateAstraAgentReviewFields(refreshed.Id, map[string]any{"fix_push_error": astraAgentTruncateRunes("已推送但回评失败："+commentErr.Error(), 500), "updated_at": common.GetTimestamp()})
	}
	astraAgentTeamAudit(c, project.TeamId, userId, "review.fix_push", "review", refreshed.Id, fmt.Sprintf("推送修复分支 %s 提交 %s 到远端 %s", refreshed.FixBranch, astraAgentTruncateRunes(commit, 12), refreshed.FixRemoteRef))
	data := astraAgentReviewDTO(refreshed)
	data["fix_pushed"] = true
	data["fix_commit"] = commit
	data["comment_posted"] = commentPosted
	msg := fmt.Sprintf("已推送修复分支到远端 %s 并回评", refreshed.FixRemoteRef)
	if commentErr != nil {
		msg = fmt.Sprintf("已推送修复分支到远端 %s，但回评失败：%s", refreshed.FixRemoteRef, commentErr.Error())
		data["fix_push_error"] = "已推送但回评失败：" + commentErr.Error()
	}
	retriggered := false
	retriggerReviewId := 0
	retriggerTaskId := 0
	retriggerMsg := ""
	if pushReq.RetriggerReview {
		if !h.AutoReview {
			retriggerMsg = "仓库自动化已关闭自动审查，未重新触发"
		} else if h.Provider != "github" && h.Provider != "gitlab" {
			retriggerMsg = fmt.Sprintf("%s 暂不支持自动审查，未重新触发", h.Provider)
		} else {
			nr, nt, rerr := astraAgentReviewLaunch(userId, h, refreshed.Number, refreshed.Title, "fix_push", 0, "", "", 0)
			if rerr != nil {
				var active *astraAgentReviewActiveError
				if errors.As(rerr, &active) {
					retriggerMsg = fmt.Sprintf("已有审查进行中（#%d），未重复触发", active.ReviewId)
					retriggerReviewId = active.ReviewId
				} else {
					retriggerMsg = "重新触发审查失败：" + rerr.Error()
					if nr != nil {
						retriggerReviewId = nr.Id
					}
					_ = model.UpdateAstraAgentReviewFields(refreshed.Id, map[string]any{"fix_push_error": astraAgentTruncateRunes("已推送，但重新触发审查失败："+rerr.Error(), 500), "updated_at": common.GetTimestamp()})
					data["fix_push_error"] = "已推送，但重新触发审查失败：" + rerr.Error()
				}
			} else if nr != nil && nt != nil {
				retriggered = true
				retriggerReviewId = nr.Id
				retriggerTaskId = nt.Id
				retriggerMsg = fmt.Sprintf("已重新触发审查 #%d（任务 #%d）", nr.Id, nt.Id)
			}
		}
		data["review_retriggered"] = retriggered
		data["retrigger_review_id"] = retriggerReviewId
		data["retrigger_review_task_id"] = retriggerTaskId
		data["retrigger_message"] = retriggerMsg
		if retriggerMsg != "" {
			msg += "；" + retriggerMsg
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data, "message": msg})
}

// AstraAgentQueueStats 返回当前用户自己的任务队列概况；管理员额外返回全局队列与 Worker 聚合诊断。
func AstraAgentQueueStats(c *gin.Context) {
	userId := c.GetInt("id")
	role := c.GetInt("role")
	stats, err := model.GetAstraAgentQueueStats(userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取队列概况失败"})
		return
	}
	myLimits := model.GetAstraAgentUserEffectiveLimits(userId)
	if role < common.RoleAdminUser {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
			"scope":                 "self",
			"my_active_tasks":       stats.MyActiveTasks,
			"my_queued":             stats.MyQueued,
			"my_running":            stats.MyRunning,
			"my_waiting_approval":   stats.MyWaiting,
			"server_time":           stats.ServerTime,
			"max_active_per_user":   myLimits.MaxActiveTasks,
			"paid_user_concurrency": myLimits.PaidRunning,
			"free_user_concurrency": myLimits.FreeRunning,
			"free_daily_tasks":      myLimits.FreeDailyTasks,
			"paid_daily_tasks":      myLimits.PaidDailyTasks,
			"byok_daily_tasks":      myLimits.ByokDailyTasks,
		}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"scope":        "global",
		"active_total": stats.ActiveTotal, "queued": stats.Queued, "running": stats.Running,
		"waiting_approval": stats.WaitingApproval, "active_users": stats.ActiveUsers,
		"active_projects": stats.ActiveProjects, "running_workers": stats.RunningWorkers,
		"stale_leases": stats.StaleLeases, "oldest_queued_at": stats.OldestQueuedAt,
		"oldest_queued_seconds": stats.OldestQueuedSecs, "my_active_tasks": stats.MyActiveTasks,
		"my_queued": stats.MyQueued, "my_running": stats.MyRunning, "my_waiting_approval": stats.MyWaiting,
		"server_time": stats.ServerTime, "paid_concurrency": astraAgentPaidConcurrencyLimit(),
		"free_concurrency": astraAgentFreeConcurrencyLimit(), "total_concurrency": astraAgentTotalConcurrencyLimit(),
		"max_active_per_user":   myLimits.MaxActiveTasks,
		"paid_user_concurrency": myLimits.PaidRunning, "free_user_concurrency": myLimits.FreeRunning,
		"free_daily_tasks": myLimits.FreeDailyTasks, "paid_daily_tasks": myLimits.PaidDailyTasks,
		"byok_daily_tasks": myLimits.ByokDailyTasks, "worker_retention_seconds": astraAgentWorkerRetentionSeconds(),
		"lease_seconds": astraAgentLeaseSeconds,
		"workers_total": stats.WorkersTotal, "workers_online": stats.WorkersOnline,
		"workers_stale": stats.WorkersStale, "worker_online_seconds": model.AstraAgentWorkerOnlineSeconds,
		"oldest_queued_alert_seconds": astraAgentQueueAlertSeconds(),
		"alerts":                      astraAgentQueueAlerts(stats),
	}})
}
