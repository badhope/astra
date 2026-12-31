package controller

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/badhope/astra/model"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestAstraAgentMCPDiscoveryCacheHealthAndHandlers(t *testing.T) {
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "token.key")
	key := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	if err := os.WriteFile(keyFile, []byte(key), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ASTRA_TOKEN_KEY_FILE", keyFile)
	db, err := gorm.Open(sqlite.Open(filepath.Join(dir, "mcp-health.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	defer func() { model.DB = oldDB }()
	if err := db.AutoMigrate(&model.AstraAgentMCPServer{}, &model.AstraAgentMCPDiscovery{}); err != nil {
		t.Fatal(err)
	}

	astraAgentExtMu.Lock()
	oldDyn, oldMeta, oldCat, oldServers, oldErr := astraAgentDynamicTools, astraAgentMCPMeta, astraAgentMCPCatalog, astraAgentMCPServers, astraAgentMCPLoadErrors
	astraAgentExtMu.Unlock()
	defer func() {
		astraAgentExtMu.Lock()
		astraAgentDynamicTools, astraAgentMCPMeta, astraAgentMCPCatalog, astraAgentMCPServers, astraAgentMCPLoadErrors = oldDyn, oldMeta, oldCat, oldServers, oldErr
		astraAgentExtMu.Unlock()
	}()

	var calls int32
	var fail int32
	mcpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.LoadInt32(&fail) == 1 {
			atomic.AddInt32(&calls, 1)
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			Id     any    `json:"id"`
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Id == nil {
			_, _ = w.Write([]byte(`{}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch body.Method {
		case "initialize":
			atomic.AddInt32(&calls, 1)
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": body.Id, "result": map[string]any{
				"protocolVersion": "2025-06-18", "serverInfo": map[string]any{"name": "demo-mcp"},
			}})
		case "tools/list":
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": body.Id, "result": map[string]any{
				"tools": []map[string]any{
					{"name": "read_notes", "description": "只读查询", "inputSchema": map[string]any{"type": "object"}, "annotations": map[string]any{"readOnlyHint": true}},
					{"name": "write_notes", "description": "写入", "inputSchema": map[string]any{"type": "object"}},
				},
			}})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": body.Id, "result": map[string]any{}})
		}
	}))
	defer mcpSrv.Close()

	cfg, _ := json.Marshal([]map[string]any{{"name": "demo", "url": mcpSrv.URL, "headers": map[string]string{"Authorization": "Bearer topsecret-token"}}})
	t.Setenv("ASTRA_AGENT_MCP_SERVERS", string(cfg))
	t.Setenv("ASTRA_AGENT_MCP_DISCOVERY_TTL_SECONDS", "120")

	astraAgentReloadMCPExtensions()
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("expected 1 remote discovery, got %d", got)
	}
	row, err := model.GetAstraAgentMCPDiscovery("demo")
	if err != nil || row == nil || !row.Healthy || row.ToolCount != 2 || row.ProtocolVersion != "2025-06-18" {
		t.Fatalf("discovery store not populated: %+v err=%v", row, err)
	}
	if row.ConfigHash != astraAgentMCPConfigHash(astraAgentMCPServer{Name: "demo", URL: mcpSrv.URL, Headers: map[string]string{"Authorization": "Bearer topsecret-token"}, Enabled: true}) {
		t.Fatal("config hash mismatch")
	}
	if !strings.Contains(row.ToolsJson, "read_notes") || strings.Contains(row.ToolsJson, "topsecret-token") {
		t.Fatalf("tools_json unexpected: %s", row.ToolsJson)
	}
	astraAgentExtMu.RLock()
	_, hasCodeMode := astraAgentDynamicTools["mcp_code_mode"]
	_, hasRead := astraAgentDynamicTools["mcp__demo__read_notes"]
	astraAgentExtMu.RUnlock()
	if !hasCodeMode || !hasRead {
		t.Fatalf("mcp_code_mode=%v read_notes=%v", hasCodeMode, hasRead)
	}

	// 未过期且 hash 一致的缓存直接复用，不再访问网络。
	astraAgentReloadMCPExtensions()
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("fresh cache should avoid remote discovery, calls=%d", got)
	}

	// 缓存过期后探测失败：回退旧缓存继续注册工具并记录错误。
	row.ExpiresAt = time.Now().Add(-time.Minute).Unix()
	if err := model.SaveAstraAgentMCPDiscovery(row); err != nil {
		t.Fatal(err)
	}
	atomic.StoreInt32(&fail, 1)
	astraAgentReloadMCPExtensions()
	if got := atomic.LoadInt32(&calls); got < 2 {
		t.Fatalf("expected failed probe after expiry, calls=%d", got)
	}
	astraAgentExtMu.RLock()
	_, hasRead = astraAgentDynamicTools["mcp__demo__read_notes"]
	loadErr := astraAgentMCPLoadErrors["demo"]
	astraAgentExtMu.RUnlock()
	if !hasRead || !strings.Contains(loadErr, "回退旧缓存") {
		t.Fatalf("cached fallback missing: hasRead=%v loadErr=%q", hasRead, loadErr)
	}
	row, _ = model.GetAstraAgentMCPDiscovery("demo")
	if row == nil || row.Healthy || row.LastError == "" || row.ToolCount != 2 || !strings.Contains(row.ToolsJson, "read_notes") {
		t.Fatalf("failure should preserve cache and mark unhealthy: %+v", row)
	}

	// 显式健康检查恢复健康并写回 store；handler 刷新注册表。
	atomic.StoreInt32(&fail, 0)
	results := astraAgentMCPHealthCheck(context.Background(), []string{"demo"})
	if len(results) != 1 || !results[0].Healthy || results[0].ToolCount != 2 || results[0].ProtocolVersion != "2025-06-18" {
		t.Fatalf("health check results=%+v", results)
	}
	code, out := astraPerformJSON(t, http.MethodPost, "/api/astra/agent/mcp/health/check", map[string]any{"servers": []string{"demo"}}, AstraAgentMCPHealthCheck, nil)
	if code != 200 || out["success"] != true {
		t.Fatalf("health check handler code=%d out=%v", code, out)
	}
	data, _ := out["data"].(map[string]any)
	rs, _ := data["results"].([]any)
	if len(rs) != 1 || rs[0].(map[string]any)["healthy"] != true {
		t.Fatalf("health check handler results=%v", data)
	}

	// GET 健康快照不泄露密钥，并包含缓存状态。
	code, out = astraPerformJSON(t, http.MethodGet, "/api/astra/agent/mcp/health", nil, AstraAgentMCPHealth, nil)
	if code != 200 || out["success"] != true {
		t.Fatalf("health handler code=%d out=%v", code, out)
	}
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), "topsecret-token") {
		t.Fatalf("health snapshot leaked header secret: %s", raw)
	}
	data, _ = out["data"].(map[string]any)
	servers, _ := data["servers"].([]any)
	if len(servers) != 1 {
		t.Fatalf("health snapshot servers=%v", data)
	}
	snap, _ := servers[0].(map[string]any)
	if snap["healthy"] != true || snap["cache_valid"] != true || snap["tool_count"].(float64) != 2 {
		t.Fatalf("health snapshot item=%v", snap)
	}

	// 指定不存在的服务应返回明确错误结果。
	results = astraAgentMCPHealthCheck(context.Background(), []string{"missing"})
	if len(results) != 1 || results[0].Healthy || !strings.Contains(results[0].Error, "不存在") {
		t.Fatalf("missing server result=%+v", results)
	}

	// 关闭自动探活（0）与默认 300s。
	t.Setenv("ASTRA_AGENT_MCP_CHECK_INTERVAL_SECONDS", "0")
	if d := astraAgentMCPHealthCheckInterval(); d != 0 {
		t.Fatalf("interval 0 should disable loop, got %v", d)
	}
	t.Setenv("ASTRA_AGENT_MCP_CHECK_INTERVAL_SECONDS", "")
	if d := astraAgentMCPHealthCheckInterval(); d != 300*time.Second {
		t.Fatalf("default interval=%v", d)
	}
}
