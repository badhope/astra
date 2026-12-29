package controller

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

const (
	xjAgentCLIDefaultPath = "/opt/astra/bin/astra-agent"
	// xjAgentCLILegacyPath 是改名前 (xj-agent) 的 CLI 路径，找不到新文件时兜底。
	xjAgentCLILegacyPath = "/opt/astra/bin/xj-agent"
)

// xjAgentCLIPath 返回命令行二进制路径：环境变量 > 新路径 > 旧路径。
func xjAgentCLIPath() string {
	for _, key := range []string{"ASTRA_AGENT_CLI_PATH", "XJ_AGENT_CLI_PATH"} {
		if path := strings.TrimSpace(os.Getenv(key)); path != "" {
			return path
		}
	}
	for _, candidate := range []string{xjAgentCLIDefaultPath, xjAgentCLILegacyPath} {
		if info, err := os.Stat(candidate); err == nil && info != nil && !info.IsDir() && info.Size() > 0 {
			return candidate
		}
	}
	return xjAgentCLIDefaultPath
}

var xjAgentWebhookAllowedEvents = []string{
	"task.done",
	"task.failed",
	"task.stopped",
	"task.waiting_approval",
}

func xjAgentRandomHex(nBytes int) string {
	if nBytes <= 0 {
		nBytes = 24
	}
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d-%d", time.Now().UnixNano(), os.Getpid()))))
	}
	return hex.EncodeToString(b)
}

func xjAgentGitDefaultRoute() (string, string) {
	m := strings.TrimSpace(common.AgentEnv("XJ_AGENT_GIT_DEFAULT_MODEL"))
	if m == "" {
		m = "gpt-6.2-sol-TOG03"
	}
	g := strings.TrimSpace(common.AgentEnv("XJ_AGENT_GIT_DEFAULT_GROUP"))
	if g == "" {
		g = "gpt-default"
	}
	return m, g
}

func xjAgentPublicBaseURL(c *gin.Context) string {
	if v := strings.TrimRight(strings.TrimSpace(os.Getenv("XJ_PUBLIC_BASE_URL")), "/"); v != "" {
		return v
	}
	scheme := "http"
	if p := strings.TrimSpace(c.GetHeader("X-Forwarded-Proto")); p != "" {
		scheme = strings.Split(p, ",")[0]
	} else if c.Request.TLS != nil {
		scheme = "https"
	}
	host := strings.TrimSpace(c.GetHeader("X-Forwarded-Host"))
	if host == "" {
		host = c.Request.Host
	}
	if host == "" {
		host = "astra.badhope.top"
	}
	return scheme + "://" + host
}

// XjAgentCLIInfo 返回命令行工具下载地址、当前版本与默认模型配置。
func XjAgentCLIInfo(c *gin.Context) {
	path := xjAgentCLIPath()
	info, err := os.Stat(path)
	available := err == nil && info != nil && !info.IsDir() && info.Size() > 0
	defModel, defGroup := xjAgentGitDefaultRoute()
	data := gin.H{
		"version":       common.Version,
		"available":     available,
		"download_path": "/api/xj/agent/cli/download",
		"install_dir":   "/usr/local/bin/astra-agent",
		"default_model": defModel,
		"default_group": defGroup,
		"supported_providers": []string{
			"github", "gitlab", "gitee", "gitcode",
		},
		"webhook_events": xjAgentWebhookAllowedEvents,
	}
	if available {
		data["size_bytes"] = info.Size()
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

// XjAgentCLIDownload 提供 Linux amd64 命令行二进制下载。
func XjAgentCLIDownload(c *gin.Context) {
	path := xjAgentCLIPath()
	info, err := os.Stat(path)
	if err != nil || info == nil || info.IsDir() || info.Size() == 0 {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "命令行工具尚未打包到服务器"})
		return
	}
	c.Header("Content-Type", "application/octet-stream")
	c.FileAttachment(path, "astra-agent")
}

func xjAgentGitHookDTO(c *gin.Context, h *model.XjAgentGitHook) gin.H {
	teamId := model.XjAgentGitHookTeamId(h)
	teamName := ""
	if teamId > 0 {
		if t, _ := model.GetXjAgentTeam(teamId); t != nil {
			teamName = t.Name
		}
	}
	creator, _ := xjAgentUserDisplayName(h.UserId)
	viewerId := 0
	if c != nil {
		viewerId = c.GetInt("id")
	}
	blockOn := h.ReviewBlockOn
	if v, ok := xjAgentNormalizeReviewBlockOn(blockOn); ok {
		blockOn = v
	} else {
		blockOn = "high"
	}
	gateMode, ok := xjAgentNormalizeGateMode(h.GateMode)
	if !ok {
		gateMode = "status"
	}
	return gin.H{
		"id":                     h.Id,
		"user_id":                h.UserId,
		"team_id":                teamId,
		"team_name":              teamName,
		"project_id":             h.ProjectId,
		"name":                   h.Name,
		"provider":               h.Provider,
		"repo":                   h.Repo,
		"api_base":               h.APIBase,
		"secret":                 h.Secret,
		"token_set":              h.AccessToken != "",
		"github_app_id":          h.GitHubAppId,
		"github_installation_id": h.GitHubInstallationId,
		"github_private_key_set": strings.TrimSpace(h.GitHubAppPrivateKey) != "",
		"gate_mode":              gateMode,
		"trigger_label":          h.TriggerLabel,
		"trigger_mention":        h.TriggerMention,
		"instructions":           h.Instructions,
		"model":                  h.Model,
		"group":                  h.Group,
		"permission_mode":        h.PermissionMode,
		"auto_comment":           h.AutoComment,
		"auto_review":            h.AutoReview,
		"review_block_on":        blockOn,
		"enabled":                h.Enabled,
		"creator_name":           creator,
		"can_manage":             model.XjAgentCanManageGitHook(h, viewerId),
		"webhook_url":            xjAgentPublicBaseURL(c) + "/api/xj/agent/git/webhook/" + strconv.Itoa(h.Id),
		"created_at":             h.CreatedAt,
		"updated_at":             h.UpdatedAt,
	}
}

type xjAgentGitHookReq struct {
	ProjectId                int    `json:"project_id"`
	Name                     string `json:"name"`
	Provider                 string `json:"provider"`
	Repo                     string `json:"repo"`
	APIBase                  string `json:"api_base"`
	AccessToken              string `json:"access_token"`
	ClearToken               bool   `json:"clear_token"`
	GitHubAppId              int64  `json:"github_app_id"`
	GitHubInstallationId     int64  `json:"github_installation_id"`
	GitHubAppPrivateKey      string `json:"github_app_private_key"`
	ClearGitHubAppPrivateKey bool   `json:"clear_github_app_private_key"`
	GateMode                 string `json:"gate_mode"`
	TriggerLabel             string `json:"trigger_label"`
	TriggerMention           string `json:"trigger_mention"`
	Instructions             string `json:"instructions"`
	Model                    string `json:"model"`
	Group                    string `json:"group"`
	PermissionMode           string `json:"permission_mode"`
	AutoComment              *bool  `json:"auto_comment"`
	AutoReview               *bool  `json:"auto_review"`
	ReviewBlockOn            string `json:"review_block_on"`
	Enabled                  *bool  `json:"enabled"`
}

func xjAgentNormalizeGitProvider(v string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "github":
		return "github", true
	case "gitlab":
		return "gitlab", true
	case "gitee":
		return "gitee", true
	case "gitcode":
		return "gitcode", true
	default:
		return "", false
	}
}

func xjAgentNormalizeGitRepo(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "https://")
	v = strings.TrimPrefix(v, "http://")
	v = strings.TrimSuffix(v, ".git")
	v = strings.Trim(v, "/")
	if i := strings.Index(v, "/"); i > 0 {
		// 如果用户直接粘贴了仓库网页地址，去掉域名前缀和尾部的常见路径。
		first := strings.ToLower(v[:i])
		if strings.Contains(first, ".") || first == "github.com" || first == "gitee.com" || first == "gitcode.com" || first == "gitlab.com" {
			v = v[i+1:]
			for _, suffix := range []string{"/issues", "/pulls", "/merge_requests", "/tree", "/blob"} {
				if idx := strings.Index(v, suffix); idx > 0 {
					v = v[:idx]
				}
			}
		}
	}
	return strings.Trim(v, "/")
}

