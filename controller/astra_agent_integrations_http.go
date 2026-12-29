package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

const astraSecretMask = "••••••"

var astraAgentMCPServerNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,39}$`)

func astraAgentMCPServerFromRow(row *model.AstraAgentMCPServer) astraAgentMCPServer {
	if row == nil {
		return astraAgentMCPServer{}
	}
	srv := astraAgentMCPServer{
		Name:    strings.TrimSpace(row.Name),
		Enabled: row.Enabled,
		URL:     strings.TrimSpace(row.URL),
		Command: strings.TrimSpace(row.Command),
	}
	if strings.TrimSpace(row.ArgsJson) != "" {
		_ = json.Unmarshal([]byte(row.ArgsJson), &srv.Args)
	}
	if strings.TrimSpace(row.EnvJson) != "" {
		_ = json.Unmarshal([]byte(row.EnvJson), &srv.Env)
	}
	if strings.TrimSpace(row.HeadersJson) != "" {
		_ = json.Unmarshal([]byte(row.HeadersJson), &srv.Headers)
	}
	if strings.TrimSpace(row.OAuthJson) != "" {
		var oa astraAgentMCPOAuth
		if json.Unmarshal([]byte(row.OAuthJson), &oa) == nil {
			srv.OAuth = &oa
		}
	}
	return srv
}

func astraAgentMaskMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		if strings.TrimSpace(v) != "" {
			out[k] = astraSecretMask
		} else {
			out[k] = ""
		}
	}
	return out
}

func astraAgentMaskOAuth(o *astraAgentMCPOAuth) *astraAgentMCPOAuth {
	if o == nil {
		return nil
	}
	cp := *o
	if strings.TrimSpace(cp.ClientSecret) != "" {
		cp.ClientSecret = astraSecretMask
	}
	if strings.TrimSpace(cp.RefreshToken) != "" {
		cp.RefreshToken = astraSecretMask
	}
	return &cp
}

func astraAgentMCPToolCountForServer(serverName string) int {
	astraAgentExtMu.RLock()
	defer astraAgentExtMu.RUnlock()
	count := 0
	for _, meta := range astraAgentMCPMeta {
		if meta.Server.Name == serverName {
			count++
		}
	}
	return count
}

func astraAgentMCPAdminServerDTO(srv astraAgentMCPServer, source string, enabled bool, updatedAt int64) gin.H {
	dt := gin.H{
		"name":        srv.Name,
		"source":      source,
		"enabled":     enabled,
		"url":         srv.URL,
		"command":     srv.Command,
		"args":        srv.Args,
		"env":         astraAgentMaskMap(srv.Env),
		"headers":     astraAgentMaskMap(srv.Headers),
		"oauth":       astraAgentMaskOAuth(srv.OAuth),
		"updated_at":  updatedAt,
		"tools_count": astraAgentMCPToolCountForServer(srv.Name),
	}
	astraAgentExtMu.RLock()
	loadErr := astraAgentMCPLoadErrors[srv.Name]
	_, configured := astraAgentMCPServers[srv.Name]
	astraAgentExtMu.RUnlock()
	dt["load_error"] = loadErr
	if configured {
		dt["oauth_status"] = astraAgentMCPOAuthStatus(srv.Name)
	} else {
		dt["oauth_status"] = gin.H{
			"exists":     false,
			"configured": srv.OAuth != nil,
			"auth_code":  srv.OAuth != nil && astraAgentMCPOAuthUsesAuthCode(srv.OAuth),
			"authorized": false,
		}
	}
	return dt
}

func astraAgentMCPAdminListDTOs() []gin.H {
	combined := map[string]struct {
		srv       astraAgentMCPServer
		source    string
		enabled   bool
		updatedAt int64
	}{}
	for _, raw := range astraAgentMCPConfigFromEnv() {
		srv, ok := astraAgentMCPNormalizeServer(raw)
		if !ok {
			continue
		}
		srv.Enabled = true
		combined[srv.Name] = struct {
			srv       astraAgentMCPServer
			source    string
			enabled   bool
			updatedAt int64
		}{srv: srv, source: "env", enabled: true}
	}
	rows, _ := model.ListAstraAgentMCPServers()
	for _, row := range rows {
		if row == nil {
			continue
		}
		srv, ok := astraAgentMCPNormalizeServer(astraAgentMCPServerFromRow(row))
		if !ok {
			continue
		}
		srv.Enabled = row.Enabled
		combined[srv.Name] = struct {
			srv       astraAgentMCPServer
			source    string
			enabled   bool
			updatedAt int64
		}{srv: srv, source: "db", enabled: row.Enabled, updatedAt: row.UpdatedAt}
	}
	names := make([]string, 0, len(combined))
	for name := range combined {
		names = append(names, name)
	}
	sort.Strings(names)
	items := make([]gin.H, 0, len(names))
	for _, name := range names {
		ent := combined[name]
		items = append(items, astraAgentMCPAdminServerDTO(ent.srv, ent.source, ent.enabled, ent.updatedAt))
	}
	return items
}

// AstraAgentAdminListMCPServers 列出环境变量与数据库中的全部 MCP 服务（密钥打码）。
func AstraAgentAdminListMCPServers(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": astraAgentMCPAdminListDTOs()}})
}

func astraAgentValidHTTPURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func astraAgentPreserveMaskedMap(in map[string]string, old map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range in {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if v == astraSecretMask {
			if oldVal, ok := old[k]; ok {
				out[k] = oldVal
			}
			continue
		}
		out[k] = v
	}
	return out
}

// AstraAgentAdminSaveMCPServer 新建或更新数据库 MCP 服务配置并热重载工具注册表。
func AstraAgentAdminSaveMCPServer(c *gin.Context) {
	var req struct {
		Name    string              `json:"name"`
		Enabled *bool               `json:"enabled"`
		URL     string              `json:"url"`
		Command string              `json:"command"`
		Args    []string            `json:"args"`
		Env     map[string]string   `json:"env"`
		Headers map[string]string   `json:"headers"`
		OAuth   *astraAgentMCPOAuth `json:"oauth"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求格式错误"})
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.URL = strings.TrimSpace(req.URL)
	req.Command = strings.TrimSpace(req.Command)
	if !astraAgentMCPServerNameRe.MatchString(req.Name) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "服务名称只能使用 1-40 位字母、数字、点、下划线或短横线"})
		return
	}
	if (req.URL == "" && req.Command == "") || (req.URL != "" && req.Command != "") {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "HTTP 地址与 stdio 命令必须二选一"})
		return
	}
	if req.URL != "" && !astraAgentValidHTTPURL(req.URL) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "MCP 地址必须是 http 或 https URL"})
		return
	}
	if req.Command != "" && (strings.ContainsRune(req.Command, 0) || len(req.Command) > 300) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "stdio 命令无效"})
		return
	}
	if len(req.Args) > 40 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "参数最多 40 个"})
		return
	}
	if len(req.Env) > 40 || len(req.Headers) > 40 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "环境变量与请求头各最多 40 项"})
		return
	}
	if req.OAuth != nil {
		if req.URL == "" {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "stdio 服务不支持 OAuth 配置"})
			return
		}
		o := req.OAuth
		for _, raw := range []string{o.TokenURL, o.DiscoveryURL, o.AuthorizationURL, o.RedirectURI} {
			if strings.TrimSpace(raw) != "" && !astraAgentValidHTTPURL(raw) {
				c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "OAuth URL 必须是 http 或 https"})
				return
			}
		}
	}
	existing, err := model.GetAstraAgentMCPServerByName(req.Name)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取 MCP 配置失败"})
		return
	}
	var oldSrv astraAgentMCPServer
	if existing != nil {
		oldSrv = astraAgentMCPServerFromRow(existing)
	}
	req.Env = astraAgentPreserveMaskedMap(req.Env, oldSrv.Env)
	req.Headers = astraAgentPreserveMaskedMap(req.Headers, oldSrv.Headers)
	if req.OAuth != nil && oldSrv.OAuth != nil {
		if req.OAuth.ClientSecret == astraSecretMask {
			req.OAuth.ClientSecret = oldSrv.OAuth.ClientSecret
		}
		if req.OAuth.RefreshToken == astraSecretMask {
			req.OAuth.RefreshToken = oldSrv.OAuth.RefreshToken
		}
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	argsJSON, _ := json.Marshal(req.Args)
	envJSON, _ := json.Marshal(req.Env)
	headersJSON, _ := json.Marshal(req.Headers)
	oauthJSON := ""
	if req.OAuth != nil {
		b, _ := json.Marshal(req.OAuth)
		oauthJSON = string(b)
	}
	row := &model.AstraAgentMCPServer{
		Name:        req.Name,
		Enabled:     enabled,
		URL:         req.URL,
		Command:     req.Command,
		ArgsJson:    string(argsJSON),
		EnvJson:     string(envJSON),
		HeadersJson: string(headersJSON),
		OAuthJson:   oauthJSON,
	}
	if _, err := model.SaveAstraAgentMCPServer(row); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存 MCP 配置失败：" + err.Error()})
		return
	}
	astraAgentReloadMCPExtensions()
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "MCP 配置已保存并重载", "data": gin.H{"items": astraAgentMCPAdminListDTOs()}})
}

