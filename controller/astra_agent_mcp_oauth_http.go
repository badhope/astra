package controller

import (
	"context"
	"html"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// AstraAgentMCPOAuthAdminList 列出已配置 MCP 服务的 OAuth 状态，不返回任何密钥或请求头。
func AstraAgentMCPOAuthAdminList(c *gin.Context) {
	astraAgentExtMu.RLock()
	names := make([]string, 0, len(astraAgentMCPServers))
	for name := range astraAgentMCPServers {
		names = append(names, name)
	}
	astraAgentExtMu.RUnlock()
	sort.Strings(names)
	items := make([]gin.H, 0, len(names))
	for _, name := range names {
		st := astraAgentMCPOAuthStatus(name)
		st["name"] = name
		items = append(items, st)
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"items": items}})
}

// AstraAgentMCPOAuthAdminStatus 查询单个 MCP 服务 OAuth 状态。
func AstraAgentMCPOAuthAdminStatus(c *gin.Context) {
	server := strings.TrimSpace(c.Param("server"))
	st := astraAgentMCPOAuthStatus(server)
	if exists, _ := st["exists"].(bool); !exists {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "MCP 服务不存在"})
		return
	}
	st["name"] = server
	c.JSON(http.StatusOK, gin.H{"success": true, "data": st})
}

// AstraAgentMCPOAuthAdminStart 生成 OAuth 授权码 + PKCE 授权链接。
func AstraAgentMCPOAuthAdminStart(c *gin.Context) {
	server := strings.TrimSpace(c.Param("server"))
	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	authURL, state, err := astraAgentMCPOAuthStart(ctx, server)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"server":        server,
			"authorize_url": authURL,
			"state":         state,
			"expires_in":    600,
		},
	})
}

// AstraAgentMCPOAuthCallback 接收 OAuth 授权码回调，换取并保存令牌。
func AstraAgentMCPOAuthCallback(c *gin.Context) {
	render := func(ok bool, title, detail string) {
		status := http.StatusOK
		if !ok {
			status = http.StatusBadRequest
		}
		body := `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>` +
			html.EscapeString(title) + `</title><style>body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:#f6f7fb;color:#1f2329;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC","Microsoft YaHei",sans-serif}.box{max-width:440px;margin:24px;padding:32px;background:#fff;border:1px solid #e5e7eb;border-radius:20px;box-shadow:0 12px 40px rgba(15,23,42,.08)}h1{font-size:20px;margin:0 0 12px}p{font-size:14px;line-height:1.7;color:#4b5563;margin:0}</style></head><body><div class="box"><h1>` +
			html.EscapeString(title) + `</h1><p>` + html.EscapeString(detail) + `</p></div></body></html>`
		c.Data(status, "text/html; charset=utf-8", []byte(body))
	}
	if errCode := strings.TrimSpace(c.Query("error")); errCode != "" {
		render(false, "OAuth 授权未完成", "授权服务返回错误："+errCode+"，请返回管理端重新发起授权。")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	if err := astraAgentMCPOAuthComplete(ctx, c.Query("state"), c.Query("code")); err != nil {
		render(false, "OAuth 授权失败", err.Error())
		return
	}
	render(true, "OAuth 授权完成", "MCP 服务的访问令牌已安全保存，现在可以返回Astra继续使用。此页面可关闭。")
}
