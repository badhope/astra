package controller

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func astraPerformJSON(t *testing.T, method, target string, body any, fn func(*gin.Context), params gin.Params) (int, map[string]any) {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, target, reader)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = req
	c.Params = params
	fn(c)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestAstraAgentIntegrationsHTTPCRUDMaskAndTest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "token.key")
	key := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	if err := os.WriteFile(keyFile, []byte(key), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ASTRA_TOKEN_KEY_FILE", keyFile)
	db, err := gorm.Open(sqlite.Open(filepath.Join(dir, "http.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	defer func() { model.DB = oldDB }()
	if err := db.AutoMigrate(&model.AstraAgentMCPServer{}, &model.AstraAgentMCPDiscovery{}, &model.AstraAgentNotifyChannel{}); err != nil {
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
		if body.Method == "tools/list" {
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": body.Id, "result": map[string]any{"tools": []map[string]any{
				{"name": "ping", "description": "ping", "inputSchema": map[string]any{"type": "object"}, "annotations": map[string]any{"readOnlyHint": true}},
			}}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": body.Id, "result": map[string]any{}})
	}))
	defer mcpSrv.Close()

	code, out := astraPerformJSON(t, http.MethodPost, "/api/astra/admin/agent/mcp/servers", map[string]any{
		"name": "demo", "enabled": true, "url": mcpSrv.URL,
		"headers": map[string]any{"Authorization": "Bearer topsecret"},
	}, AstraAgentAdminSaveMCPServer, nil)
	if code != 200 || out["success"] != true {
		t.Fatalf("save mcp code=%d out=%v", code, out)
	}
	var rawHeaders string
	_ = db.Raw("SELECT headers_json FROM astra_agent_mcp_servers WHERE name = 'demo'").Scan(&rawHeaders).Error
	if strings.Contains(rawHeaders, "topsecret") || rawHeaders == "" {
		t.Fatalf("headers not encrypted at rest: %q", rawHeaders)
	}

	code, out = astraPerformJSON(t, http.MethodGet, "/api/astra/admin/agent/mcp/servers", nil, AstraAgentAdminListMCPServers, nil)
	if code != 200 || out["success"] != true {
		t.Fatalf("list mcp code=%d out=%v", code, out)
	}
	items, _ := out["data"].(map[string]any)["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("items=%v", out)
	}
	item, _ := items[0].(map[string]any)
	hdrs, _ := item["headers"].(map[string]any)
	if hdrs["Authorization"] != astraSecretMask {
		t.Fatalf("list did not mask header: %v", item["headers"])
	}
	if n, _ := item["tools_count"].(float64); int(n) != 1 {
		t.Fatalf("tools_count=%v", item["tools_count"])
	}

	// 回传打码值必须保留原密钥。
	code, out = astraPerformJSON(t, http.MethodPost, "/api/astra/admin/agent/mcp/servers", map[string]any{
		"name": "demo", "enabled": true, "url": mcpSrv.URL,
		"headers": map[string]any{"Authorization": astraSecretMask},
	}, AstraAgentAdminSaveMCPServer, nil)
	if code != 200 || out["success"] != true {
		t.Fatalf("update mcp code=%d out=%v", code, out)
	}
	row, _ := model.GetAstraAgentMCPServerByName("demo")
	if row == nil || !strings.Contains(row.HeadersJson, "topsecret") {
		t.Fatalf("masked update lost secret: %+v", row)
	}

	code, out = astraPerformJSON(t, http.MethodPost, "/api/astra/admin/agent/mcp/servers/demo/test", nil, AstraAgentAdminTestMCPServer, gin.Params{{Key: "name", Value: "demo"}})
	if code != 200 || out["success"] != true {
		t.Fatalf("test mcp code=%d out=%v", code, out)
	}
	d, _ := out["data"].(map[string]any)
	if d["ok"] != true || int(d["tool_count"].(float64)) != 1 {
		t.Fatalf("test mcp result=%v", d)
	}

	// 通知通道 CRUD + 真实 webhook 测试。
	var received []byte
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf := new(bytes.Buffer)
		_, _ = buf.ReadFrom(r.Body)
		received = buf.Bytes()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer hookSrv.Close()
	code, out = astraPerformJSON(t, http.MethodPost, "/api/astra/admin/agent/notify-channels", map[string]any{
		"name": "运维群", "type": "webhook", "url": hookSrv.URL + "/hook", "secret": "sign-secret", "enabled": true,
	}, AstraAgentAdminSaveNotifyChannel, nil)
	if code != 200 || out["success"] != true {
		t.Fatalf("save notify code=%d out=%v", code, out)
	}
	var rawSecret string
	_ = db.Raw("SELECT secret FROM astra_agent_notify_channels LIMIT 1").Scan(&rawSecret).Error
	if strings.Contains(rawSecret, "sign-secret") || rawSecret == "" {
		t.Fatalf("notify secret not encrypted: %q", rawSecret)
	}
	code, out = astraPerformJSON(t, http.MethodGet, "/api/astra/admin/agent/notify-channels", nil, AstraAgentAdminListNotifyChannels, nil)
	if code != 200 || out["success"] != true {
		t.Fatalf("list notify code=%d out=%v", code, out)
	}
	chs, _ := out["data"].(map[string]any)["items"].([]any)
	if len(chs) != 1 {
		t.Fatalf("channels=%v", out)
	}
	chItem, _ := chs[0].(map[string]any)
	if chItem["secret"] != astraSecretMask || chItem["has_secret"] != true {
		t.Fatalf("notify mask=%v", chItem)
	}
	chId := int(chItem["id"].(float64))
	code, out = astraPerformJSON(t, http.MethodPost, "/api/astra/admin/agent/notify-channels/test", map[string]any{"id": chId}, AstraAgentAdminTestNotifyChannel, nil)
	if code != 200 || out["success"] != true {
		t.Fatalf("test notify code=%d out=%v", code, out)
	}
	td, _ := out["data"].(map[string]any)
	if td["ok"] != true || !strings.Contains(string(received), "agent_notify_test") {
		t.Fatalf("notify test result=%v received=%s", td, string(received))
	}
	// 更新时不传密钥应保留旧密钥。
	code, out = astraPerformJSON(t, http.MethodPost, "/api/astra/admin/agent/notify-channels", map[string]any{
		"id": chId, "name": "运维群2", "type": "webhook", "url": hookSrv.URL + "/hook", "secret": "", "enabled": false,
	}, AstraAgentAdminSaveNotifyChannel, nil)
	if code != 200 || out["success"] != true {
		t.Fatalf("update notify code=%d out=%v", code, out)
	}
	gotCh, _ := model.GetAstraAgentNotifyChannel(chId)
	if gotCh == nil || gotCh.Secret != "sign-secret" || gotCh.Enabled || gotCh.Name != "运维群2" {
		t.Fatalf("notify update lost secret: %+v", gotCh)
	}
	code, out = astraPerformJSON(t, http.MethodDelete, "/api/astra/admin/agent/notify-channels/1", nil, AstraAgentAdminDeleteNotifyChannel, gin.Params{{Key: "id", Value: "1"}})
	if code != 200 || out["success"] != true {
		t.Fatalf("delete notify code=%d out=%v", code, out)
	}
}