// AstraAgentAdminDeleteMCPServer 删除数据库 MCP 服务配置。
func AstraAgentAdminDeleteMCPServer(c *gin.Context) {
	name := strings.TrimSpace(c.Param("name"))
	if name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "缺少服务名称"})
		return
	}
	deleted, err := model.DeleteAstraAgentMCPServer(name)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "删除 MCP 配置失败"})
		return
	}
	if !deleted {
		for _, srv := range astraAgentMCPConfigFromEnv() {
			if strings.EqualFold(strings.TrimSpace(srv.Name), name) {
				c.JSON(http.StatusConflict, gin.H{"success": false, "message": "该服务来自环境变量配置，请在环境变量中移除"})
				return
			}
		}
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "MCP 服务不存在"})
		return
	}
	astraAgentReloadMCPExtensions()
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "MCP 配置已删除并重载", "data": gin.H{"items": astraAgentMCPAdminListDTOs()}})
}

func astraAgentFindMCPConfig(name string) (astraAgentMCPServer, bool) {
	if row, _ := model.GetAstraAgentMCPServerByName(name); row != nil {
		srv, ok := astraAgentMCPNormalizeServer(astraAgentMCPServerFromRow(row))
		srv.Enabled = row.Enabled
		return srv, ok
	}
	for _, raw := range astraAgentMCPConfigFromEnv() {
		if strings.EqualFold(strings.TrimSpace(raw.Name), name) {
			srv, ok := astraAgentMCPNormalizeServer(raw)
			srv.Enabled = true
			return srv, ok
		}
	}
	return astraAgentMCPServer{}, false
}

