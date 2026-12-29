package controller

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

// P19：GitHub App 安装式集成体验。
// 通过 App JWT 列出安装与可访问仓库，自动回填 Installation ID / owner/repo；
// 同时提供仓库自动化「检测连接」，核对 PAT / GitHub App 的实际权限与 PR、审查、Check Run 可用性。

type astraAgentGHDiscoveryReq struct {
	HookId         int    `json:"hook_id"`
	AppId          int64  `json:"app_id"`
	InstallationId int64  `json:"installation_id"`
	PrivateKey     string `json:"private_key"`
	Page           int    `json:"page"`
}

func astraAgentGitHookAccessible(h *model.AstraAgentGitHook, userId int) bool {
	if h == nil || userId <= 0 {
		return false
	}
	if h.UserId == userId {
		return true
	}
	if h.ProjectId > 0 {
		if _, role := model.GetAstraAgentProjectAccess(h.ProjectId, userId); role != "" {
			return true
		}
	}
	if teamId := model.AstraAgentGitHookTeamId(h); teamId > 0 {
		return model.GetAstraAgentTeamRole(teamId, userId) != ""
	}
	return false
}

func astraAgentGHResolveAppConfig(c *gin.Context, req *astraAgentGHDiscoveryReq) (*model.AstraAgentGitHook, error) {
	if req == nil {
		return nil, errors.New("请求参数为空")
	}
	var baseHook *model.AstraAgentGitHook
	if req.HookId > 0 {
		h, err := model.GetAstraAgentGitHook(req.HookId)
		if err != nil || h == nil {
			return nil, errors.New("仓库自动化不存在")
		}
		if !model.AstraAgentCanManageGitHook(h, c.GetInt("id")) {
			return nil, errors.New("只有仓库自动化管理员可以读取密钥")
		}
		if strings.ToLower(strings.TrimSpace(h.Provider)) != "github" {
			return nil, errors.New("仅 GitHub 仓库自动化支持 GitHub App 安装发现")
		}
		baseHook = h
	}
	tmp := &model.AstraAgentGitHook{Provider: "github"}
	if baseHook != nil {
		*tmp = *baseHook
		tmp.Provider = "github"
	}
	if req.AppId > 0 {
		tmp.GitHubAppId = req.AppId
	}
	if strings.TrimSpace(req.PrivateKey) != "" {
		tmp.GitHubAppPrivateKey = strings.TrimSpace(req.PrivateKey)
	}
	if tmp.GitHubAppId <= 0 || strings.TrimSpace(tmp.GitHubAppPrivateKey) == "" {
		return nil, errors.New("请填写 GitHub App ID 与 Private Key")
	}
	if err := astraAgentValidateGitHubAppPrivateKey(tmp.GitHubAppPrivateKey); err != nil {
		return nil, fmt.Errorf("Private Key 无效：%v", err)
	}
	return tmp, nil
}

func astraAgentSafeRepoPath(repo string) (string, error) {
	repo = strings.Trim(strings.TrimSpace(repo), "/")
	if repo == "" || len(repo) > 200 {
		return "", errors.New("仓库格式应为 owner/repo")
	}
	parts := strings.Split(repo, "/")
	cleaned := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || p == "." || p == ".." || strings.ContainsAny(p, " \t\r\n?#\\") {
			return "", errors.New("仓库格式应为 owner/repo")
		}
		cleaned = append(cleaned, p)
	}
	return strings.Join(cleaned, "/"), nil
}

func astraAgentGHAppJWT(h *model.AstraAgentGitHook) (string, error) {
	key, err := astraAgentParseGitHubAppPrivateKey(h.GitHubAppPrivateKey)
	if err != nil {
		return "", err
	}
	return astraAgentGitHubAppJWT(h.GitHubAppId, key, time.Now())
}

