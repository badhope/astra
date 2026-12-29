package controller

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/badhope/astra/model"
)

func TestAstraAgentMCPStdioPoolReuseAndConcurrency(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	pidFile := filepath.Join(t.TempDir(), "pids.txt")
	srv := astraAgentMCPServer{
		Name:    "helper-pool",
		Command: exe,
		Args:    []string{"-test.run=^TestAstraAgentModule08StdioHelper$"},
		Env: map[string]string{
			"ASTRA_MCP_TEST_HELPER":   "1",
			"ASTRA_MCP_TEST_PID_FILE": pidFile,
		},
	}
	key := astraAgentMCPStdioClientKey(srv)
	defer func() {
		astraAgentMCPStdioPoolMu.Lock()
		c := astraAgentMCPStdioPool[key]
		delete(astraAgentMCPStdioPool, key)
		astraAgentMCPStdioPoolMu.Unlock()
		if c != nil {
			c.fail(fmt.Errorf("test cleanup"))
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tools, err := astraAgentMCPListTools(ctx, srv)
	if err != nil || len(tools) != 1 {
		t.Fatalf("tools=%+v err=%v", tools, err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for i := 0; i < 6; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			want := fmt.Sprintf("文本-%d", i)
			raw, err := astraAgentMCPRPC(ctx, srv, "tools/call", map[string]any{
				"name": "echo", "arguments": map[string]any{"text": want},
			}, 3)
			if err != nil {
				errs <- err
				return
			}
			if !strings.Contains(string(raw), "echo:"+want) {
				errs <- fmt.Errorf("unexpected response %s", string(raw))
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := astraAgentMCPRPC(ctx, srv, "tools/call", map[string]any{"name": "echo", "arguments": map[string]any{"text": "again"}}, 3); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Fields(strings.TrimSpace(string(raw)))
	if len(lines) != 1 {
		t.Fatalf("expected one pooled process, started %d: %q", len(lines), string(raw))
	}
	astraAgentMCPStdioPoolMu.Lock()
	_, pooled := astraAgentMCPStdioPool[key]
	astraAgentMCPStdioPoolMu.Unlock()
	if !pooled {
		t.Fatal("client should be in pool")
	}
}

func TestAstraAgentMCPOAuthAuthorizationCodeAndRefresh(t *testing.T) {
	t.Setenv("ASTRA_AGENT_MCP_OAUTH_DIR", t.TempDir())
	var mu sync.Mutex
	challenge := ""
	grants := map[string]int{}
	var ts *httptest.Server
	ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/token" || r.Method != http.MethodPost {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = r.ParseForm()
		grant := r.Form.Get("grant_type")
		mu.Lock()
		grants[grant]++
		ch := challenge
		mu.Unlock()
		if r.Form.Get("client_id") != "cid" || r.Form.Get("client_secret") != "csecret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch grant {
		case "authorization_code":
			if r.Form.Get("code") != "abc" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
			if ch == "" || base64.RawURLEncoding.EncodeToString(sum[:]) != ch {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"pkce mismatch"}`))
				return
			}
			if r.Form.Get("redirect_uri") != "https://astra.badhope.top/api/astra/agent/mcp/oauth/callback" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "auth-tok", "refresh_token": "ref-1", "expires_in": 3600, "scope": "mcp:read",
			})
		case "refresh_token":
			if r.Form.Get("refresh_token") != "ref-1" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "refreshed-tok", "refresh_token": "ref-2", "expires_in": 3600,
			})
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer ts.Close()

	srv := astraAgentMCPServer{
		Name: "oauth-code-demo", URL: ts.URL + "/mcp",
		OAuth: &astraAgentMCPOAuth{
			AuthorizationURL: ts.URL + "/authorize",
			TokenURL:         ts.URL + "/token",
			ClientID:         "cid", ClientSecret: "csecret", Scope: "mcp:read",
			RedirectURI: "https://astra.badhope.top/api/astra/agent/mcp/oauth/callback",
		},
	}
	astraAgentExtMu.Lock()
	oldServers := astraAgentMCPServers
	astraAgentMCPServers = map[string]astraAgentMCPServer{"oauth-code-demo": srv}
	astraAgentExtMu.Unlock()
	defer func() {
		astraAgentExtMu.Lock()
		astraAgentMCPServers = oldServers
		astraAgentExtMu.Unlock()
	}()
	cacheKey := srv.Name + "|" + srv.URL
	clearCache := func() {
		astraAgentMCPTokenMu.Lock()
		delete(astraAgentMCPTokenCache, cacheKey)
		astraAgentMCPTokenMu.Unlock()
	}
	clearCache()
	defer clearCache()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	authURL, state, err := astraAgentMCPOAuthStart(ctx, srv.Name)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("client_id") != "cid" || q.Get("state") == "" || q.Get("state") != state {
		t.Fatalf("authorize url invalid: %s", authURL)
	}
	mu.Lock()
	challenge = q.Get("code_challenge")
	mu.Unlock()
	if _, err := os.Stat(astraAgentMCPOAuthStatePath(state)); err != nil {
		t.Fatalf("oauth state should be persisted: %v", err)
	}
	if err := astraAgentMCPOAuthComplete(ctx, state, "abc"); err != nil {
		t.Fatal(err)
	}
	if err := astraAgentMCPOAuthComplete(ctx, state, "abc"); err == nil {
		t.Fatal("state must be one-time")
	}
	tok, err := astraAgentMCPOAuthToken(ctx, srv)
	if err != nil || tok != "auth-tok" {
		t.Fatalf("token=%q err=%v", tok, err)
	}
	storePath := astraAgentMCPOAuthStorePath(srv.Name)
	st, err := os.Stat(storePath)
	if err != nil || st.Mode().Perm()&0o077 != 0 {
		t.Fatalf("token store perm err=%v mode=%v", err, st)
	}
	// 模拟过期后使用 refresh_token 自动刷新。
	stored, ok := astraAgentMCPOAuthLoadStored(srv.Name)
	if !ok {
		t.Fatal("stored token missing")
	}
	stored.ExpiresAt = time.Now().Add(-time.Hour).Unix()
	if err := astraAgentMCPOAuthSaveStored(srv.Name, stored); err != nil {
		t.Fatal(err)
	}
	clearCache()
	tok, err = astraAgentMCPOAuthToken(ctx, srv)
	if err != nil || tok != "refreshed-tok" {
		t.Fatalf("refreshed token=%q err=%v", tok, err)
	}
	stored, _ = astraAgentMCPOAuthLoadStored(srv.Name)
	if stored.RefreshToken != "ref-2" {
		t.Fatalf("expected rotated refresh token, got %q", stored.RefreshToken)
	}
	mu.Lock()
	gotGrants := fmt.Sprintf("%v", grants)
	mu.Unlock()
	if !strings.Contains(gotGrants, "authorization_code:1") || !strings.Contains(gotGrants, "refresh_token:1") {
		t.Fatalf("grants=%s", gotGrants)
	}
}

func TestAstraAgentApprovalNotifyMultiChannel(t *testing.T) {
	gotGeneric := make(chan map[string]any, 1)
	gotFeishu := make(chan map[string]any, 1)
	gotWecom := make(chan map[string]any, 1)
	gotDing := make(chan map[string]any, 1)
	generic := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Astra-Webhook-Secret") != "gsec" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		gotGeneric <- m
	}))
	defer generic.Close()
	feishu := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		gotFeishu <- m
	}))
	defer feishu.Close()
	wecom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		gotWecom <- m
	}))
	defer wecom.Close()
	ding := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		m["_timestamp"] = r.URL.Query().Get("timestamp")
		m["_sign"] = r.URL.Query().Get("sign")
		gotDing <- m
	}))
	defer ding.Close()

	cfg := []map[string]any{
		{"type": "webhook", "url": generic.URL, "secret": "gsec"},
		{"type": "feishu", "url": feishu.URL, "secret": "fsec"},
		{"type": "wecom", "url": wecom.URL},
		{"type": "dingtalk", "url": ding.URL, "secret": "dsec"},
	}
	rawCfg, _ := json.Marshal(cfg)
	t.Setenv("ASTRA_AGENT_NOTIFY_CHANNELS", string(rawCfg))
	t.Setenv("ASTRA_AGENT_APPROVAL_WEBHOOK", "")
	t.Setenv("ASTRA_AGENT_APPROVAL_WEBHOOK_SECRET", "")
	pa := &astraAgentPendingApproval{Step: 2, Action: "write_file", Input: `{"path":"a.txt"}`, RequestedAt: 123}
	astraAgentNotifyApprovalWebhook(17, 19, &model.AstraAgentTask{Id: 17, Title: "多渠道通知", Model: "m", Group: "g"}, pa)

	select {
	case m := <-gotGeneric:
		if m["type"] != "agent_waiting_approval" || m["task_id"].(float64) != 17 {
			t.Fatalf("generic=%+v", m)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("generic webhook not received")
	}
	select {
	case m := <-gotFeishu:
		if m["msg_type"] != "interactive" {
			t.Fatalf("feishu=%+v", m)
		}
		ts, _ := m["timestamp"].(string)
		if ts == "" || m["sign"] != astraAgentFeishuSign(ts, "fsec") {
			t.Fatalf("feishu sign invalid: %+v", m)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("feishu not received")
	}
	select {
	case m := <-gotWecom:
		if m["msgtype"] != "markdown" {
			t.Fatalf("wecom=%+v", m)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("wecom not received")
	}
	select {
	case m := <-gotDing:
		if m["msgtype"] != "markdown" {
			t.Fatalf("dingtalk=%+v", m)
		}
		ts, _ := m["_timestamp"].(string)
		if ts == "" || m["_sign"] != astraAgentDingTalkSign(ts, "dsec") {
			t.Fatalf("dingtalk sign invalid: %+v", m)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("dingtalk not received")
	}

	// 兼容旧的逗号分隔 webhook 配置。
	gotLegacy := make(chan struct{}, 1)
	legacy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotLegacy <- struct{}{}
	}))
	defer legacy.Close()
	t.Setenv("ASTRA_AGENT_NOTIFY_CHANNELS", "")
	t.Setenv("ASTRA_AGENT_APPROVAL_WEBHOOK", legacy.URL)
	t.Setenv("ASTRA_AGENT_APPROVAL_WEBHOOK_SECRET", "sec")
	channels := astraAgentApprovalNotifyChannels()
	if len(channels) != 1 || channels[0].Type != "webhook" || channels[0].Secret != "sec" {
		t.Fatalf("legacy channels=%+v", channels)
	}
}