func xjAgentApplyGitHookReq(req *xjAgentGitHookReq, userId int, existing *model.XjAgentGitHook) (*model.XjAgentGitHook, string, error) {
	provider, ok := xjAgentNormalizeGitProvider(req.Provider)
	if !ok {
		return nil, "", errors.New("平台仅支持 github / gitlab / gitee / gitcode")
	}
	repo := xjAgentNormalizeGitRepo(req.Repo)
	if len(repo) < 3 || len(repo) > 200 || !strings.Contains(repo, "/") || strings.ContainsAny(repo, " \t\r\n?#") {
		return nil, "", errors.New("仓库格式应为 owner/repo（GitLab 可用 group/sub/repo）")
	}
	projectId := req.ProjectId
	userIdForProject := userId
	if existing != nil {
		if projectId == 0 {
			projectId = existing.ProjectId
		}
	}
	project, projectRole := model.GetXjAgentProjectAccess(projectId, userIdForProject)
	if project == nil || projectRole == "" || model.XjAgentTeamRoleRank(projectRole) < 2 {
		return nil, "", errors.New("请选择一个有写入权限的项目工作区")
	}
	if !xjAgentProjectWorkspaceAlive(project) {
		return nil, "", errors.New("项目工作区不存在或已丢失，请先重新创建项目")
	}
	defModel, defGroup := xjAgentGitDefaultRoute()
	modelName := strings.TrimSpace(req.Model)
	group := strings.TrimSpace(req.Group)
	if modelName == "" && group == "" {
		if existing != nil && existing.Model != "" {
			modelName, group = existing.Model, existing.Group
		} else {
			modelName, group = defModel, defGroup
		}
	} else {
		if modelName == "" {
			modelName = defModel
		}
		if group == "" {
			group = defGroup
		}
	}
	if _, err := xjAgentEstimateInfo("webhook automation task", modelName, group); err != nil {
		return nil, "", fmt.Errorf("模型或分组不可用：%v", err)
	}
	mode := strings.TrimSpace(req.PermissionMode)
	if mode == "" {
		if existing != nil && existing.PermissionMode != "" {
			mode = existing.PermissionMode
		} else {
			mode = "build"
		}
	}
	normalizedMode, ok := xjAgentNormalizePermissionMode(mode)
	if !ok {
		return nil, "", errors.New("权限模式无效，可选 plan / edit / build / guarded / yolo")
	}
	label := strings.TrimSpace(req.TriggerLabel)
	if label == "" {
		label = "astra-agent"
	}
	mention := strings.TrimSpace(req.TriggerMention)
	if mention == "" {
		mention = "@astra"
	}
	if utf8.RuneCountInString(label) > 60 || utf8.RuneCountInString(mention) > 60 {
		return nil, "", errors.New("触发标签和触发关键词都不能超过 60 个字符")
	}
	if !strings.HasPrefix(mention, "@") && !strings.HasPrefix(mention, "/") {
		mention = "@" + mention
	}
	instructions := strings.TrimSpace(req.Instructions)
	if utf8.RuneCountInString(instructions) > 4000 {
		return nil, "", errors.New("附加指令不能超过 4000 字")
	}
	apiBase := strings.TrimRight(strings.TrimSpace(req.APIBase), "/")
	if apiBase != "" && !xjAgentValidHTTPURL(apiBase) {
		return nil, "", errors.New("API 地址必须是 http/https 开头的合法地址")
	}
	token := strings.TrimSpace(req.AccessToken)
	if existing != nil && token == "" && !req.ClearToken {
		token = existing.AccessToken
	}
	if req.ClearToken {
		token = ""
	}
	if utf8.RuneCountInString(token) > 1000 {
		return nil, "", errors.New("访问令牌过长")
	}
	appId := req.GitHubAppId
	installationId := req.GitHubInstallationId
	if appId < 0 || installationId < 0 {
		return nil, "", errors.New("GitHub App ID 和 Installation ID 不能为负数")
	}
	if (appId > 0) != (installationId > 0) {
		return nil, "", errors.New("GitHub App ID 与 Installation ID 需要同时填写")
	}
	privateKey := strings.TrimSpace(req.GitHubAppPrivateKey)
	if existing != nil && privateKey == "" && !req.ClearGitHubAppPrivateKey {
		privateKey = existing.GitHubAppPrivateKey
	}
	if req.ClearGitHubAppPrivateKey {
		privateKey = ""
	}
	if utf8.RuneCountInString(privateKey) > 12000 {
		return nil, "", errors.New("GitHub App Private Key 过长")
	}
	if privateKey != "" {
		if err := xjAgentValidateGitHubAppPrivateKey(privateKey); err != nil {
			return nil, "", fmt.Errorf("GitHub App Private Key 无效：%v", err)
		}
	}
	gateMode := "status"
	if existing != nil && strings.TrimSpace(existing.GateMode) != "" {
		gateMode = existing.GateMode
	}
	if strings.TrimSpace(req.GateMode) != "" {
		v, ok := xjAgentNormalizeGateMode(req.GateMode)
		if !ok {
			return nil, "", errors.New("门禁回写模式无效，可选 status / check_run")
		}
		gateMode = v
	} else if v, ok := xjAgentNormalizeGateMode(gateMode); ok {
		gateMode = v
	}
	if gateMode == "check_run" {
		if provider != "github" {
			return nil, "", errors.New("仅 GitHub 仓库支持 Check Run 门禁模式")
		}
		if appId <= 0 || installationId <= 0 || privateKey == "" {
			return nil, "", errors.New("Check Run 模式需要同时配置 GitHub App ID、Installation ID 和 Private Key")
		}
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = repo + " 自动化"
	}
	if utf8.RuneCountInString(name) > 80 {
		name = string([]rune(name)[:80])
	}
	reviewBlockOn := "high"
	if existing != nil && strings.TrimSpace(existing.ReviewBlockOn) != "" {
		reviewBlockOn = existing.ReviewBlockOn
	}
	if strings.TrimSpace(req.ReviewBlockOn) != "" {
		v, ok := xjAgentNormalizeReviewBlockOn(req.ReviewBlockOn)
		if !ok {
			return nil, "", errors.New("审查阻断阈值无效，可选 never / critical / high / medium / any")
		}
		reviewBlockOn = v
	}
	autoReview := false
	if existing != nil {
		autoReview = existing.AutoReview
	}
	if req.AutoReview != nil {
		autoReview = *req.AutoReview
	}
	now := common.GetTimestamp()
	h := &model.XjAgentGitHook{
		UserId:               userId,
		TeamId:               project.TeamId,
		ProjectId:            projectId,
		Name:                 name,
		Provider:             provider,
		Repo:                 repo,
		APIBase:              apiBase,
		Secret:               xjAgentRandomHex(24),
		AccessToken:          token,
		GitHubAppId:          appId,
		GitHubInstallationId: installationId,
		GitHubAppPrivateKey:  privateKey,
		GateMode:             gateMode,
		TriggerLabel:         label,
		TriggerMention:       mention,
		Instructions:         instructions,
		Model:                modelName,
		Group:                group,
		PermissionMode:       normalizedMode,
		AutoComment:          true,
		AutoReview:           autoReview,
		ReviewBlockOn:        reviewBlockOn,
		Enabled:              true,
		CreatedAt:            now,
		UpdatedAt:            now,
	}
	if req.AutoComment != nil {
		h.AutoComment = *req.AutoComment
	}
	if req.Enabled != nil {
		h.Enabled = *req.Enabled
	}
	if existing != nil {
		h.Id = existing.Id
		h.UserId = existing.UserId
		h.Secret = existing.Secret
		h.CreatedAt = existing.CreatedAt
	}
	return h, "", nil
}

func XjAgentGitHookMeta(c *gin.Context) {
	defModel, defGroup := xjAgentGitDefaultRoute()
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"default_model":       defModel,
		"default_group":       defGroup,
		"providers":           []string{"github", "gitlab", "gitee", "gitcode"},
		"writeback_providers": []string{"github", "gitlab", "gitee"},
		"default_label":       "astra-agent",
		"default_mention":     "@astra",
	}})
}