func astraAgentGHHTTPJSON(method, endpoint string, headers map[string]string, payload any) (int, []byte, error) {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, endpoint, body)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "astra-github-app")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		if strings.TrimSpace(v) != "" {
			req.Header.Set(k, v)
		}
	}
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return resp.StatusCode, raw, nil
}

func astraAgentRemoteErrMessage(status int, raw []byte) string {
	var parsed map[string]any
	if json.Unmarshal(raw, &parsed) == nil && parsed != nil {
		for _, k := range []string{"message", "error", "error_description"} {
			if v, ok := parsed[k]; ok {
				if s := strings.TrimSpace(fmt.Sprint(v)); s != "" && s != "<nil>" {
					return astraAgentTruncateRunes(s, 240)
				}
			}
		}
	}
	if s := strings.TrimSpace(string(raw)); s != "" {
		return astraAgentTruncateRunes(s, 240)
	}
	return fmt.Sprintf("HTTP %d", status)
}

func astraAgentGHSanitize(msg string, secrets ...string) string {
	for _, s := range secrets {
		if s != "" {
			msg = strings.ReplaceAll(msg, s, "***")
			msg = strings.ReplaceAll(msg, url.QueryEscape(s), "***")
		}
	}
	return astraAgentTruncateRunes(strings.TrimSpace(msg), 360)
}

func astraAgentGHListInstallations(h *model.AstraAgentGitHook) ([]gin.H, error) {
	if h == nil {
		return nil, errors.New("缺少 GitHub App 配置")
	}
	base := strings.TrimRight(astraAgentReviewProviderBase(h), "/")
	if base == "" {
		base = "https://api.github.com"
	}
	jwt, err := astraAgentGHAppJWT(h)
	if err != nil {
		return nil, err
	}
	status, raw, err := astraAgentGHHTTPJSON(http.MethodGet, base+"/app/installations?per_page=100", map[string]string{"Authorization": "Bearer " + jwt}, nil)
	if err != nil {
		return nil, fmt.Errorf("读取 GitHub App 安装列表失败：%s", astraAgentGHSanitize(err.Error(), jwt))
	}
	if status < 200 || status >= 300 {
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			return nil, errors.New("GitHub App 鉴权失败，请检查 App ID 与 Private Key 是否正确")
		}
		return nil, fmt.Errorf("读取 GitHub App 安装列表失败：%s", astraAgentRemoteErrMessage(status, raw))
	}
	var arr []map[string]any
	if err := json.Unmarshal(raw, &arr); err != nil {
		return nil, errors.New("GitHub 返回的安装列表格式异常")
	}
	items := make([]gin.H, 0, len(arr))
	for _, it := range arr {
		if it == nil {
			continue
		}
		account := map[string]any{}
		if a, ok := it["account"].(map[string]any); ok {
			account = a
		}
		suspended := false
		if v, ok := it["suspended_at"]; ok && v != nil && strings.TrimSpace(fmt.Sprint(v)) != "" {
			suspended = true
		}
		items = append(items, gin.H{
			"id":                   astraAgentPRInt(it, "id"),
			"account_login":        astraAgentPRString(account, "login"),
			"account_type":         astraAgentPRString(account, "type"),
			"repository_selection": astraAgentPRString(it, "repository_selection"),
			"html_url":             astraAgentPRString(it, "html_url"),
			"suspended":            suspended,
			"created_at":           astraAgentPRString(it, "created_at"),
		})
	}
	return items, nil
}

