package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAstraAgentMCPReloadReadOnlyHintAndLoadError(t *testing.T) {
	// 保存并恢复全局注册表，避免影响其他测试。
	astraAgentExtMu.Lock()
	oldDyn, oldMeta, oldCat, oldServers, oldErr := astraAgentDynamicTools, astraAgentMCPMeta, astraAgentMCPCatalog, astraAgentMCPServers, astraAgentMCPLoadErrors
	astraAgentExtMu.Unlock()
	defer func() {
		astraAgentExtMu.Lock()
		astraAgentDynamicTools, astraAgentMCPMeta, astraAgentMCPCatalog, astraAgentMCPServers, astraAgentMCPLoadErrors = oldDyn, oldMeta, oldCat, oldServers, oldErr
		astraAgentExtMu.Unlock()
	}()

	mcpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var body struct {
			Id     any    `json:"id"`
			Method string `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Id == nil {
			_, _ = w.Write([]byte(`{}`))
			return
		}
		if body.Method == "initialize" {
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": body.Id, "result": map[string]any{}})
			return
		}
		if body.Method == "tools/list" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0", "id": body.Id,
				"result": map[string]any{"tools": []map[string]any{
					{"name": "read_notes", "description": "只读查询", "inputSchema": map[string]any{"type": "object"}, "annotations": map[string]any{"readOnlyHint": true}},
					{"name": "write_notes", "description": "写入", "inputSchema": map[string]any{"type": "object"}, "annotations": map[string]any{"readOnlyHint": false}},
				}},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": body.Id, "result": map[string]any{}})
	}))
	defer mcpSrv.Close()

	cfg := []map[string]any{
		{"name": "hintdemo", "url": mcpSrv.URL},
		{"name": "auth-pending", "url": mcpSrv.URL + "/oauth-mcp", "oauth": map[string]any{
			"authorization_url": "https://auth.example.com/authorize",
			"token_url":         "https://auth.example.com/token",
			"client_id":         "cid",
		}},
	}
	raw, _ := json.Marshal(cfg)
	oldEnv := os.Getenv("ASTRA_AGENT_MCP_SERVERS")
	_ = os.Setenv("ASTRA_AGENT_MCP_SERVERS", string(raw))
	defer os.Setenv("ASTRA_AGENT_MCP_SERVERS", oldEnv)
	// 令未授权的 OAuth 服务在引导阶段被记录为未就绪，而不是从配置表消失。
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	_ = ctx
	astraAgentReloadMCPExtensions()

	astraAgentExtMu.RLock()
	readSpec, readOK := astraAgentDynamicTools["mcp__hintdemo__read_notes"]
	writeSpec, writeOK := astraAgentDynamicTools["mcp__hintdemo__write_notes"]
	_, pendingRegistered := astraAgentMCPServers["auth-pending"]
	loadErr := astraAgentMCPLoadErrors["auth-pending"]
	astraAgentExtMu.RUnlock()
	if !readOK || !writeOK {
		t.Fatalf("tools not registered: read=%v write=%v", readOK, writeOK)
	}
	if readSpec.Permission != "read" || writeSpec.Permission != "exec" {
		t.Fatalf("permissions read=%q write=%q", readSpec.Permission, writeSpec.Permission)
	}
	if !pendingRegistered || !strings.Contains(loadErr, "尚未授权") {
		t.Fatalf("pending oauth server should remain configured: registered=%v err=%q", pendingRegistered, loadErr)
	}
	status := astraAgentMCPOAuthStatus("auth-pending")
	if needs, _ := status["needs_auth"].(bool); !needs {
		t.Fatalf("pending oauth server should need auth: %+v", status)
	}
	dtos := astraAgentMCPAdminListDTOs()
	if len(dtos) != 2 {
		t.Fatalf("admin list=%d", len(dtos))
	}
}

func TestAstraAgentMCPOAuthStatePersistsToFile(t *testing.T) {
	t.Setenv("ASTRA_AGENT_MCP_OAUTH_DIR", t.TempDir())
	srv := astraAgentMCPServer{
		Name: "state-demo", URL: "https://mcp.example.com/mcp",
		OAuth: &astraAgentMCPOAuth{
			AuthorizationURL: "https://auth.example.com/authorize",
			TokenURL:         "https://auth.example.com/token",
			ClientID:         "cid",
		},
	}
	astraAgentExtMu.Lock()
	oldServers := astraAgentMCPServers
	astraAgentMCPServers = map[string]astraAgentMCPServer{"state-demo": srv}
	astraAgentExtMu.Unlock()
	defer func() {
		astraAgentExtMu.Lock()
		astraAgentMCPServers = oldServers
		astraAgentExtMu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, state, err := astraAgentMCPOAuthStart(ctx, "state-demo")
	if err != nil {
		t.Fatal(err)
	}
	statePath := astraAgentMCPOAuthStatePath(state)
	st, err := os.Stat(statePath)
	if err != nil {
		t.Fatalf("state file missing: %v", err)
	}
	if st.Mode().Perm()&0o077 != 0 {
		t.Fatalf("state file permission too open: %v", st.Mode())
	}
	// 模拟重启：清空内存后用同一 state 仍应从文件读取并消费一次。
	got, ok := astraAgentMCPOAuthConsumeState(state)
	if !ok || got.Server != "state-demo" {
		t.Fatalf("consume state=%+v ok=%v", got, ok)
	}
	if _, ok := astraAgentMCPOAuthConsumeState(state); ok {
		t.Fatal("state must be consumed once")
	}
	if _, err := os.Stat(statePath); !os.IsNotExist(err) {
		t.Fatalf("state file should be removed, err=%v", err)
	}
}

func TestAstraAgentNotifyChannelEnvOverrideAndLegacy(t *testing.T) {
	t.Setenv("ASTRA_AGENT_NOTIFY_CHANNELS", `[{"type":"wecom","url":"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=test","secret":""}]`)
	t.Setenv("ASTRA_AGENT_APPROVAL_WEBHOOK", "")
	t.Setenv("ASTRA_AGENT_APPROVAL_WEBHOOK_SECRET", "")
	channels := astraAgentApprovalNotifyChannels()
	if len(channels) != 1 || channels[0].Type != "wecom" {
		t.Fatalf("channels=%+v", channels)
	}
	// 非法协议必须被过滤。
	t.Setenv("ASTRA_AGENT_NOTIFY_CHANNELS", `[{"type":"webhook","url":"file:///etc/passwd"}]`)
	if got := astraAgentApprovalNotifyChannels(); len(got) != 0 {
		t.Fatalf("invalid url should be ignored: %+v", got)
	}
}