func XjAgentListGitHooks(c *gin.Context) {
	userId := c.GetInt("id")
	projectId, _ := strconv.Atoi(c.Query("project_id"))
	list, err := model.ListXjAgentGitHooksAccessible(userId, projectId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取 Git 自动化配置失败"})
		return
	}
	items := make([]gin.H, 0, len(list))
	for _, h := range list {
		items = append(items, xjAgentGitHookDTO(c, h))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

func XjAgentCreateGitHook(c *gin.Context) {
	userId := c.GetInt("id")
	var req xjAgentGitHookReq
	if err := xjAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": xjAgentBindErrorMessage(err)})
		return
	}
	h, msg, err := xjAgentApplyGitHookReq(&req, userId, nil)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": msg + err.Error()})
		return
	}
	plainSecret := h.Secret
	if err := model.CreateXjAgentGitHook(h); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "创建 Git 自动化配置失败：" + err.Error()})
		return
	}
	h.Secret = plainSecret
	xjAgentTeamAudit(c, h.TeamId, userId, "git_hook.create", "git_hook", h.Id, "创建仓库自动化："+h.Repo+"（自动审查="+map[bool]string{true: "开", false: "关"}[h.AutoReview]+"）")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": xjAgentGitHookDTO(c, h)})
}

func XjAgentUpdateGitHook(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	existing, err := model.GetXjAgentGitHook(id)
	if err != nil || existing == nil || !model.XjAgentCanManageGitHook(existing, userId) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "配置不存在"})
		return
	}
	raw, rerr := io.ReadAll(io.LimitReader(c.Request.Body, xjAgentMaxRequestBytes))
	if rerr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求内容过大"})
		return
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	var sent map[string]json.RawMessage
	_ = json.Unmarshal(raw, &sent)
	has := func(k string) bool { _, ok := sent[k]; return ok }
	var req xjAgentGitHookReq
	if err := xjAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": xjAgentBindErrorMessage(err)})
		return
	}
	req.ProjectId = existing.ProjectId
	if !has("name") {
		req.Name = existing.Name
	}
	if !has("provider") {
		req.Provider = existing.Provider
	}
	if !has("repo") {
		req.Repo = existing.Repo
	}
	if !has("api_base") {
		req.APIBase = existing.APIBase
	}
	if !has("github_app_id") {
		req.GitHubAppId = existing.GitHubAppId
	}
	if !has("github_installation_id") {
		req.GitHubInstallationId = existing.GitHubInstallationId
	}
	if !has("gate_mode") {
		req.GateMode = existing.GateMode
	}
	if !has("trigger_label") {
		req.TriggerLabel = existing.TriggerLabel
	}
	if !has("trigger_mention") {
		req.TriggerMention = existing.TriggerMention
	}
	if !has("instructions") {
		req.Instructions = existing.Instructions
	}
	if !has("model") {
		req.Model = existing.Model
	}
	if !has("group") {
		req.Group = existing.Group
	}
	if !has("permission_mode") {
		req.PermissionMode = existing.PermissionMode
	}
	if !has("auto_comment") {
		v := existing.AutoComment
		req.AutoComment = &v
	}
	if !has("auto_review") {
		v := existing.AutoReview
		req.AutoReview = &v
	}
	if !has("review_block_on") {
		req.ReviewBlockOn = existing.ReviewBlockOn
	}
	if !has("enabled") {
		v := existing.Enabled
		req.Enabled = &v
	}
	h, msg, err := xjAgentApplyGitHookReq(&req, userId, existing)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": msg + err.Error()})
		return
	}
	h.UpdatedAt = common.GetTimestamp()
	plainSecret := h.Secret
	if err := model.UpdateXjAgentGitHook(h); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存 Git 自动化配置失败：" + err.Error()})
		return
	}
	h.Secret = plainSecret
	if h.TeamId > 0 {
		xjAgentTeamAudit(c, h.TeamId, userId, "git_hook.update", "git_hook", h.Id, "更新仓库自动化："+h.Repo+"（自动审查="+map[bool]string{true: "开", false: "关"}[h.AutoReview]+"，阻断阈值="+h.ReviewBlockOn+"）")
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": xjAgentGitHookDTO(c, h)})
}

func XjAgentRotateGitHookSecret(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	h, err := model.GetXjAgentGitHook(id)
	if err != nil || h == nil || !model.XjAgentCanManageGitHook(h, userId) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "配置不存在"})
		return
	}
	h.Secret = xjAgentRandomHex(24)
	plainSecret := h.Secret
	h.UpdatedAt = common.GetTimestamp()
	if err := model.UpdateXjAgentGitHook(h); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "刷新密钥失败"})
		return
	}
	h.Secret = plainSecret
	if tid := model.XjAgentGitHookTeamId(h); tid > 0 {
		xjAgentTeamAudit(c, tid, userId, "git_hook.rotate", "git_hook", h.Id, "刷新仓库自动化密钥："+h.Repo)
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": xjAgentGitHookDTO(c, h)})
}

func XjAgentDeleteGitHook(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	h, _ := model.GetXjAgentGitHook(id)
	if h == nil || !model.XjAgentCanManageGitHook(h, userId) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "配置不存在"})
		return
	}
	if err := model.DeleteXjAgentGitHookCascade(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "删除失败"})
		return
	}
	xjAgentTeamAudit(c, model.XjAgentGitHookTeamId(h), userId, "git_hook.delete", "git_hook", h.Id, "删除仓库自动化："+h.Repo)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"deleted": true}})
}

func XjAgentListGitEvents(c *gin.Context) {
	userId := c.GetInt("id")
	projectId, _ := strconv.Atoi(c.Query("project_id"))
	hookId, _ := strconv.Atoi(c.Query("hook_id"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	list, err := model.ListXjAgentGitEventsAccessible(userId, projectId, hookId, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取 Webhook 记录失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": list})
}

func xjAgentGitVerifySignature(provider, secret string, r *http.Request, body []byte) bool {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return false
	}
	switch provider {
	case "github":
		sig := strings.TrimSpace(r.Header.Get("X-Hub-Signature-256"))
		if !strings.HasPrefix(sig, "sha256=") {
			return false
		}
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write(body)
		want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		return hmac.Equal([]byte(strings.ToLower(sig)), []byte(want))
	case "gitlab":
		return xjAgentTokenEqual(r.Header.Get("X-Gitlab-Token"), secret)
	case "gitee", "gitcode":
		for _, key := range []string{"X-Gitcode-Token", "X-Gitee-Token", "X-Gitlab-Token"} {
			if v := r.Header.Get(key); v != "" && xjAgentTokenEqual(v, secret) {
				return true
			}
		}
		return false
	default:
		return false
	}
}

func xjAgentTokenEqual(got, want string) bool {
	got = strings.TrimSpace(got)
	if got == "" || len(got) != len(want) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

type xjAgentGitParsedEvent struct {
	Kind    string // issue / pr / comment
	Action  string
	Repo    string
	Actor   string
	Number  int
	IsPR    bool
	Title   string
	Body    string
	Comment string
	Label   string
	Labels  []string
	Link    string
}

func xjAgentMapGet(m map[string]any, key string) any {
	if m == nil {
		return nil
	}
	return m[key]
}

func xjAgentAnyMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func xjAgentAnyString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	default:
		return ""
	}
}

func xjAgentAnyInt(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case int64:
		return int(x)
	case json.Number:
		n, _ := x.Int64()
		return int(n)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	default:
		return 0
	}
}

func xjAgentExtractLabelNames(v any) []string {
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s != "" {
			out = append(out, s)
		}
	}
	switch x := v.(type) {
	case string:
		for _, p := range strings.Split(x, ",") {
			add(p)
		}
	case []any:
		for _, item := range x {
			switch it := item.(type) {
			case string:
				add(it)
			case map[string]any:
				add(xjAgentAnyString(it["name"]))
				add(xjAgentAnyString(it["title"]))
			}
		}
	case []string:
		for _, s := range x {
			add(s)
		}
	}
	return out
}