// AstraAgentAdminTestMCPServer 测试 MCP 服务连通性与工具列表。
func AstraAgentAdminTestMCPServer(c *gin.Context) {
	name := strings.TrimSpace(c.Param("name"))
	srv, ok := astraAgentFindMCPConfig(name)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "MCP 服务不存在"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	tools, err := astraAgentMCPListTools(ctx, srv)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"data": gin.H{
				"ok":         false,
				"error":      err.Error(),
				"needs_auth": astraAgentMCPOAuthStatus(name)["needs_auth"],
			},
		})
		return
	}
	names := make([]string, 0, len(tools))
	for _, t := range tools {
		if len(names) >= 20 {
			break
		}
		names = append(names, t.Name)
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"ok":         true,
			"tool_count": len(tools),
			"tools":      names,
		},
	})
}

// AstraAgentAdminReloadMCP 手动重载 MCP 工具注册表。
func AstraAgentAdminReloadMCP(c *gin.Context) {
	astraAgentReloadMCPExtensions()
	astraAgentExtMu.RLock()
	servers := len(astraAgentMCPServers)
	tools := len(astraAgentMCPCatalog)
	errorsMap := make(map[string]string, len(astraAgentMCPLoadErrors))
	for k, v := range astraAgentMCPLoadErrors {
		errorsMap[k] = v
	}
	astraAgentExtMu.RUnlock()
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "MCP 配置已重载", "data": gin.H{
		"servers": servers, "tools": tools, "load_errors": errorsMap,
		"items": astraAgentMCPAdminListDTOs(),
	}})
}

func astraAgentNotifyChannelDTO(ch *model.AstraAgentNotifyChannel) gin.H {
	if ch == nil {
		return gin.H{}
	}
	hasSecret := strings.TrimSpace(ch.Secret) != ""
	secret := ""
	if hasSecret {
		secret = astraSecretMask
	}
	return gin.H{
		"id":         ch.Id,
		"name":       ch.Name,
		"type":       ch.Type,
		"url":        ch.URL,
		"secret":     secret,
		"has_secret": hasSecret,
		"enabled":    ch.Enabled,
		"created_at": ch.CreatedAt,
		"updated_at": ch.UpdatedAt,
	}
}

// AstraAgentAdminListNotifyChannels 列出通知通道。
func AstraAgentAdminListNotifyChannels(c *gin.Context) {
	rows, err := model.ListAstraAgentNotifyChannels()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取通知通道失败"})
		return
	}
	items := make([]gin.H, 0, len(rows))
	for _, row := range rows {
		items = append(items, astraAgentNotifyChannelDTO(row))
	}
	envCount := 0
	if raw := strings.TrimSpace(common.AgentEnv("ASTRA_AGENT_NOTIFY_CHANNELS")); raw != "" {
		var chs []astraAgentNotifyChannel
		if json.Unmarshal([]byte(raw), &chs) == nil {
			envCount += len(chs)
		}
	}
	if strings.TrimSpace(common.AgentEnv("ASTRA_AGENT_APPROVAL_WEBHOOK")) != "" {
		envCount++
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"items": items, "env_count": envCount,
	}})
}

