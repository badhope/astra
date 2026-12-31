package controller

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestAstraAgentLitestreamStatusSnapshot(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "one-api.db")
	walPath := dbPath + "-wal"
	replicaPath := filepath.Join(root, "litestream-replica")
	configPath := filepath.Join(root, "litestream.yml")
	if err := os.WriteFile(dbPath, []byte("sqlite-db"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(walPath, []byte("wal-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte("dbs: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	genDir := filepath.Join(replicaPath, "gen-1", "wal")
	if err := os.MkdirAll(genDir, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	oldFile := filepath.Join(genDir, "00000001.wal")
	newFile := filepath.Join(genDir, "00000002.wal")
	if err := os.WriteFile(oldFile, []byte("w1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newFile, []byte("wal-latest"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(oldFile, now.Add(-60*time.Second), now.Add(-60*time.Second))
	_ = os.Chtimes(newFile, now.Add(-2*time.Second), now.Add(-2*time.Second))

	t.Setenv(astraLitestreamDBEnv, dbPath)
	t.Setenv(astraLitestreamReplicaEnv, replicaPath)
	t.Setenv(astraLitestreamConfigEnv, configPath)
	t.Setenv(astraLitestreamServiceEnv, "off")
	t.Setenv(astraLitestreamStaleEnv, "30")

	got := astraAgentLitestreamStatusSnapshot(now)
	if got["status"] != "ok" {
		t.Fatalf("status=%v want ok: %#v", got["status"], got)
	}
	if got["db_exists"] != true || got["db_size"] != int64(9) || got["wal_size"] != int64(9) {
		t.Fatalf("db fields wrong: %#v", got)
	}
	if got["config_exists"] != true || got["service_state"] != "disabled" {
		t.Fatalf("config/service fields wrong: %#v", got)
	}
	if got["replica_files"] != 2 || got["replica_bytes"] != int64(12) || got["lag_seconds"] != int64(2) {
		t.Fatalf("replica fields wrong: %#v", got)
	}
	// 副本过期（> 30s）应报告 stale。
	_ = os.Chtimes(oldFile, now.Add(-180*time.Second), now.Add(-180*time.Second))
	_ = os.Chtimes(newFile, now.Add(-120*time.Second), now.Add(-120*time.Second))
	got = astraAgentLitestreamStatusSnapshot(now)
	if got["status"] != "stale" || got["lag_seconds"] != int64(120) {
		t.Fatalf("stale status wrong: %#v", got)
	}
	// 删除 replica 目录应报告 no_replica。
	if err := os.RemoveAll(replicaPath); err != nil {
		t.Fatal(err)
	}
	got = astraAgentLitestreamStatusSnapshot(now)
	if got["status"] != "no_replica" || got["replica_exists"] != false {
		t.Fatalf("no_replica status wrong: %#v", got)
	}
	// 数据库不存在应报告 unavailable。
	if err := os.Remove(dbPath); err != nil {
		t.Fatal(err)
	}
	got = astraAgentLitestreamStatusSnapshot(now)
	if got["status"] != "unavailable" || got["db_exists"] != false {
		t.Fatalf("unavailable status wrong: %#v", got)
	}
}

func TestAstraAgentLitestreamStatusHandler(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "one-api.db")
	if err := os.WriteFile(dbPath, []byte("db"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(astraLitestreamDBEnv, dbPath)
	t.Setenv(astraLitestreamReplicaEnv, filepath.Join(root, "missing-replica"))
	t.Setenv(astraLitestreamConfigEnv, filepath.Join(root, "missing.yml"))
	t.Setenv(astraLitestreamServiceEnv, "off")
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/astra/agent/backup/litestream", nil)
	AstraAgentLitestreamStatus(c)
	if w.Code != http.StatusOK {
		t.Fatalf("http code=%d body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"success":true`) || !strings.Contains(w.Body.String(), `"no_replica"`) {
		t.Fatalf("unexpected body: %s", w.Body.String())
	}
}