func xjAgentGitParsePayload(provider string, headers http.Header, raw []byte) (*xjAgentGitParsedEvent, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var p map[string]any
	if err := dec.Decode(&p); err != nil {
		return nil, errors.New("Webhook 请求体不是合法 JSON")
	}
	ev := &xjAgentGitParsedEvent{}
	rawEvent := ""
	if provider == "github" {
		rawEvent = headers.Get("X-GitHub-Event")
	} else if provider == "gitlab" {
		rawEvent = headers.Get("X-Gitlab-Event")
	} else {
		rawEvent = headers.Get("X-Gitee-Event")
		if rawEvent == "" {
			rawEvent = headers.Get("X-Gitcode-Event")
		}
	}
	if rawEvent == "" {
		rawEvent = xjAgentAnyString(p["event_type"])
	}
	if rawEvent == "" {
		rawEvent = xjAgentAnyString(p["hook_name"])
	}
	if rawEvent == "" {
		rawEvent = xjAgentAnyString(p["object_kind"])
	}
	ev.Action = strings.ToLower(strings.TrimSpace(xjAgentAnyString(p["action"])))
	if ev.Action == "" {
		if oa := xjAgentAnyMap(p["object_attributes"]); oa != nil {
			ev.Action = strings.ToLower(strings.TrimSpace(xjAgentAnyString(oa["action"])))
		}
	}
	ev.Repo = ""
	if repo := xjAgentAnyMap(p["repository"]); repo != nil {
		ev.Repo = xjAgentAnyString(repo["full_name"])
		if ev.Repo == "" {
			ev.Repo = xjAgentAnyString(repo["path_with_namespace"])
		}
	}
	if prj := xjAgentAnyMap(p["project"]); ev.Repo == "" && prj != nil {
		ev.Repo = xjAgentAnyString(prj["path_with_namespace"])
		if ev.Repo == "" {
			ev.Repo = xjAgentAnyString(prj["name_with_namespace"])
		}
	}
	ev.Repo = xjAgentNormalizeGitRepo(ev.Repo)
	if sender := xjAgentAnyMap(p["sender"]); sender != nil {
		ev.Actor = xjAgentAnyString(sender["login"])
		if ev.Actor == "" {
			ev.Actor = xjAgentAnyString(sender["username"])
		}
	}
	if user := xjAgentAnyMap(p["user"]); ev.Actor == "" && user != nil {
		ev.Actor = xjAgentAnyString(user["login"])
		if ev.Actor == "" {
			ev.Actor = xjAgentAnyString(user["username"])
		}
	}

	lowerEvent := strings.ToLower(rawEvent)
	isNote := strings.Contains(lowerEvent, "note") || strings.Contains(lowerEvent, "comment") || strings.Contains(lowerEvent, "issue_comment")
	isMR := strings.Contains(lowerEvent, "merge_request") || strings.Contains(lowerEvent, "pull_request")
	isIssue := strings.Contains(lowerEvent, "issue") && !isNote && !isMR

	// GitLab note / issue / MR 的字段结构。
	if oa := xjAgentAnyMap(p["object_attributes"]); oa != nil && (provider == "gitlab" || p["object_kind"] != nil) {
		if note := xjAgentAnyString(oa["note"]); note != "" || isNote || strings.EqualFold(xjAgentAnyString(p["object_kind"]), "note") {
			ev.Kind = "comment"
			ev.Comment = note
			ev.Action = strings.ToLower(xjAgentAnyString(oa["action"]))
			if ev.Action == "" {
				ev.Action = "created"
			}
			noteable := strings.ToLower(xjAgentAnyString(oa["noteable_type"]))
			ev.IsPR = noteable == "mergerequest" || noteable == "merge_request" || xjAgentAnyMap(p["merge_request"]) != nil
			target := xjAgentAnyMap(p["issue"])
			if ev.IsPR {
				target = xjAgentAnyMap(p["merge_request"])
			}
			if target != nil {
				ev.Number = xjAgentAnyInt(target["iid"])
				if ev.Number == 0 {
					ev.Number = xjAgentAnyInt(target["number"])
				}
				ev.Title = xjAgentAnyString(target["title"])
				ev.Body = xjAgentAnyString(target["description"])
				if ev.Body == "" {
					ev.Body = xjAgentAnyString(target["body"])
				}
				ev.Labels = xjAgentExtractLabelNames(target["labels"])
				ev.Link = xjAgentAnyString(target["web_url"])
			}
			if ev.Number == 0 {
				ev.Number = xjAgentAnyInt(oa["iid"])
			}
			if ev.IsPR {
				ev.Kind = "comment"
			}
			if u := xjAgentAnyMap(p["user"]); u != nil {
				ev.Actor = xjAgentAnyString(u["username"])
				if ev.Actor == "" {
					ev.Actor = xjAgentAnyString(u["name"])
				}
			}
			return ev, nil
		}
		if isMR {
			ev.Kind = "pr"
			ev.IsPR = true
		} else {
			ev.Kind = "issue"
		}
		ev.Number = xjAgentAnyInt(oa["iid"])
		ev.Title = xjAgentAnyString(oa["title"])
		ev.Body = xjAgentAnyString(oa["description"])
		ev.Labels = xjAgentExtractLabelNames(oa["labels"])
		ev.Link = xjAgentAnyString(oa["url"])
		if ev.Link == "" {
			ev.Link = xjAgentAnyString(oa["web_url"])
		}
		if label := xjAgentAnyMap(oa["label"]); label != nil {
			ev.Label = xjAgentAnyString(label["name"])
		}
		return ev, nil
	}

	// GitHub / Gitee / GitCode 风格 payload。
	if issue := xjAgentAnyMap(p["issue"]); issue != nil {
		ev.Number = xjAgentAnyInt(issue["number"])
		ev.Title = xjAgentAnyString(issue["title"])
		ev.Body = xjAgentAnyString(issue["body"])
		ev.Labels = xjAgentExtractLabelNames(issue["labels"])
		ev.Link = xjAgentAnyString(issue["html_url"])
		if ev.Link == "" {
			ev.Link = xjAgentAnyString(issue["url"])
		}
		if pr := xjAgentAnyMap(issue["pull_request"]); pr != nil {
			ev.IsPR = true
		}
	}
	if pr := xjAgentAnyMap(p["pull_request"]); pr != nil {
		ev.IsPR = true
		if ev.Number == 0 {
			ev.Number = xjAgentAnyInt(pr["number"])
		}
		if ev.Title == "" {
			ev.Title = xjAgentAnyString(pr["title"])
		}
		if ev.Body == "" {
			ev.Body = xjAgentAnyString(pr["body"])
		}
		ev.Labels = append(ev.Labels, xjAgentExtractLabelNames(pr["labels"])...)
		if ev.Link == "" {
			ev.Link = xjAgentAnyString(pr["html_url"])
		}
	}
	if mr := xjAgentAnyMap(p["merge_request"]); mr != nil {
		ev.IsPR = true
		if ev.Number == 0 {
			ev.Number = xjAgentAnyInt(mr["iid"])
			if ev.Number == 0 {
				ev.Number = xjAgentAnyInt(mr["number"])
			}
		}
		if ev.Title == "" {
			ev.Title = xjAgentAnyString(mr["title"])
		}
		if ev.Body == "" {
			ev.Body = xjAgentAnyString(mr["description"])
		}
		ev.Labels = append(ev.Labels, xjAgentExtractLabelNames(mr["labels"])...)
		if ev.Link == "" {
			ev.Link = xjAgentAnyString(mr["html_url"])
		}
	}
	if comment := xjAgentAnyMap(p["comment"]); comment != nil {
		ev.Kind = "comment"
		ev.Comment = xjAgentAnyString(comment["body"])
		if cu := xjAgentAnyMap(comment["user"]); cu != nil {
			ev.Actor = xjAgentAnyString(cu["login"])
			if ev.Actor == "" {
				ev.Actor = xjAgentAnyString(cu["username"])
			}
		}
		if ev.Action == "" {
			ev.Action = "created"
		}
	} else if isNote || strings.Contains(lowerEvent, "comment") {
		ev.Kind = "comment"
		if ev.Comment == "" {
			ev.Comment = xjAgentAnyString(p["comment"])
			if ev.Comment == "" {
				ev.Comment = xjAgentAnyString(p["note"])
			}
		}
	} else if isMR || ev.IsPR {
		ev.Kind = "pr"
		ev.IsPR = true
	} else if isIssue || ev.Number > 0 {
		ev.Kind = "issue"
	}
	if ev.Kind == "" {
		ev.Kind = "unknown"
	}
	if label := xjAgentAnyMap(p["label"]); label != nil {
		ev.Label = xjAgentAnyString(label["name"])
		if ev.Label != "" {
			ev.Labels = append(ev.Labels, ev.Label)
		}
	}
	if ev.Number == 0 {
		ev.Number = xjAgentAnyInt(p["number"])
	}
	if ev.Title == "" {
		ev.Title = xjAgentAnyString(p["title"])
	}
	if ev.Link == "" {
		ev.Link = xjAgentAnyString(p["url"])
	}
	if ev.Comment == "" && ev.Kind == "comment" {
		ev.Comment = xjAgentAnyString(p["body"])
	}
	return ev, nil
}