// AstraAgentAdminSaveNotifyChannel 新建或更新通知通道。
func AstraAgentAdminSaveNotifyChannel(c *gin.Context) {
	var req struct {
		Id      int    `json:"id"`
		Name    string `json:"name"`
		Type    string `json:"type"`
		URL     string `json:"url"`
		Secret  string `json:"secret"`
		Enabled *bool  `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求格式错误"})
		return
	}
	req.Type = strings.ToLower(strings.TrimSpace(req.Type))
	req.URL = strings.TrimSpace(req.URL)
	req.Name = strings.TrimSpace(req.Name)
	switch req.Type {
	case "webhook", "feishu", "wecom", "dingtalk":
		if !astraAgentValidHTTPURL(req.URL) {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "通知地址必须是 http 或 https URL"})
			return
		}
	case "email":
		normalized, ok := astraAgentNormalizeEmailList(req.URL)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "邮件通道请填写收件人邮箱（最多 10 个，分号/逗号分隔）"})
			return
		}
		req.URL = normalized
	default:
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "通道类型只支持 webhook / feishu / wecom / dingtalk / email"})
		return
	}
	if len([]rune(req.Name)) > 80 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "名称最多 80 个字符"})
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	row := &model.AstraAgentNotifyChannel{Id: req.Id, Name: req.Name, Type: req.Type, URL: req.URL, Secret: req.Secret, Enabled: enabled}
	if req.Id > 0 {
		existing, err := model.GetAstraAgentNotifyChannel(req.Id)
		if err != nil || existing == nil {
			c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "通知通道不存在"})
			return
		}
		if strings.TrimSpace(req.Secret) == "" || req.Secret == astraSecretMask {
			row.Secret = existing.Secret
		}
	}
	if _, err := model.SaveAstraAgentNotifyChannel(row); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存通知通道失败：" + err.Error()})
		return
	}
	rows, _ := model.ListAstraAgentNotifyChannels()
	items := make([]gin.H, 0, len(rows))
	for _, item := range rows {
		items = append(items, astraAgentNotifyChannelDTO(item))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "通知通道已保存", "data": gin.H{"items": items}})
}

// AstraAgentAdminDeleteNotifyChannel 删除通知通道。
func AstraAgentAdminDeleteNotifyChannel(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "通道编号无效"})
		return
	}
	deleted, err := model.DeleteAstraAgentNotifyChannel(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "删除通知通道失败"})
		return
	}
	if !deleted {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "通知通道不存在"})
		return
	}
	rows, _ := model.ListAstraAgentNotifyChannels()
	items := make([]gin.H, 0, len(rows))
	for _, item := range rows {
		items = append(items, astraAgentNotifyChannelDTO(item))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "通知通道已删除", "data": gin.H{"items": items}})
}

// AstraAgentAdminTestNotifyChannel 向已保存或临时填写的通知通道发送测试消息。
func AstraAgentAdminTestNotifyChannel(c *gin.Context) {
	var req struct {
		Id     int    `json:"id"`
		Type   string `json:"type"`
		URL    string `json:"url"`
		Secret string `json:"secret"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求格式错误"})
		return
	}
	ch := astraAgentNotifyChannel{Type: strings.ToLower(strings.TrimSpace(req.Type)), URL: strings.TrimSpace(req.URL), Secret: req.Secret}
	if req.Id > 0 {
		row, err := model.GetAstraAgentNotifyChannel(req.Id)
		if err != nil || row == nil {
			c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "通知通道不存在"})
			return
		}
		ch = astraAgentNotifyChannel{Type: row.Type, URL: row.URL, Secret: row.Secret}
	} else if ch.Secret == astraSecretMask {
		ch.Secret = ""
	}
	switch ch.Type {
	case "webhook", "feishu", "wecom", "dingtalk":
		if !astraAgentValidHTTPURL(ch.URL) {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "通知地址必须是 http 或 https URL"})
			return
		}
	case "email":
		normalized, ok := astraAgentNormalizeEmailList(ch.URL)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "邮件通道收件人地址无效"})
			return
		}
		ch.URL = normalized
	default:
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "通道类型无效"})
		return
	}
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("ASTRA_PUBLIC_BASE_URL")), "/")
	if base == "" {
		base = "https://astra.badhope.top"
	}
	link := base + "/agent"
	task := &model.AstraAgentTask{Id: 0, Title: "通知通道连通性测试", Model: "-", Group: "-"}
	pa := &astraAgentPendingApproval{Step: 0, Action: "test_notify", Input: "{}", RequestedAt: time.Now().Unix()}
	payload := map[string]any{"type": "agent_notify_test", "title": task.Title, "link": link, "at": time.Now().Unix()}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	if err := astraAgentSendNotifyChannel(ctx, ch, payload, task, pa, link); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"ok": false, "error": err.Error()}})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"ok": true}})
}
