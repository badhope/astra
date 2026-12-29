package controller

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/badhope/astra/model"
	"github.com/badhope/astra/pkg/egressauth"
)

func TestAstraAgentTaskAllowlistParsing(t *testing.T) {
	task := &model.AstraAgentTask{NetworkAllowlistJson: `["API.Example.com", "cdn.example.org"]`}
	got := astraAgentTaskAllowlist(task)
	if len(got) != 2 || got[0] != "api.example.com" || got[1] != "cdn.example.org" {
		t.Fatalf("unexpected allowlist: %v", got)
	}
	if got := astraAgentTaskAllowlist(&model.AstraAgentTask{NetworkAllowlistJson: "not-json"}); len(got) != 0 {
		t.Fatalf("invalid json should yield empty allowlist: %v", got)
	}
	if got := astraAgentTaskAllowlist(nil); len(got) != 0 {
		t.Fatalf("nil task should yield empty allowlist")
	}
}

func TestAstraAgentTaskEgressProxyURLSigning(t *testing.T) {
	secret := "0123456789abcdef0123456789abcdef"
	secretPath := filepath.Join(t.TempDir(), "egress-secret")
	if err := os.WriteFile(secretPath, []byte(secret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ASTRA_EGRESS_TOKEN_SECRET_FILE", secretPath)
	raw, err := astraAgentTaskEgressProxyURL(123, []string{"api.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if u.Host != "127.0.0.99:3128" || u.User == nil || u.User.Username() != "astra-task" {
		t.Fatalf("unexpected proxy URL: %s", raw)
	}
	pass, _ := u.User.Password()
	claims, err := egressauth.Verify([]byte(secret), pass, time.Now())
	if err != nil {
		t.Fatalf("proxy token should verify: %v", err)
	}
	if claims.TaskID != 123 || len(claims.Domains) != 1 || claims.Domains[0] != "api.example.com" {
		t.Fatalf("unexpected claims: %+v", claims)
	}
	// 无额外域名时不签发令牌，保持基础代理地址。
	if base, err := astraAgentTaskEgressProxyURL(123, nil); err != nil || base != astraAgentEgressProxyURL {
		t.Fatalf("empty allowlist should use base proxy URL, got %q err=%v", base, err)
	}
	// 密钥缺失时必须报错，不能静默按基础白名单执行。
	t.Setenv("ASTRA_EGRESS_TOKEN_SECRET_FILE", filepath.Join(t.TempDir(), "missing-secret"))
	if _, err := astraAgentTaskEgressProxyURL(123, []string{"api.example.com"}); err == nil {
		t.Fatal("missing secret should fail")
	}
}

func TestAstraAgentCacheTrim(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ASTRA_AGENT_CACHE_ROOT", root)
	t.Setenv("ASTRA_AGENT_CACHE_MAX_BYTES", "1048576") // 1 MiB
	userDir := filepath.Join(root, "u1", "pip")
	if err := os.MkdirAll(userDir, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	makeOld := func(name string, size int64, age time.Duration) string {
		p := filepath.Join(userDir, name)
		if err := os.WriteFile(p, []byte(strings.Repeat("x", int(size))), 0o600); err != nil {
			t.Fatal(err)
		}
		mt := now.Add(-age)
		_ = os.Chtimes(p, mt, mt)
		return p
	}
	old1 := makeOld("old1.bin", 500*1024, 48*time.Hour)
	old2 := makeOld("old2.bin", 500*1024, 24*time.Hour)
	fresh := makeOld("fresh.bin", 500*1024, time.Minute)
	// 符号链接指向缓存外文件，清理时绝不能跟随或删除目标。
	outside := filepath.Join(t.TempDir(), "keep.txt")
	if err := os.WriteFile(outside, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(userDir, "link.bin")); err != nil {
		t.Fatal(err)
	}
	removed, err := astraAgentTrimDependencyCaches(now)
	if err != nil {
		t.Fatal(err)
	}
	if removed < 500*1024 {
		t.Fatalf("expected old cache files to be removed, removed=%d", removed)
	}
	if _, err := os.Stat(old1); !os.IsNotExist(err) {
		t.Fatalf("old1 should be removed")
	}
	if _, err := os.Stat(old2); !os.IsNotExist(err) {
		// 目标为上限的 80%（约 800KiB），删除 old1 后约 1MiB 仍超目标，old2 也应被删除。
		t.Fatalf("old2 should be removed to reach target, removed=%d", removed)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatalf("fresh file inside grace window must be kept: %v", err)
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != "keep" {
		t.Fatalf("symlink target must not be touched: %q %v", data, err)
	}
}