func xjAgentGitHasLabel(labels []string, want string) bool {
	want = strings.ToLower(strings.TrimSpace(want))
	if want == "" {
		return false
	}
	for _, l := range labels {
		if strings.ToLower(strings.TrimSpace(l)) == want {
			return true
		}
	}
	return false
}

func xjAgentGitTriggerDecision(ev *xjAgentGitParsedEvent, triggerLabel, triggerMention string) (bool, string) {
	mention := strings.ToLower(strings.TrimSpace(triggerMention))
	hasMention := func(s string) bool {
		return mention != "" && strings.Contains(strings.ToLower(s), mention)
	}
	switch ev.Kind {
	case "comment":
		if hasMention(ev.Comment) {
			return true, "评论命中触发关键词 " + triggerMention
		}
		return false, "评论未包含触发关键词 " + triggerMention
	case "issue", "pr":
		opened := ev.Action == "opened" || ev.Action == "open" || ev.Action == "reopened" || ev.Action == "labeled" || ev.Action == "label"
		if opened && xjAgentGitHasLabel(ev.Labels, triggerLabel) {
			return true, "命中触发标签 " + triggerLabel
		}
		if (ev.Action == "opened" || ev.Action == "open") && (hasMention(ev.Title) || hasMention(ev.Body)) {
			return true, "内容命中触发关键词 " + triggerMention
		}
		return false, "Issue/PR 未命中触发标签或关键词"
	default:
		return false, "该事件类型不触发任务"
	}
}

func xjAgentGitBuildPrompt(h *model.XjAgentGitHook, ev *xjAgentGitParsedEvent) string {
	kindName := "Issue"
	if ev.IsPR {
		kindName = "PR/MR"
	}
	if ev.Kind == "comment" {
		kindName += " 评论"
	}
	var b strings.Builder
	b.WriteString("你正在处理一个来自 Git 仓库的自动化任务。\n")
	fmt.Fprintf(&b, "仓库：%s\n平台：%s\n类型：%s\n", h.Repo, h.Provider, kindName)
	if ev.Number > 0 {
		fmt.Fprintf(&b, "编号：#%d\n", ev.Number)
	}
	if ev.Actor != "" {
		fmt.Fprintf(&b, "触发人：%s\n", ev.Actor)
	}
	if ev.Link != "" {
		fmt.Fprintf(&b, "链接：%s\n", ev.Link)
	}
	if ev.Title != "" {
		fmt.Fprintf(&b, "标题：%s\n", xjAgentTruncateRunes(ev.Title, 200))
	}
	if ev.Body != "" {
		fmt.Fprintf(&b, "正文：\n%s\n", xjAgentTruncateRunes(ev.Body, 1600))
	}
	if ev.Comment != "" {
		fmt.Fprintf(&b, "触发评论：\n%s\n", xjAgentTruncateRunes(ev.Comment, 1400))
	}
	if strings.TrimSpace(h.Instructions) != "" {
		fmt.Fprintf(&b, "项目附加要求：\n%s\n", xjAgentTruncateRunes(h.Instructions, 1500))
	}
	b.WriteString("\n请在当前项目工作区中检查代码并完成任务；完成后用 finish 给出适合直接回复到该 Issue/PR 的简洁结论（包含改了什么、如何验证、还有什么待确认）。")
	out := b.String()
	if utf8.RuneCountInString(out) > 4000 {
		out = string([]rune(out)[:3980]) + "…"
	}
	return out
}

type xjAgentGitTaskSkipError struct{ Reason string }

func (e *xjAgentGitTaskSkipError) Error() string { return e.Reason }

func xjAgentCreateGitTask(h *model.XjAgentGitHook, ev *xjAgentGitParsedEvent, prompt string) (*model.XjAgentTask, error) {
	user, _ := model.GetUserById(h.UserId, true)
	if user == nil || user.Status != 1 {
		return nil, &xjAgentGitTaskSkipError{Reason: "配置所属用户不存在或已被停用"}
	}
	project, projectRole := model.GetXjAgentProjectAccess(h.ProjectId, h.UserId)
	if project == nil || projectRole == "" || model.XjAgentTeamRoleRank(projectRole) < 2 {
		return nil, &xjAgentGitTaskSkipError{Reason: "绑定项目不存在或无权访问"}
	}
	if !xjAgentProjectWorkspaceAlive(project) {
		return nil, &xjAgentGitTaskSkipError{Reason: "项目工作区不存在或已丢失"}
	}
	est, err := xjAgentEstimateInfo(prompt, h.Model, h.Group)
	if err != nil {
		return nil, err
	}
	isFree := est.Free && h.Group != "provider"
	if isFree {
		if msg, blocked := xjAgentFreeModelBlocked(h.Model); blocked {
			return nil, &xjAgentGitTaskSkipError{Reason: msg}
		}
	}
	maxCostQuota := int64(0)
	if !isFree {
		q, _ := model.GetUserQuota(h.UserId, true)
		estQuota := int64(math.Ceil(est.EstCostCNY * xjAgentQuotaPerCNY))
		if q <= 0 || int64(q) < estQuota {
			return nil, &xjAgentGitTaskSkipError{Reason: "账户余额不足以发起任务，请先充值或换免费模型"}
		}
		maxCostQuota = int64(math.Ceil(xjAgentDefaultMaxCostCNY * xjAgentQuotaPerCNY))
	}
	if msg := xjAgentTeamQuotaBlocked(project); msg != "" {
		return nil, &xjAgentGitTaskSkipError{Reason: msg}
	}
	mode, ok := xjAgentNormalizePermissionMode(h.PermissionMode)
	if !ok {
		mode = "build"
	}
	title := fmt.Sprintf("[Git] %s #%d %s", h.Repo, ev.Number, strings.TrimSpace(ev.Title))
	if strings.TrimSpace(ev.Title) == "" {
		title = fmt.Sprintf("[Git] %s #%d", h.Repo, ev.Number)
	}
	title = xjAgentTruncateRunes(title, 40)
	now := common.GetTimestamp()
	quotaBefore, _ := model.GetUserQuota(h.UserId, true)
	priority := 1
	maxSteps := xjAgentPaidMaxSteps
	if isFree {
		priority = 0
		maxSteps = xjAgentFreeMaxSteps
	}
	route := xjAgentResolveRoute(h.Model, h.Group, prompt, est.EstSteps, isFree, false)
	xjAgentProjectBranchOpsMu.Lock()
	setup, berr := xjAgentSetupTaskBranch(project, "")
	if berr != nil {
		xjAgentProjectBranchOpsMu.Unlock()
		return nil, &xjAgentGitTaskSkipError{Reason: berr.Error()}
	}
	task := &model.XjAgentTask{
		UserId:         h.UserId,
		Title:          title,
		Prompt:         prompt,
		Model:          h.Model,
		Group:          h.Group,
		RouteJson:      xjAgentRouteJSON(route),
		ProjectId:      project.Id,
		PermissionMode: mode,
		Status:         "queued",
		StepsJson:      "[]",
		QuotaBefore:    int64(quotaBefore),
		QuotaAfter:     int64(quotaBefore),
		MaxSteps:       maxSteps,
		MaxCostQuota:   maxCostQuota,
		Priority:       priority,
		QueueWeight:    xjAgentQueueWeightWebhook,
		Confirmed:      true,
		CreatedAt:      now,
		UpdatedAt:      now,
		LastProgressAt: now,
	}
	xjAgentApplyBranchFields(task, setup)
	activeLimit := model.XjAgentUserMaxActiveTasks(h.UserId)
	created, err := model.CreateXjAgentTaskWithActiveLimit(task, activeLimit)
	if err != nil {
		xjAgentCleanupPreparedBranch(project, setup)
		xjAgentProjectBranchOpsMu.Unlock()
		if errors.Is(err, model.ErrXjAgentDailyTaskLimit) {
			return nil, &xjAgentGitTaskSkipError{Reason: err.Error()}
		}
		return nil, err
	}
	if !created {
		xjAgentCleanupPreparedBranch(project, setup)
		xjAgentProjectBranchOpsMu.Unlock()
		return nil, &xjAgentGitTaskSkipError{Reason: fmt.Sprintf("最多同时保留 %d 个进行中的 Agent 任务，跳过本次触发", activeLimit)}
	}
	xjAgentProjectBranchOpsMu.Unlock()
	_ = model.UpdateXjAgentProject(project.Id, h.UserId, map[string]any{"last_task_at": now, "updated_at": now})
	tok, terr := xjAgentCreateTaskToken(task)
	if terr != nil {
		_ = model.UpdateXjAgentTask(task.Id, map[string]any{
			"status":      "failed",
			"error":       "创建任务令牌失败",
			"finished_at": now,
			"updated_at":  now,
		})
		return nil, errors.New("创建任务令牌失败")
	}
	_ = model.UpdateXjAgentTask(task.Id, map[string]any{"token_id": tok.Id})
	task.TokenId = tok.Id
	return task, nil
}

