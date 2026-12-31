package controller

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

const (
	astraAgentMCPDiscoveryDefaultTTLSeconds      = 300
	astraAgentMCPHealthProbeTimeout              = 10 * time.Second
	astraAgentMCPHealthCheckRequestMaxServerList = 50
)

// astraAgentMCPConfigHash 对影响工具列表的服务配置做稳定哈希（用于 discovery 缓存失效判断）。
func astraAgentMCPConfigHash(srv astraAgentMCPServer) string {
	payload := struct {
		Name    string              `json:"name"`
		URL     string              `json:"url,omitempty"`
		Command string              `json:"command,omitempty"`
		Args    []string            `json:"args,omitempty"`
		Env     map[string]string   `json:"env,omitempty"`
		Headers map[string]string   `json:"headers,omitempty"`
		OAuth   *astraAgentMCPOAuth `json:"oauth,omitempty"`
	}{
		Name:    strings.TrimSpace(srv.Name),
		URL:     strings.TrimSpace(srv.URL),
		Command: strings.TrimSpace(srv.Command),
		Args:    srv.Args,
		Env:     srv.Env,
		Headers: srv.Headers,
		OAuth:   srv.OAuth,
	}
	b, _ := json.Marshal(payload)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func astraAgentMCPDiscoveryTTLSeconds() int64 {
	raw := strings.TrimSpace(common.AgentEnv("ASTRA_AGENT_MCP_DISCOVERY_TTL_SECONDS"))
	if raw == "" {
		return astraAgentMCPDiscoveryDefaultTTLSeconds
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n <= 0 || n > 7*24*3600 {
		return astraAgentMCPDiscoveryDefaultTTLSeconds
	}
	return n
}

// astraAgentMCPConfiguredServers 合并环境变量与数据库中的 MCP 配置（包含禁用项，保留 Enabled 标记）。
func astraAgentMCPConfiguredServers() map[string]astraAgentMCPServer {
	out := map[string]astraAgentMCPServer{}
	for _, rawSrv := range astraAgentMCPConfigFromEnv() {
		srv, ok := astraAgentMCPNormalizeServer(rawSrv)
		if !ok {
			continue
		}
		srv.Enabled = true
		out[srv.Name] = srv
	}
	dbServers, _ := astraAgentMCPConfigFromDB()
	for _, rawSrv := range dbServers {
		srv, ok := astraAgentMCPNormalizeServer(rawSrv)
		if !ok {
			continue
		}
		if !srv.Enabled {
			delete(out, srv.Name)
			continue
		}
		out[srv.Name] = srv
	}
	return out
}

// astraAgentMCPDiscoveryCache 读取 discovery store 的工具缓存，返回 tools、是否有可用旧缓存、是否新鲜可用。
func astraAgentMCPDiscoveryCache(srv astraAgentMCPServer, now time.Time) ([]astraAgentMCPRemoteTool, bool, bool) {
	row, err := model.GetAstraAgentMCPDiscovery(srv.Name)
	if err != nil || row == nil || strings.TrimSpace(row.ToolsJson) == "" {
		return nil, false, false
	}
	var tools []astraAgentMCPRemoteTool
	if err := json.Unmarshal([]byte(row.ToolsJson), &tools); err != nil {
		return nil, false, false
	}
	fresh := row.Healthy && row.ConfigHash == astraAgentMCPConfigHash(srv) && row.ExpiresAt > now.Unix()
	return tools, true, fresh
}

func astraAgentMCPRecordDiscoverySuccess(srv astraAgentMCPServer, tools []astraAgentMCPRemoteTool, protocolVersion string, latencyMs int64) {
	if model.DB == nil {
		return
	}
	if tools == nil {
		tools = []astraAgentMCPRemoteTool{}
	}
	if len(tools) > 500 {
		tools = tools[:500]
	}
	payload, err := json.Marshal(tools)
	if err != nil {
		common.SysError("astra agent mcp discovery encode failed (" + srv.Name + "): " + err.Error())
		return
	}
	now := time.Now()
	ttl := astraAgentMCPDiscoveryTTLSeconds()
	row := &model.AstraAgentMCPDiscovery{
		ServerName:      srv.Name,
		ConfigHash:      astraAgentMCPConfigHash(srv),
		ProtocolVersion: strings.TrimSpace(protocolVersion),
		ToolsJson:       string(payload),
		ToolCount:       len(tools),
		Healthy:         true,
		LatencyMs:       latencyMs,
		LastError:       "",
		DiscoveredAt:    now.Unix(),
		CheckedAt:       now.Unix(),
		ExpiresAt:       now.Unix() + ttl,
	}
	if err := model.SaveAstraAgentMCPDiscovery(row); err != nil {
		common.SysError("astra agent mcp discovery save failed (" + srv.Name + "): " + err.Error())
	}
}

func astraAgentMCPRecordDiscoveryFailure(srv astraAgentMCPServer, errMsg string, latencyMs int64) {
	if model.DB == nil {
		return
	}
	now := time.Now().Unix()
	row, err := model.GetAstraAgentMCPDiscovery(srv.Name)
	if err != nil {
		common.SysError("astra agent mcp discovery load failed (" + srv.Name + "): " + err.Error())
		return
	}
	if row == nil {
		row = &model.AstraAgentMCPDiscovery{
			ServerName: srv.Name,
			ConfigHash: astraAgentMCPConfigHash(srv),
		}
	}
	row.Healthy = false
	row.LatencyMs = latencyMs
	row.LastError = astraTruncate(strings.TrimSpace(errMsg), 500)
	row.CheckedAt = now
	if err := model.SaveAstraAgentMCPDiscovery(row); err != nil {
		common.SysError("astra agent mcp discovery save failed (" + srv.Name + "): " + err.Error())
	}
}

type astraAgentMCPHealthCheckResult struct {
	Server          string `json:"server"`
	Healthy         bool   `json:"healthy"`
	LatencyMs       int64  `json:"latency_ms"`
	ToolCount       int    `json:"tool_count"`
	ProtocolVersion string `json:"protocol_version,omitempty"`
	Error           string `json:"error,omitempty"`
	CheckedAt       int64  `json:"checked_at"`
}

func astraAgentMCPHealthFindConfigured(configured map[string]astraAgentMCPServer, name string) (astraAgentMCPServer, bool) {
	name = strings.TrimSpace(name)
	if srv, ok := configured[name]; ok {
		return srv, true
	}
	for n, srv := range configured {
		if strings.EqualFold(n, name) {
			return srv, true
		}
	}
	return astraAgentMCPServer{}, false
}

// astraAgentMCPHealthCheck 对指定（或全部启用的）MCP 服务执行 initialize + tools/list，并写入 discovery store。
func astraAgentMCPHealthCheck(ctx context.Context, requested []string) []astraAgentMCPHealthCheckResult {
	configured := astraAgentMCPConfiguredServers()
	var targets []astraAgentMCPServer
	results := make([]astraAgentMCPHealthCheckResult, 0)

	seenReq := map[string]bool{}
	var names []string
	for _, raw := range requested {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if seenReq[key] {
			continue
		}
		seenReq[key] = true
		names = append(names, name)
	}
	if len(names) == 0 {
		for _, srv := range configured {
			if srv.Enabled {
				targets = append(targets, srv)
			}
		}
		sort.Slice(targets, func(i, j int) bool { return targets[i].Name < targets[j].Name })
	} else {
		for _, name := range names {
			srv, ok := astraAgentMCPHealthFindConfigured(configured, name)
			if !ok {
				results = append(results, astraAgentMCPHealthCheckResult{
					Server: name, Healthy: false, Error: "MCP 服务不存在", CheckedAt: time.Now().Unix(),
				})
				continue
			}
			targets = append(targets, srv)
		}
	}

	for _, srv := range targets {
		probeCtx, cancel := context.WithTimeout(ctx, astraAgentMCPHealthProbeTimeout)
		started := time.Now()
		tools, proto, err := astraAgentMCPListToolsWithProtocol(probeCtx, srv)
		latencyMs := time.Since(started).Milliseconds()
		cancel()
		res := astraAgentMCPHealthCheckResult{
			Server:    srv.Name,
			LatencyMs: latencyMs,
			CheckedAt: time.Now().Unix(),
		}
		if err != nil {
			astraAgentMCPRecordDiscoveryFailure(srv, err.Error(), latencyMs)
			res.Healthy = false
			res.Error = astraTruncate(err.Error(), 300)
		} else {
			astraAgentMCPRecordDiscoverySuccess(srv, tools, proto, latencyMs)
			res.Healthy = true
			res.ToolCount = len(tools)
			res.ProtocolVersion = proto
		}
		results = append(results, res)
	}
	return results
}

// AstraAgentMCPHealth GET /api/astra/agent/mcp/health：返回配置与 discovery store 快照（不泄露密钥与工具正文）。
func AstraAgentMCPHealth(c *gin.Context) {
	rows, err := model.ListAstraAgentMCPDiscoveries()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取 MCP 健康快照失败"})
		return
	}
	byName := map[string]*model.AstraAgentMCPDiscovery{}
	for _, row := range rows {
		if row != nil {
			byName[row.ServerName] = row
		}
	}
	configured := astraAgentMCPConfiguredServers()
	names := make([]string, 0, len(configured))
	for name := range configured {
		names = append(names, name)
	}
	sort.Strings(names)
	now := time.Now().Unix()
	astraAgentExtMu.RLock()
	loadErrors := make(map[string]string, len(astraAgentMCPLoadErrors))
	for k, v := range astraAgentMCPLoadErrors {
		loadErrors[k] = v
	}
	astraAgentExtMu.RUnlock()

	items := make([]gin.H, 0, len(configured)+len(byName))
	seen := map[string]bool{}
	for _, name := range names {
		srv := configured[name]
		seen[name] = true
		item := gin.H{
			"name":             name,
			"configured":       true,
			"enabled":          srv.Enabled,
			"healthy":          false,
			"cache_valid":      false,
			"tool_count":       0,
			"protocol_version": "",
			"latency_ms":       int64(0),
			"last_error":       "",
			"load_error":       loadErrors[name],
			"discovered_at":    int64(0),
			"checked_at":       int64(0),
			"expires_at":       int64(0),
		}
		if row := byName[name]; row != nil {
			item["healthy"] = row.Healthy
			item["tool_count"] = row.ToolCount
			item["protocol_version"] = row.ProtocolVersion
			item["latency_ms"] = row.LatencyMs
			item["last_error"] = row.LastError
			item["discovered_at"] = row.DiscoveredAt
			item["checked_at"] = row.CheckedAt
			item["expires_at"] = row.ExpiresAt
			item["cache_valid"] = row.Healthy && row.ConfigHash == astraAgentMCPConfigHash(srv) && row.ExpiresAt > now
		}
		items = append(items, item)
	}
	for _, row := range rows {
		if row == nil || seen[row.ServerName] {
			continue
		}
		items = append(items, gin.H{
			"name":             row.ServerName,
			"configured":       false,
			"enabled":          false,
			"healthy":          row.Healthy,
			"cache_valid":      false,
			"tool_count":       row.ToolCount,
			"protocol_version": row.ProtocolVersion,
			"latency_ms":       row.LatencyMs,
			"last_error":       row.LastError,
			"load_error":       loadErrors[row.ServerName],
			"discovered_at":    row.DiscoveredAt,
			"checked_at":       row.CheckedAt,
			"expires_at":       row.ExpiresAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"servers": items, "checked_at": now}})
}

// AstraAgentMCPHealthCheck POST /api/astra/agent/mcp/health/check：主动探活并刷新 store 与工具注册表。
func AstraAgentMCPHealthCheck(c *gin.Context) {
	var req struct {
		Servers []string `json:"servers"`
	}
	if c.Request != nil && c.Request.Body != nil {
		raw, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "读取请求失败"})
			return
		}
		if len(bytes.TrimSpace(raw)) > 0 {
			if err := json.Unmarshal(raw, &req); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求格式错误"})
				return
			}
		}
	}
	if len(req.Servers) > astraAgentMCPHealthCheckRequestMaxServerList {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "一次最多检查 50 个 MCP 服务"})
		return
	}
	results := astraAgentMCPHealthCheck(c.Request.Context(), req.Servers)
	anyHealthy := false
	for _, r := range results {
		if r.Healthy {
			anyHealthy = true
			break
		}
	}
	if anyHealthy {
		astraAgentReloadMCPExtensions()
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"results": results, "checked_at": time.Now().Unix()}})
}

const astraAgentMCPHealthDefaultIntervalSeconds = 300

func astraAgentMCPHealthCheckInterval() time.Duration {
	raw := strings.TrimSpace(common.AgentEnv("ASTRA_AGENT_MCP_CHECK_INTERVAL_SECONDS"))
	if raw == "" {
		return astraAgentMCPHealthDefaultIntervalSeconds * time.Second
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return astraAgentMCPHealthDefaultIntervalSeconds * time.Second
	}
	if n == 0 {
		return 0
	}
	return time.Duration(n) * time.Second
}

var astraAgentMCPHealthLoopOnce sync.Once

// astraAgentStartMCPHealthLoop 按 ASTRA_AGENT_MCP_CHECK_INTERVAL_SECONDS（默认 300，0 关闭）后台定时探活。
func astraAgentStartMCPHealthLoop() {
	interval := astraAgentMCPHealthCheckInterval()
	if interval <= 0 {
		return
	}
	astraAgentMCPHealthLoopOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for range ticker.C {
				results := astraAgentMCPHealthCheck(context.Background(), nil)
				for _, r := range results {
					if r.Healthy {
						astraAgentReloadMCPExtensions()
						break
					}
				}
			}
		}()
	})
}
