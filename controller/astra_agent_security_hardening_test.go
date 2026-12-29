package controller

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/badhope/astra/service"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestAstraAgentMCPPATScopesAndLegacyRejected(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB })
	if err := db.AutoMigrate(&model.User{}, &model.UserAccessToken{}); err != nil {
		t.Fatal(err)
	}
	legacy := "legacy-unscoped-token"
	user := &model.User{Id: 1, Username: "mcp-tester", Password: "password123", Status: 1, Group: "default", AccessToken: &legacy}
	if err := db.Create(user).Error; err != nil {
		t.Fatal(err)
	}
	raw := "nap_mcp_scope_test_token"
	if err := db.Create(&model.UserAccessToken{UserId: user.Id, Name: "mcp-read", TokenHash: model.AccessTokenFingerprint(raw), TokenHint: model.AccessTokenHint(raw), Scopes: `["agent:read"]`}).Error; err != nil {
		t.Fatal(err)
	}
	auth := func(token string) (*astraAgentMCPIdentity, string) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/astra/agent/mcp", nil)
		c.Request.Header.Set("Authorization", "Bearer "+token)
		return astraAgentMCPAuth(c)
	}
	id, msg := auth(raw)
	if msg != "" || id == nil || id.Credential != "pat" {
		t.Fatalf("scoped PAT auth failed: id=%+v msg=%q", id, msg)
	}
	if !id.astraMCPAllowsTool("astra_get_task") || !id.astraMCPAllowsTool("astra_list_tasks") || !id.astraMCPAllowsTool("astra_list_projects") {
		t.Fatal("agent:read should allow read tools")
	}
	if id.astraMCPAllowsTool("astra_run_task") || id.astraMCPAllowsTool("astra_stop_task") {
		t.Fatal("agent:read must not allow write tools")
	}
	readTools := astraAgentMCPToolDefsFor(id)
	if len(readTools) != 3 {
		t.Fatalf("read-only token should see 3 tools, got %d", len(readTools))
	}
	writeID := &astraAgentMCPIdentity{UserId: user.Id, Credential: "pat", Scopes: []string{"agent:write"}}
	if writeID.astraMCPAllowsTool("astra_get_task") || !writeID.astraMCPAllowsTool("astra_run_task") || !writeID.astraMCPAllowsTool("astra_stop_task") {
		t.Fatal("agent:write should allow only write tools")
	}
	if _, msg := auth(legacy); msg == "" {
		t.Fatal("legacy unscoped personal access token must not authenticate MCP")
	}
	if _, msg := auth("astraci_not-a-real-token"); msg == "" {
		t.Fatal("unknown CI token must be rejected")
	}
}

func TestAccessTokenCatalogIncludesAgentScopes(t *testing.T) {
	got, err := service.NormalizeAccessTokenScopes(1, common.RoleCommonUser, []string{"agent:read", "agent:write"})
	if err != nil {
		t.Fatalf("agent scopes should be grantable: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("unexpected normalized scopes: %v", got)
	}
}

func netParseIPForTest(raw string) net.IP {
	return net.ParseIP(raw)
}

func TestAstraAgentQueueStatsHidesGlobalDataFromRegularUsers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := astraLimitsTestDB(t)
	if err := db.AutoMigrate(&model.AstraAgentWorker{}); err != nil {
		t.Fatal(err)
	}
	now := common.GetTimestamp()
	for _, task := range []*model.AstraAgentTask{
		{UserId: 101, Title: "mine-queued", Prompt: "p", Model: "m", Group: "free", PermissionMode: "plan", Status: "queued", Priority: 0, CreatedAt: now, UpdatedAt: now},
		{UserId: 102, Title: "other-running", Prompt: "p", Model: "m", Group: "default", PermissionMode: "plan", Status: "running", Priority: 1, CreatedAt: now, UpdatedAt: now},
	} {
		if err := db.Create(task).Error; err != nil {
			t.Fatal(err)
		}
	}
	call := func(role int) map[string]any {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("id", 101)
		c.Set("role", role)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/astra/agent/queue/stats", nil)
		AstraAgentQueueStats(c)
		if w.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
		var body struct {
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.Data
	}
	self := call(common.RoleCommonUser)
	if self["scope"] != "self" || self["my_active_tasks"] != float64(1) || self["my_queued"] != float64(1) {
		t.Fatalf("unexpected self stats: %+v", self)
	}
	for _, key := range []string{"active_total", "queued", "running", "workers_online", "oldest_queued_seconds", "alerts", "active_users"} {
		if _, ok := self[key]; ok {
			t.Fatalf("regular user must not receive global field %q: %+v", key, self)
		}
	}
	admin := call(common.RoleAdminUser)
	if admin["scope"] != "global" || admin["active_total"] != float64(2) || admin["running"] != float64(1) {
		t.Fatalf("unexpected admin stats: %+v", admin)
	}
	if _, ok := admin["alerts"]; !ok {
		t.Fatalf("admin stats missing alerts: %+v", admin)
	}
}

func TestAstraAgentFetchURLBlocksPrivateAndReservedAddresses(t *testing.T) {
	blocked := []string{
		"http://127.0.0.1/", "http://localhost/", "http://10.0.0.1/", "http://172.16.0.1/",
		"http://192.168.1.1/", "http://169.254.169.254/latest/meta-data/", "http://100.64.0.1/",
		"http://198.18.0.1/", "http://[::1]/", "http://[fc00::1]/", "http://[fe80::1]/",
		"http://[2002:7f00:1::]/", "ftp://example.com/", "file:///etc/passwd",
		"http://example.com:8080/",
	}
	for _, raw := range blocked {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("parse %s: %v", raw, err)
		}
		if err := astraValidateFetchURL(context.Background(), u); err == nil {
			t.Fatalf("url should be blocked: %s", raw)
		}
	}
	for _, raw := range []string{"8.8.8.8", "1.1.1.1", "93.184.216.34", "2606:4700:4700::1111"} {
		ip := netParseIPForTest(raw)
		if !astraPublicIP(ip) {
			t.Fatalf("public ip should be allowed: %s", raw)
		}
	}
	for _, raw := range []string{"127.0.0.1", "10.1.2.3", "169.254.169.254", "100.64.1.1", "198.18.0.1", "224.0.0.1", "255.255.255.255", "::1", "fc00::1", "fe80::1", "2001:db8::1"} {
		if astraPublicIP(netParseIPForTest(raw)) {
			t.Fatalf("non-public ip should be blocked: %s", raw)
		}
	}
}