// XjAgentGitWebhook 接收 GitHub / GitLab / Gitee / GitCode 入站 Webhook。
func XjAgentGitWebhook(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	h, _ := model.GetXjAgentGitHook(id)
	if h == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Webhook 配置不存在"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
	if err != nil || len(body) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求体为空或过大"})
		return
	}
	if !xjAgentGitVerifySignature(h.Provider, h.Secret, c.Request, body) {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "Webhook 签名校验失败"})
		return
	}
	ev, perr := xjAgentGitParsePayload(h.Provider, c.Request.Header, body)
	if perr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": perr.Error()})
		return
	}
	now := common.GetTimestamp()
	deliveryId := strings.TrimSpace(c.GetHeader("X-GitHub-Delivery"))
	if deliveryId == "" {
		deliveryId = strings.TrimSpace(c.GetHeader("X-Gitlab-Event-UUID"))
	}
	if deliveryId == "" {
		deliveryId = strings.TrimSpace(c.GetHeader("X-Gitee-Timestamp"))
	}
	if deliveryId != "" {
		if dup, _ := model.FindRecentXjAgentGitEvent(h.Id, deliveryId, now-600); dup != nil {
			c.JSON(http.StatusOK, gin.H{"success": true, "duplicate": true, "event_id": dup.Id, "message": "重复投递已忽略"})
			return
		}
	}
	eventName := strings.TrimSpace(c.GetHeader("X-GitHub-Event"))
	if eventName == "" {
		eventName = strings.TrimSpace(c.GetHeader("X-Gitlab-Event"))
	}
	if eventName == "" {
		eventName = strings.TrimSpace(c.GetHeader("X-Gitee-Event"))
	}
	if eventName == "" {
		eventName = strings.TrimSpace(c.GetHeader("X-Gitcode-Event"))
	}
	if eventName == "" {
		eventName = ev.Kind
	}
	ge := &model.XjAgentGitEvent{
		HookId:      h.Id,
		UserId:      h.UserId,
		ProjectId:   h.ProjectId,
		Provider:    h.Provider,
		Event:       xjAgentTruncateRunes(eventName, 40),
		Action:      xjAgentTruncateRunes(ev.Action, 40),
		Repo:        h.Repo,
		IssueNumber: ev.Number,
		IsPR:        ev.IsPR,
		Actor:       xjAgentTruncateRunes(ev.Actor, 100),
		Title:       xjAgentTruncateRunes(ev.Title, 250),
		DeliveryId:  xjAgentTruncateRunes(deliveryId, 150),
		Status:      "received",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := model.CreateXjAgentGitEvent(ge); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "记录 Webhook 事件失败"})
		return
	}
	finishSkipped := func(reason string) {
		_ = model.UpdateXjAgentGitEvent(ge.Id, map[string]any{"status": "skipped", "message": reason, "updated_at": common.GetTimestamp()})
		c.JSON(http.StatusOK, gin.H{"success": true, "ignored": true, "reason": reason, "event_id": ge.Id})
	}
	if !h.Enabled {
		finishSkipped("仓库自动化配置已停用")
		return
	}
	if ev.Repo != "" && !strings.EqualFold(ev.Repo, h.Repo) {
		finishSkipped("Webhook 仓库与配置不一致：" + ev.Repo)
		return
	}
	if ev.Number <= 0 {
		finishSkipped("事件缺少 Issue/PR 编号")
		return
	}
	if h.AutoReview && ev.Kind == "pr" && xjAgentReviewShouldTriggerAction(ev.Action) {
		if h.Provider != "github" && h.Provider != "gitlab" {
			finishSkipped("自动审查目前仅支持 GitHub / GitLab")
			return
		}
		review, task, rerr := xjAgentReviewLaunch(h.UserId, h, ev.Number, ev.Title, ev.Action, ge.Id, "", "", 0)
		if rerr != nil {
			var active *xjAgentReviewActiveError
			if errors.As(rerr, &active) {
				_ = model.UpdateXjAgentGitEvent(ge.Id, map[string]any{
					"status": "skipped", "message": "该 PR 已有自动审查正在进行中",
					"updated_at": common.GetTimestamp(),
				})
				c.JSON(http.StatusOK, gin.H{"success": true, "ignored": true, "duplicate": true, "review_id": active.ReviewId, "message": "该 PR 已有自动审查正在进行中"})
				return
			}
			var skip *xjAgentGitTaskSkipError
			if errors.As(rerr, &skip) {
				finishSkipped("自动审查未发起：" + skip.Reason)
				return
			}
			_ = model.UpdateXjAgentGitEvent(ge.Id, map[string]any{
				"status": "failed", "message": xjAgentTruncateRunes("自动审查未发起："+rerr.Error(), 500),
				"updated_at": common.GetTimestamp(),
			})
			payload := gin.H{"success": false, "message": "自动审查未发起：" + rerr.Error()}
			if review != nil {
				payload["review_id"] = review.Id
			}
			c.JSON(http.StatusBadGateway, payload)
			return
		}
		_ = model.UpdateXjAgentGitEvent(ge.Id, map[string]any{
			"task_id": task.Id, "status": "review_running",
			"message": "PR 自动审查已触发，完成后回评到 PR/MR", "updated_at": common.GetTimestamp(),
		})
		c.JSON(http.StatusOK, gin.H{
			"success": true, "triggered": true, "task_id": task.Id, "event_id": ge.Id,
			"review_id": review.Id, "message": "已创建 PR 自动审查任务",
		})
		return
	}
	triggered, reason := xjAgentGitTriggerDecision(ev, h.TriggerLabel, h.TriggerMention)
	if !triggered {
		finishSkipped(reason)
		return
	}
	prompt := xjAgentGitBuildPrompt(h, ev)
	task, terr := xjAgentCreateGitTask(h, ev, prompt)
	if terr != nil {
		var skip *xjAgentGitTaskSkipError
		if errors.As(terr, &skip) {
			finishSkipped(skip.Reason)
			return
		}
		_ = model.UpdateXjAgentGitEvent(ge.Id, map[string]any{"status": "failed", "message": xjAgentTruncateRunes(terr.Error(), 500), "updated_at": common.GetTimestamp()})
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "创建 Agent 任务失败：" + terr.Error()})
		return
	}
	_ = model.UpdateXjAgentGitEvent(ge.Id, map[string]any{
		"task_id": task.Id, "status": "triggered", "message": reason, "updated_at": common.GetTimestamp(),
	})
	go xjAgentGitWatchTask(ge.Id, task.Id)
	c.JSON(http.StatusOK, gin.H{
		"success": true, "triggered": true, "task_id": task.Id, "event_id": ge.Id,
		"message": "已创建 Agent 任务", "reason": reason,
	})
}

func xjAgentGitWatchTask(eventId, taskId int) {
	deadline := time.Now().Add(2 * time.Hour)
	interval := 2 * time.Second
	for time.Now().Before(deadline) {
		task, err := model.GetXjAgentTaskById(taskId)
		if err == nil && task != nil {
			switch task.Status {
			case "done", "failed", "stopped":
				xjAgentGitWriteback(eventId, task)
				return
			}
		}
		time.Sleep(interval)
		if interval < 10*time.Second {
			interval += time.Second
		}
	}
	_ = model.UpdateXjAgentGitEvent(eventId, map[string]any{
		"message": "等待任务结束超时，未执行自动回评", "comment_checked": true, "updated_at": common.GetTimestamp(),
	})
}

