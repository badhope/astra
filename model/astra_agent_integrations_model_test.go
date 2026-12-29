package model

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestAstraAgentIntegrationsModelEncryptAndCRUD(t *testing.T) {
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "token.key")
	key := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	if err := os.WriteFile(keyFile, []byte(key), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ASTRA_TOKEN_KEY_FILE", keyFile)

	db, err := gorm.Open(sqlite.Open(filepath.Join(dir, "test.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := DB
	DB = db
	defer func() { DB = oldDB }()
	if err := db.AutoMigrate(&AstraAgentMCPServer{}, &AstraAgentNotifyChannel{}); err != nil {
		t.Fatal(err)
	}

	row := &AstraAgentMCPServer{
		Name: "Demo", Enabled: true, URL: "https://example.com/mcp",
		HeadersJson: `{"Authorization":"Bearer secret-token"}`,
		OAuthJson:   `{"client_secret":"oauth-secret","client_id":"cid"}`,
	}
	saved, err := SaveAstraAgentMCPServer(row)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Id == 0 {
		t.Fatal("missing id")
	}
	var raw AstraAgentMCPServer
	if err := db.Raw("SELECT headers_json, o_auth_json FROM astra_agent_mcp_servers WHERE id = ?", saved.Id).Scan(&raw).Error; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw.HeadersJson, "secret-token") || strings.Contains(raw.OAuthJson, "oauth-secret") {
		t.Fatalf("secret leaked at rest: headers=%q oauth=%q", raw.HeadersJson, raw.OAuthJson)
	}
	got, err := GetAstraAgentMCPServerByName("demo")
	if err != nil || got == nil {
		t.Fatalf("get server: %v %v", got, err)
	}
	if !strings.Contains(got.HeadersJson, "secret-token") || !strings.Contains(got.OAuthJson, "oauth-secret") {
		t.Fatalf("decrypt mismatch: %+v", got)
	}
	updated, err := SaveAstraAgentMCPServer(&AstraAgentMCPServer{Name: "Demo", Enabled: false, URL: "https://example.com/mcp2"})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Id != saved.Id || updated.CreatedAt != saved.CreatedAt || updated.Enabled {
		t.Fatalf("update mismatch saved=%+v updated=%+v", saved, updated)
	}
	list, _ := ListAstraAgentMCPServers()
	if len(list) != 1 {
		t.Fatalf("list=%d", len(list))
	}
	ok, err := DeleteAstraAgentMCPServer("DEMO")
	if err != nil || !ok {
		t.Fatalf("delete=%v err=%v", ok, err)
	}

	ch, err := SaveAstraAgentNotifyChannel(&AstraAgentNotifyChannel{Name: "运维群", Type: "feishu", URL: "https://open.feishu.cn/hook/abc", Secret: "notify-secret", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	var rawSecret string
	if err := db.Raw("SELECT secret FROM astra_agent_notify_channels WHERE id = ?", ch.Id).Scan(&rawSecret).Error; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rawSecret, "notify-secret") || rawSecret == "" {
		t.Fatalf("notify secret not encrypted: %q", rawSecret)
	}
	gotCh, _ := GetAstraAgentNotifyChannel(ch.Id)
	if gotCh == nil || gotCh.Secret != "notify-secret" {
		t.Fatalf("notify decrypt mismatch: %+v", gotCh)
	}
	updCh, err := SaveAstraAgentNotifyChannel(&AstraAgentNotifyChannel{Id: ch.Id, Name: "运维群2", Type: "feishu", URL: "https://open.feishu.cn/hook/abc", Secret: "notify-secret", Enabled: false})
	if err != nil || updCh.Id != ch.Id || updCh.CreatedAt != ch.CreatedAt {
		t.Fatalf("notify update: %+v err=%v", updCh, err)
	}
	ok, err = DeleteAstraAgentNotifyChannel(ch.Id)
	if err != nil || !ok {
		t.Fatalf("notify delete=%v err=%v", ok, err)
	}
}