func astraAgentGHListRepositories(h *model.AstraAgentGitHook, installationId int64, page int) (gin.H, error) {
	if h == nil {
		return nil, errors.New("缺少 GitHub App 配置")
	}
	if installationId <= 0 {
		return nil, errors.New("请先选择或填写 Installation ID")
	}
	if page <= 0 {
		page = 1
	}
	if page > 100 {
		return nil, errors.New("页码过大")
	}
	tmp := *h
	tmp.Provider = "github"
	tmp.GitHubInstallationId = installationId
	base := strings.TrimRight(astraAgentReviewProviderBase(&tmp), "/")
	if base == "" {
		base = "https://api.github.com"
	}
	token, err := astraAgentGitHubInstallationToken(&tmp, base)
	if err != nil {
		return nil, fmt.Errorf("换取 installation token 失败：%s", astraAgentGHSanitize(err.Error()))
	}
	endpoint := fmt.Sprintf("%s/installation/repositories?per_page=100&page=%d", base, page)
	status, raw, err := astraAgentGHHTTPJSON(http.MethodGet, endpoint, map[string]string{"Authorization": "Bearer " + token}, nil)
	if err != nil {
		return nil, fmt.Errorf("读取 App 可访问仓库失败：%s", astraAgentGHSanitize(err.Error(), token))
	}
	if status < 200 || status >= 300 {
		if status == http.StatusNotFound || status == http.StatusForbidden {
			return nil, errors.New("该 Installation 不存在、已卸载，或未授权访问仓库")
		}
		return nil, fmt.Errorf("读取 App 可访问仓库失败：%s", astraAgentGHSanitize(astraAgentRemoteErrMessage(status, raw), token))
	}
	var parsed struct {
		TotalCount   int              `json:"total_count"`
		Repositories []map[string]any `json:"repositories"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, errors.New("GitHub 返回的仓库列表格式异常")
	}
	repos := make([]gin.H, 0, len(parsed.Repositories))
	for _, r := range parsed.Repositories {
		if r == nil {
			continue
		}
		perms := map[string]any{}
		if p, ok := r["permissions"].(map[string]any); ok {
			perms = p
		}
		repos = append(repos, gin.H{
			"id":             astraAgentPRInt(r, "id"),
			"full_name":      astraAgentPRString(r, "full_name"),
			"private":        r["private"] == true,
			"default_branch": astraAgentPRString(r, "default_branch"),
			"html_url":       astraAgentPRString(r, "html_url"),
			"permissions":    perms,
		})
	}
	return gin.H{"total_count": parsed.TotalCount, "page": page, "repositories": repos}, nil
}

func astraAgentGHInstallPerms(h *model.AstraAgentGitHook, base, repo string) (map[string]any, string, error) {
	repo, err := astraAgentSafeRepoPath(repo)
	if err != nil {
		return nil, "", err
	}
	jwt, err := astraAgentGHAppJWT(h)
	if err != nil {
		return nil, "", err
	}
	status, raw, err := astraAgentGHHTTPJSON(http.MethodGet, base+"/repos/"+repo+"/installation", map[string]string{"Authorization": "Bearer " + jwt}, nil)
	if err != nil {
		return nil, "", fmt.Errorf("读取 App 安装权限失败：%s", astraAgentGHSanitize(err.Error(), jwt))
	}
	if status == http.StatusNotFound {
		return nil, "", errors.New("GitHub App 尚未安装到该仓库，请先在 GitHub App 设置页安装并授权此仓库")
	}
	if status < 200 || status >= 300 {
		return nil, "", fmt.Errorf("读取 App 安装权限失败：%s", astraAgentRemoteErrMessage(status, raw))
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, "", errors.New("GitHub 返回的安装信息格式异常")
	}
	perms := map[string]any{}
	if p, ok := parsed["permissions"].(map[string]any); ok {
		perms = p
	}
	suspended := ""
	if v, ok := parsed["suspended_at"]; ok && v != nil {
		suspended = strings.TrimSpace(fmt.Sprint(v))
	}
	return perms, suspended, nil
}

func astraAgentPermHasWrite(perms map[string]any, key string) bool {
	if perms == nil {
		return false
	}
	v, ok := perms[key]
	if !ok {
		return false
	}
	s := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
	return s == "write" || s == "admin"
}

func astraAgentVerifyGitHubHook(h *model.AstraAgentGitHook) (gin.H, error) {
	base := strings.TrimRight(astraAgentReviewProviderBase(h), "/")
	if base == "" {
		base = "https://api.github.com"
	}
	repo, repoErr := astraAgentSafeRepoPath(h.Repo)
	if repoErr != nil {
		return nil, repoErr
	}
	appConfigured := astraAgentGitHubAppConfigured(h)
	pat := strings.TrimSpace(h.AccessToken)
	if !appConfigured && pat == "" {
		return nil, errors.New("尚未配置 GitHub App 或访问令牌")
	}
	result := gin.H{"provider": "github", "repo": repo}
	warnings := []string{}
	appPerms := map[string]any{}
	var token string
	var err error
	if appConfigured {
		result["auth_mode"] = "github_app"
		result["github_app_id"] = h.GitHubAppId
		result["github_installation_id"] = h.GitHubInstallationId
		if perms, suspended, perr := astraAgentGHInstallPerms(h, base, repo); perr != nil {
			warnings = append(warnings, perr.Error())
		} else {
			appPerms = perms
			result["app_permissions"] = appPerms
			if suspended != "" {
				warnings = append(warnings, "GitHub App 安装已被挂起（suspended_at="+suspended+"）")
			}
		}
		token, err = astraAgentGitHubInstallationToken(h, base)
		if err != nil {
			return nil, fmt.Errorf("获取 GitHub App installation token 失败：%s", astraAgentGHSanitize(err.Error()))
		}
	} else {
		result["auth_mode"] = "pat"
		token = pat
		warnings = append(warnings, "当前使用 PAT：支持 PR 创建与 Commit Status，但无法使用 Check Run 富摘要门禁")
	}
	status, raw, err := astraAgentGHHTTPJSON(http.MethodGet, base+"/repos/"+repo, map[string]string{"Authorization": "Bearer " + token}, nil)
	if err != nil {
		return nil, fmt.Errorf("连接 GitHub 仓库失败：%s", astraAgentGHSanitize(err.Error(), token, pat))
	}
	if status < 200 || status >= 300 {
		if status == http.StatusUnauthorized {
			return nil, errors.New("访问令牌无效或已过期")
		}
		if status == http.StatusForbidden {
			return nil, errors.New("访问令牌无权访问该仓库（请检查 App 安装范围或 PAT 权限）")
		}
		if status == http.StatusNotFound {
			return nil, errors.New("仓库不存在，或当前令牌 / App 无权访问该仓库")
		}
		return nil, fmt.Errorf("检测 GitHub 仓库失败：%s", astraAgentGHSanitize(astraAgentRemoteErrMessage(status, raw), token, pat))
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, errors.New("GitHub 返回的仓库信息格式异常")
	}
	repoPerms := map[string]any{}
	if p, ok := parsed["permissions"].(map[string]any); ok {
		repoPerms = p
	}
	canPush := repoPerms["push"] == true || repoPerms["admin"] == true || repoPerms["maintain"] == true
	if appConfigured && astraAgentPermHasWrite(appPerms, "contents") {
		canPush = true
	}
	canCreatePR := canPush
	canReview := true
	canCheckRun := false
	if appConfigured {
		if len(appPerms) > 0 {
			canCreatePR = canPush && astraAgentPermHasWrite(appPerms, "pull_requests")
			canReview = canCreatePR
			canCheckRun = astraAgentPermHasWrite(appPerms, "checks") || astraAgentPermHasWrite(appPerms, "statuses")
			if !astraAgentPermHasWrite(appPerms, "pull_requests") {
				warnings = append(warnings, "GitHub App 缺少 Pull requests: Read & write 权限，无法创建 PR 或发布审查评论")
			}
			if !astraAgentPermHasWrite(appPerms, "checks") {
				warnings = append(warnings, "GitHub App 缺少 Checks: Read & write 权限，无法使用 Check Run 门禁")
			}
		} else {
			canCreatePR = canPush
			warnings = append(warnings, "未能读取 GitHub App 权限明细，建议确认 Pull requests / Checks 写权限")
		}
	}
	if !canPush {
		warnings = append(warnings, "当前凭据没有仓库写权限（Contents/Push），无法推送分支创建 PR/MR")
	}
	result["html_url"] = astraAgentPRString(parsed, "html_url")
	result["private"] = parsed["private"] == true
	result["default_branch"] = astraAgentPRString(parsed, "default_branch")
	result["permissions"] = repoPerms
	result["can_push"] = canPush
	result["can_create_pr"] = canCreatePR
	result["can_review"] = canReview
	result["can_check_run"] = canCheckRun
	result["warnings"] = warnings
	return result, nil
}

func astraAgentVerifyGitLabHook(h *model.AstraAgentGitHook) (gin.H, error) {
	base := strings.TrimRight(astraAgentPRProviderBase(h), "/")
	repo, repoErr := astraAgentSafeRepoPath(h.Repo)
	if repoErr != nil {
		return nil, repoErr
	}
	token := strings.TrimSpace(h.AccessToken)
	if base == "" {
		return nil, errors.New("GitLab API 地址为空")
	}
	if token == "" {
		return nil, errors.New("尚未配置 GitLab 访问令牌")
	}
	endpoint := fmt.Sprintf("%s/api/v4/projects/%s", base, url.PathEscape(repo))
	status, raw, err := astraAgentGHHTTPJSON(http.MethodGet, endpoint, map[string]string{"PRIVATE-TOKEN": token}, nil)
	if err != nil {
		return nil, fmt.Errorf("连接 GitLab 失败：%s", astraAgentGHSanitize(err.Error(), token))
	}
	if status < 200 || status >= 300 {
		if status == http.StatusUnauthorized {
			return nil, errors.New("GitLab 访问令牌无效或已过期")
		}
		if status == http.StatusForbidden || status == http.StatusNotFound {
			return nil, errors.New("GitLab 项目不存在，或当前令牌无权访问")
		}
		return nil, fmt.Errorf("检测 GitLab 项目失败：%s", astraAgentRemoteErrMessage(status, raw))
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, errors.New("GitLab 返回的项目信息格式异常")
	}
	level := 0
	if perms, ok := parsed["permissions"].(map[string]any); ok {
		readLevel := func(key string) int {
			m, _ := perms[key].(map[string]any)
			if m == nil {
				return 0
			}
			return astraAgentPRInt(m, "access_level")
		}
		if v := readLevel("project_access"); v > level {
			level = v
		}
		if v := readLevel("group_access"); v > level {
			level = v
		}
	}
	canPush := level >= 30
	warnings := []string{}
	if !canPush {
		warnings = append(warnings, "GitLab 访问级别不足 Developer（30），无法推送分支、创建 MR 或发布审查评论")
	}
	return gin.H{
		"provider": "gitlab", "repo": repo, "auth_mode": "token",
		"html_url": astraAgentPRString(parsed, "web_url"), "default_branch": astraAgentPRString(parsed, "default_branch"),
		"visibility": astraAgentPRString(parsed, "visibility"), "access_level": level,
		"can_push": canPush, "can_create_pr": canPush, "can_review": canPush, "can_check_run": false, "warnings": warnings,
	}, nil
}

func astraAgentVerifyGiteeHook(h *model.AstraAgentGitHook) (gin.H, error) {
	base := strings.TrimRight(astraAgentPRProviderBase(h), "/")
	repo, repoErr := astraAgentSafeRepoPath(h.Repo)
	if repoErr != nil {
		return nil, repoErr
	}
	token := strings.TrimSpace(h.AccessToken)
	if base == "" {
		return nil, errors.New("Gitee API 地址为空")
	}
	if token == "" {
		return nil, errors.New("尚未配置 Gitee 访问令牌")
	}
	endpoint := fmt.Sprintf("%s/repos/%s?access_token=%s", base, repo, url.QueryEscape(token))
	status, raw, err := astraAgentGHHTTPJSON(http.MethodGet, endpoint, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("连接 Gitee 失败：%s", astraAgentGHSanitize(err.Error(), token))
	}
	if status < 200 || status >= 300 {
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			return nil, errors.New("Gitee 访问令牌无效或无权访问该仓库")
		}
		if status == http.StatusNotFound {
			return nil, errors.New("Gitee 仓库不存在，或当前令牌无权访问")
		}
		return nil, fmt.Errorf("检测 Gitee 仓库失败：%s", astraAgentGHSanitize(astraAgentRemoteErrMessage(status, raw), token))
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, errors.New("Gitee 返回的仓库信息格式异常")
	}
	perm := map[string]any{}
	if p, ok := parsed["permission"].(map[string]any); ok {
		perm = p
	}
	canPush := perm["push"] == true || perm["admin"] == true
	warnings := []string{}
	if !canPush {
		warnings = append(warnings, "Gitee 令牌没有仓库写权限，无法推送分支、创建 PR 或回评")
	}
	return gin.H{
		"provider": "gitee", "repo": repo, "auth_mode": "token",
		"html_url": astraAgentPRString(parsed, "html_url"), "default_branch": astraAgentPRString(parsed, "default_branch"),
		"private": parsed["private"] == true, "permissions": perm,
		"can_push": canPush, "can_create_pr": canPush, "can_review": canPush, "can_check_run": false, "warnings": warnings,
	}, nil
}

func astraAgentVerifyGitHookConnection(h *model.AstraAgentGitHook) (gin.H, error) {
	if h == nil {
		return nil, errors.New("仓库自动化不存在")
	}
	switch strings.ToLower(strings.TrimSpace(h.Provider)) {
	case "github":
		return astraAgentVerifyGitHubHook(h)
	case "gitlab":
		return astraAgentVerifyGitLabHook(h)
	case "gitee":
		return astraAgentVerifyGiteeHook(h)
	default:
		return nil, fmt.Errorf("%s 暂不支持连接检测", h.Provider)
	}
}

// AstraAgentGitHubAppInstallations 用 App ID + Private Key 列出该 GitHub App 的安装。
func AstraAgentGitHubAppInstallations(c *gin.Context) {
	var req astraAgentGHDiscoveryReq
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	h, err := astraAgentGHResolveAppConfig(c, &req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	items, err := astraAgentGHListInstallations(h)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"installations": items}})
}

// AstraAgentGitHubAppRepositories 用 Installation ID 列出 GitHub App 可访问的仓库。
func AstraAgentGitHubAppRepositories(c *gin.Context) {
	var req astraAgentGHDiscoveryReq
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	h, err := astraAgentGHResolveAppConfig(c, &req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	data, err := astraAgentGHListRepositories(h, req.InstallationId, req.Page)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

// AstraAgentVerifyGitHook 检测仓库自动化连接与权限，返回是否支持推送、PR/MR、审查和 Check Run。
func AstraAgentVerifyGitHook(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	h, err := model.GetAstraAgentGitHook(id)
	if err != nil || h == nil || !astraAgentGitHookAccessible(h, userId) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "仓库自动化不存在"})
		return
	}
	result, verr := astraAgentVerifyGitHookConnection(h)
	if verr != nil {
		astraAgentTeamAudit(c, model.AstraAgentGitHookTeamId(h), userId, "git_hook.verify_failed", "git_hook", h.Id, "连接检测失败："+astraAgentTruncateRunes(verr.Error(), 200))
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": verr.Error()})
		return
	}
	astraAgentTeamAudit(c, model.AstraAgentGitHookTeamId(h), userId, "git_hook.verify", "git_hook", h.Id, "连接检测通过："+h.Provider+" / "+h.Repo)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": result, "message": "连接正常"})
}