func xjAgentGitWriteback(eventId int, task *model.XjAgentTask) {
	ev, _ := model.GetXjAgentGitEvent(eventId)
	if ev == nil {
		return
	}
	now := common.GetTimestamp()
	h, _ := model.GetXjAgentGitHook(ev.HookId)
	if h == nil || !h.Enabled || !h.AutoComment || ev.IssueNumber <= 0 {
		_ = model.UpdateXjAgentGitEvent(eventId, map[string]any{"comment_checked": true, "updated_at": now})
		return
	}
	if strings.TrimSpace(h.AccessToken) == "" {
		_ = model.UpdateXjAgentGitEvent(eventId, map[string]any{
			"status": "done", "message": "任务已结束（未配置访问令牌，跳过自动回评）",
			"comment_checked": true, "updated_at": now,
		})
		return
	}
	if h.Provider == "gitcode" {
		_ = model.UpdateXjAgentGitEvent(eventId, map[string]any{
			"status": "done", "message": "任务已结束（GitCode 暂不支持自动回评，仅触发任务）",
			"comment_checked": true, "updated_at": now,
		})
		return
	}
	comment := xjAgentGitCommentText(ev, task)
	err := xjAgentGitPostComment(h, ev, comment)
	if err != nil {
		_ = model.UpdateXjAgentGitEvent(eventId, map[string]any{
			"status": "comment_failed", "message": "任务已结束，回评失败：" + xjAgentTruncateRunes(err.Error(), 300),
			"comment_checked": true, "updated_at": common.GetTimestamp(),
		})
		return
	}
	_ = model.UpdateXjAgentGitEvent(eventId, map[string]any{
		"status": "comment_posted", "message": "任务已结束并已回评到 Issue/PR",
		"comment_posted": true, "comment_checked": true, "updated_at": common.GetTimestamp(),
	})
}

func xjAgentGitCommentText(ev *model.XjAgentGitEvent, task *model.XjAgentTask) string {
	head := fmt.Sprintf("🤖 **Astra Agent** 已完成任务 #%d（状态：%s）\n\n", task.Id, task.Status)
	if task.Status == "done" {
		text := strings.TrimSpace(task.Result)
		if text == "" {
			text = "任务已完成，但没有返回文字结论。"
		}
		return head + xjAgentTruncateRunes(text, 2500)
	}
	msg := strings.TrimSpace(task.Error)
	if msg == "" {
		msg = "任务未成功完成。"
	}
	return head + "任务未成功完成：" + xjAgentTruncateRunes(msg, 1500)
}

func xjAgentGitPostComment(h *model.XjAgentGitHook, ev *model.XjAgentGitEvent, comment string) error {
	base := strings.TrimRight(strings.TrimSpace(h.APIBase), "/")
	repo := strings.Trim(strings.TrimSpace(h.Repo), "/")
	kind := "issues"
	if ev.IsPR {
		kind = "pull"
	}
	endpoint := ""
	payload := map[string]any{"body": comment}
	headers := map[string]string{"Content-Type": "application/json", "User-Agent": "astra-agent-webhook"}
	switch h.Provider {
	case "github":
		if base == "" {
			base = "https://api.github.com"
		}
		endpoint = fmt.Sprintf("%s/repos/%s/issues/%d/comments", base, repo, ev.IssueNumber)
		headers["Authorization"] = "Bearer " + h.AccessToken
		headers["Accept"] = "application/vnd.github+json"
		headers["X-GitHub-Api-Version"] = "2022-11-28"
	case "gitlab":
		if base == "" {
			base = "https://gitlab.com"
		}
		if ev.IsPR {
			kind = "merge_requests"
		} else {
			kind = "issues"
		}
		endpoint = fmt.Sprintf("%s/api/v4/projects/%s/%s/%d/notes", base, url.PathEscape(repo), kind, ev.IssueNumber)
		headers["PRIVATE-TOKEN"] = h.AccessToken
	case "gitee":
		if base == "" {
			base = "https://gitee.com"
		}
		endpoint = fmt.Sprintf("%s/api/v5/repos/%s/issues/%d/comments?access_token=%s", base, repo, ev.IssueNumber, url.QueryEscape(h.AccessToken))
	default:
		return fmt.Errorf("平台 %s 暂不支持自动回评", h.Provider)
	}
	raw, _ := json.Marshal(payload)
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("远端返回 HTTP %d：%s", resp.StatusCode, xjAgentTruncateRunes(strings.TrimSpace(string(respBody)), 200))
	}
	return nil
}

// ---------- 用户出站 Webhook ----------

func xjAgentWebhookDTO(w *model.XjAgentWebhook, maskSecret bool) gin.H {
	secret := w.Secret
	if maskSecret {
		secret = xjSecretMask
	}
	return gin.H{
		"id": w.Id, "name": w.Name, "url": w.URL, "secret": secret,
		"events": w.Events, "enabled": w.Enabled,
		"created_at": w.CreatedAt, "updated_at": w.UpdatedAt,
	}
}

func xjAgentNormalizeWebhookEvents(raw string) (string, bool) {
	allowed := map[string]bool{}
	for _, e := range xjAgentWebhookAllowedEvents {
		allowed[e] = true
	}
	seen := map[string]bool{}
	var out []string
	for _, p := range strings.Split(raw, ",") {
		e := strings.ToLower(strings.TrimSpace(p))
		if e == "" {
			continue
		}
		if !allowed[e] {
			return "", false
		}
		if !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	if len(out) == 0 {
		out = append(out, xjAgentWebhookAllowedEvents...)
	}
	return strings.Join(out, ","), true
}

func XjAgentListWebhooks(c *gin.Context) {
	userId := c.GetInt("id")
	list, err := model.ListXjAgentWebhooks(userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取 Webhook 失败"})
		return
	}
	items := make([]gin.H, 0, len(list))
	for _, w := range list {
		items = append(items, xjAgentWebhookDTO(w, true))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

func XjAgentCreateWebhook(c *gin.Context) {
	userId := c.GetInt("id")
	var req struct {
		Name    string `json:"name"`
		URL     string `json:"url"`
		Secret  string `json:"secret"`
		Events  string `json:"events"`
		Enabled *bool  `json:"enabled"`
	}
	if err := xjAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": xjAgentBindErrorMessage(err)})
		return
	}
	u := strings.TrimSpace(req.URL)
	if !xjAgentValidHTTPURL(u) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "回调地址必须是 http/https 开头的合法地址"})
		return
	}
	if len(u) > 700 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "回调地址过长"})
		return
	}
	events, ok := xjAgentNormalizeWebhookEvents(req.Events)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "事件仅支持 task.done / task.failed / task.stopped / task.waiting_approval"})
		return
	}
	secret := strings.TrimSpace(req.Secret)
	if secret == "" {
		secret = "whsec_" + xjAgentRandomHex(24)
	}
	if len(secret) > 200 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "签名密钥不能超过 200 个字符"})
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "任务回调"
	}
	if utf8.RuneCountInString(name) > 80 {
		name = string([]rune(name)[:80])
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	now := common.GetTimestamp()
	w := &model.XjAgentWebhook{
		UserId: userId, Name: name, URL: u, Secret: secret, Events: events, Enabled: enabled,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := model.CreateXjAgentWebhook(w); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "创建 Webhook 失败：" + err.Error()})
		return
	}
	w.Secret = secret
	c.JSON(http.StatusOK, gin.H{"success": true, "data": xjAgentWebhookDTO(w, false)})
}

func XjAgentUpdateWebhook(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	w, err := model.GetXjAgentWebhookOwned(id, userId)
	if err != nil || w == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Webhook 不存在"})
		return
	}
	var req struct {
		Name    string `json:"name"`
		URL     string `json:"url"`
		Events  string `json:"events"`
		Enabled *bool  `json:"enabled"`
	}
	if err := xjAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": xjAgentBindErrorMessage(err)})
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		w.Name = xjAgentTruncateRunes(strings.TrimSpace(req.Name), 80)
	}
	if strings.TrimSpace(req.URL) != "" {
		u := strings.TrimSpace(req.URL)
		if !xjAgentValidHTTPURL(u) || len(u) > 700 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "回调地址必须是 http/https 开头的合法地址"})
			return
		}
		w.URL = u
	}
	if strings.TrimSpace(req.Events) != "" {
		events, ok := xjAgentNormalizeWebhookEvents(req.Events)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "包含不支持的事件类型"})
			return
		}
		w.Events = events
	}
	if req.Enabled != nil {
		w.Enabled = *req.Enabled
	}
	w.UpdatedAt = common.GetTimestamp()
	if err := model.UpdateXjAgentWebhook(w); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存 Webhook 失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": xjAgentWebhookDTO(w, true)})
}

func XjAgentRotateWebhookSecret(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	w, err := model.GetXjAgentWebhookOwned(id, userId)
	if err != nil || w == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Webhook 不存在"})
		return
	}
	newSecret := "whsec_" + xjAgentRandomHex(24)
	w.Secret = newSecret
	w.UpdatedAt = common.GetTimestamp()
	if err := model.UpdateXjAgentWebhook(w); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "刷新密钥失败"})
		return
	}
	w.Secret = newSecret
	c.JSON(http.StatusOK, gin.H{"success": true, "data": xjAgentWebhookDTO(w, false)})
}

func XjAgentDeleteWebhook(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	ok, err := model.DeleteXjAgentWebhook(id, userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "删除失败"})
		return
	}
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Webhook 不存在"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"deleted": true}})
}

func XjAgentTestWebhook(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	w, err := model.GetXjAgentWebhookOwned(id, userId)
	if err != nil || w == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "Webhook 不存在"})
		return
	}
	payload, _ := json.Marshal(gin.H{
		"event": "webhook.test", "task_id": 0, "message": "这是一条来自Astra Agent 的测试回调",
		"created_at": common.GetTimestamp(),
	})
	status, code, body, serr := xjAgentSendWebhook(w, "webhook.test", 0, payload)
	if serr != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "测试回调失败：" + serr.Error(), "data": gin.H{"status": status, "response_code": code, "response_body": body}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "测试回调成功", "data": gin.H{"status": status, "response_code": code, "response_body": body}})
}

func XjAgentListWebhookDeliveries(c *gin.Context) {
	userId := c.GetInt("id")
	webhookId, _ := strconv.Atoi(c.Query("webhook_id"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	list, err := model.ListXjAgentWebhookDeliveries(userId, webhookId, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取回调记录失败"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": list})
}

func xjAgentWebhookSubscribed(events, want string) bool {
	for _, p := range strings.Split(events, ",") {
		if strings.TrimSpace(p) == want {
			return true
		}
	}
	return false
}

func xjAgentTaskEventPayload(taskId int, event string, extra map[string]any) []byte {
	payload := gin.H{"event": event, "task_id": taskId, "timestamp": common.GetTimestamp()}
	if extra != nil {
		for k, v := range extra {
			payload[k] = v
		}
	}
	if taskId > 0 {
		if t, _ := model.GetXjAgentTaskById(taskId); t != nil {
			payload["task"] = gin.H{
				"id": t.Id, "title": t.Title, "status": t.Status, "model": t.Model, "group": t.Group,
				"permission_mode": t.PermissionMode, "project_id": t.ProjectId,
				"result": xjAgentTruncateRunes(t.Result, 6000), "error": t.Error,
				"cost_quota": t.CostQuota, "step_count": t.StepCount,
				"created_at": t.CreatedAt, "updated_at": t.UpdatedAt, "finished_at": t.FinishedAt,
			}
		}
	}
	raw, _ := json.Marshal(payload)
	return raw
}

// xjAgentDispatchUserWebhooks 在任务状态变化时异步入队用户级出站 Webhook。
func xjAgentDispatchUserWebhooks(userId, taskId int, event string, extra map[string]any) {
	if userId <= 0 || taskId <= 0 {
		return
	}
	// 站内通知中心与出站 Webhook 并行记录，不依赖用户是否配置 Webhook。
	xjNotifyTaskEventInApp(userId, taskId, event, extra)
	hooks, err := model.ListEnabledXjAgentWebhooksForUser(userId)
	if err != nil || len(hooks) == 0 {
		return
	}
	payload := xjAgentTaskEventPayload(taskId, event, extra)
	now := common.GetTimestamp()
	for _, w := range hooks {
		if !xjAgentWebhookSubscribed(w.Events, event) {
			continue
		}
		d := &model.XjAgentWebhookDelivery{
			WebhookId: w.Id, UserId: userId, TaskId: taskId, Event: event,
			PayloadJson: string(payload), Status: "pending", CreatedAt: now, UpdatedAt: now,
		}
		if err := model.CreateXjAgentWebhookDelivery(d); err == nil {
			go xjAgentRunWebhookDelivery(d.Id)
		}
	}
}

func xjAgentSendWebhook(w *model.XjAgentWebhook, event string, deliveryId int, payload []byte) (status string, code int, body string, err error) {
	mac := hmac.New(sha256.New, []byte(w.Secret))
	_, _ = mac.Write(payload)
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	req, e := http.NewRequest(http.MethodPost, w.URL, bytes.NewReader(payload))
	if e != nil {
		return "failed", 0, "", e
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("User-Agent", "astra-agent-webhook/1.0")
	req.Header.Set("X-XJ-Event", event)
	req.Header.Set("X-XJ-Delivery", strconv.Itoa(deliveryId))
	req.Header.Set("X-XJ-Signature", sig)
	client := &http.Client{Timeout: 10 * time.Second}
	resp, e := client.Do(req)
	if e != nil {
		return "retrying", 0, "", e
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	text := xjAgentTruncateRunes(strings.TrimSpace(string(rb)), 400)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "retrying", resp.StatusCode, text, fmt.Errorf("远端返回 HTTP %d", resp.StatusCode)
	}
	return "success", resp.StatusCode, text, nil
}

func xjAgentRunWebhookDelivery(deliveryId int) {
	d, err := model.GetXjAgentWebhookDelivery(deliveryId)
	if err != nil || d == nil || d.Status == "success" {
		return
	}
	w, _ := model.GetXjAgentWebhookOwned(d.WebhookId, d.UserId)
	if w == nil || !w.Enabled {
		_ = model.UpdateXjAgentWebhookDelivery(d.Id, map[string]any{
			"status": "failed", "error": "Webhook 已删除或停用", "updated_at": common.GetTimestamp(),
		})
		return
	}
	payload := []byte(d.PayloadJson)
	backoff := []time.Duration{0, 1 * time.Second, 3 * time.Second}
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			time.Sleep(backoff[attempt])
		}
		now := common.GetTimestamp()
		_ = model.UpdateXjAgentWebhookDelivery(d.Id, map[string]any{
			"status": "retrying", "attempts": d.Attempts + attempt + 1, "updated_at": now,
		})
		status, code, body, serr := xjAgentSendWebhook(w, d.Event, d.Id, payload)
		fields := map[string]any{
			"status": status, "attempts": d.Attempts + attempt + 1, "response_code": code,
			"response_body": xjAgentTruncateRunes(body, 400), "updated_at": common.GetTimestamp(),
		}
		if serr != nil {
			fields["error"] = xjAgentTruncateRunes(serr.Error(), 400)
		} else {
			fields["error"] = ""
		}
		_ = model.UpdateXjAgentWebhookDelivery(d.Id, fields)
		if serr == nil {
			return
		}
	}
}

// xjAgentResumeP7Work 在服务启动时恢复进程退出前未完成的回评与回调重试。
func xjAgentResumeP7Work() {
	xjAgentReviewResumePending()
	events, _ := model.ListTriggeredGitEventsForWriteback()
	for _, ev := range events {
		if ev.TaskId > 0 {
			go xjAgentGitWatchTask(ev.Id, ev.TaskId)
		}
	}
	deliveries, _ := model.ListRetryableWebhookDeliveries()
	for _, d := range deliveries {
		if d.Attempts >= 3 {
			_ = model.UpdateXjAgentWebhookDelivery(d.Id, map[string]any{
				"status": "failed", "error": "重试次数已用完", "updated_at": common.GetTimestamp(),
			})
			continue
		}
		go xjAgentRunWebhookDelivery(d.Id)
	}
}
