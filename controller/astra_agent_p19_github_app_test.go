package controller

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
)

func astraAgentTestRSAKeyPEM(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	block := &pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}
	return string(pem.EncodeToMemory(block))
}

func TestAstraAgentGitHubAppInstallationsAndRepositories(t *testing.T) {
	pemKey := astraAgentTestRSAKeyPEM(t)
	var mu sync.Mutex
	calls := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/app/installations":
			auth := r.Header.Get("Authorization")
			if !strings.HasPrefix(auth, "Bearer ey") {
				http.Error(w, `{"message":"bad jwt"}`, http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`[
				{"id":99,"account":{"login":"acme","type":"Organization"},"repository_selection":"selected","html_url":"https://github.com/organizations/acme/settings/installations/99","suspended_at":null,"created_at":"2026-01-01T00:00:00Z"},
				{"id":100,"account":{"login":"other","type":"User"},"repository_selection":"all","html_url":"https://github.com/settings/installations/100","suspended_at":"2026-02-01T00:00:00Z"}
			]`))
		case r.Method == http.MethodPost && r.URL.Path == "/app/installations/99/access_tokens":
			if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ey") {
				http.Error(w, `{"message":"bad jwt"}`, http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"token":"inst-token-99","expires_at":"2099-01-01T00:00:00Z"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/installation/repositories":
			if r.Header.Get("Authorization") != "Bearer inst-token-99" {
				http.Error(w, `{"message":"bad token"}`, http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"total_count":2,"repositories":[
				{"id":1,"full_name":"acme/demo","private":true,"default_branch":"main","html_url":"https://github.com/acme/demo","permissions":{"push":true,"admin":true}},
				{"id":2,"full_name":"acme/docs","private":false,"default_branch":"master","html_url":"https://github.com/acme/docs","permissions":{"push":false}}
			]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	h := &model.AstraAgentGitHook{Provider: "github", Repo: "acme/demo", APIBase: srv.URL, GitHubAppId: 12345, GitHubInstallationId: 99, GitHubAppPrivateKey: pemKey}
	items, err := astraAgentGHListInstallations(h)
	if err != nil {
		t.Fatalf("list installations: %v", err)
	}
	if len(items) != 2 || items[0]["id"] != 99 || items[0]["account_login"] != "acme" || items[0]["account_type"] != "Organization" || items[0]["repository_selection"] != "selected" || items[0]["suspended"] != false {
		t.Fatalf("unexpected installations: %#v", items)
	}
	if items[1]["suspended"] != true || items[1]["account_login"] != "other" {
		t.Fatalf("suspended installation not flagged: %#v", items[1])
	}
	data, err := astraAgentGHListRepositories(h, 99, 1)
	if err != nil {
		t.Fatalf("list repos: %v", err)
	}
	repos, _ := data["repositories"].([]gin.H)
	if data["total_count"] != 2 || len(repos) != 2 || repos[0]["full_name"] != "acme/demo" || repos[0]["private"] != true || repos[1]["default_branch"] != "master" {
		t.Fatalf("unexpected repos: %#v", data)
	}
	if len(calls) != 3 || calls[0] != "GET /app/installations" || calls[1] != "POST /app/installations/99/access_tokens" || calls[2] != "GET /installation/repositories" {
		t.Fatalf("unexpected calls: %v", calls)
	}
	if _, err := astraAgentGHListRepositories(h, 0, 1); err == nil {
		t.Fatal("missing installation id must fail")
	}
}

func TestAstraAgentVerifyGitHubPAT(t *testing.T) {
	const token = "ghp_secret_token_value"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/acme/demo" || r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"full_name":"acme/demo","private":true,"default_branch":"main","html_url":"https://github.com/acme/demo","permissions":{"push":true,"pull":true}}`))
	}))
	defer srv.Close()
	h := &model.AstraAgentGitHook{Provider: "github", Repo: "acme/demo", APIBase: srv.URL, AccessToken: token, GateMode: "check_run"}
	res, err := astraAgentVerifyGitHubHook(h)
	if err != nil {
		t.Fatalf("verify pat: %v", err)
	}
	if res["auth_mode"] != "pat" || res["can_push"] != true || res["can_create_pr"] != true || res["can_review"] != true || res["can_check_run"] != false || res["default_branch"] != "main" {
		t.Fatalf("unexpected pat result: %#v", res)
	}
	warnings, _ := res["warnings"].([]string)
	joined := strings.Join(warnings, "；")
	if !strings.Contains(joined, "PAT") || !strings.Contains(joined, "Check Run") {
		t.Fatalf("expected PAT/check run warning, got %v", warnings)
	}
	raw, _ := json.Marshal(res)
	if strings.Contains(string(raw), token) {
		t.Fatalf("token leaked in verify result: %s", raw)
	}
}

func TestAstraAgentVerifyGitHubApp(t *testing.T) {
	pemKey := astraAgentTestRSAKeyPEM(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/demo/installation":
			if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ey") {
				http.Error(w, `{"message":"bad jwt"}`, http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"id":77,"permissions":{"contents":"write","pull_requests":"write","checks":"write","statuses":"write"},"suspended_at":null}`))
		case r.Method == http.MethodPost && r.URL.Path == "/app/installations/77/access_tokens":
			_, _ = w.Write([]byte(`{"token":"inst-77","expires_at":"2099-01-01T00:00:00Z"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/demo":
			if r.Header.Get("Authorization") != "Bearer inst-77" {
				http.Error(w, `{"message":"bad token"}`, http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"full_name":"acme/demo","private":true,"default_branch":"main","html_url":"https://github.com/acme/demo","permissions":{"push":false,"pull":true}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	h := &model.AstraAgentGitHook{Provider: "github", Repo: "acme/demo", APIBase: srv.URL, GitHubAppId: 888, GitHubInstallationId: 77, GitHubAppPrivateKey: pemKey, GateMode: "check_run"}
	res, err := astraAgentVerifyGitHubHook(h)
	if err != nil {
		t.Fatalf("verify app: %v", err)
	}
	if res["auth_mode"] != "github_app" || res["can_push"] != true || res["can_create_pr"] != true || res["can_review"] != true || res["can_check_run"] != true {
		t.Fatalf("unexpected app result: %#v", res)
	}
	if perms, ok := res["app_permissions"].(map[string]any); !ok || perms["checks"] != "write" {
		t.Fatalf("app permissions missing: %#v", res["app_permissions"])
	}
}

func TestAstraAgentVerifyGitLabAndGitee(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/v4/projects/group/proj"):
			if r.Header.Get("PRIVATE-TOKEN") != "gl-token" {
				http.Error(w, `{"message":"unauthorized"}`, http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"web_url":"https://gitlab.com/group/proj","default_branch":"main","visibility":"private","permissions":{"project_access":{"access_level":30}}}`))
		case strings.HasPrefix(r.URL.Path, "/api/v5/repos/acme/demo"):
			if r.URL.Query().Get("access_token") != "gitee-token" {
				http.Error(w, `{"message":"unauthorized"}`, http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"html_url":"https://gitee.com/acme/demo","default_branch":"master","private":false,"permission":{"admin":false,"push":true,"pull":true}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	gl := &model.AstraAgentGitHook{Provider: "gitlab", Repo: "group/proj", APIBase: srv.URL, AccessToken: "gl-token"}
	res, err := astraAgentVerifyGitLabHook(gl)
	if err != nil || res["can_push"] != true || res["can_create_pr"] != true || res["access_level"] != 30 {
		t.Fatalf("gitlab verify = %#v, %v", res, err)
	}
	ge := &model.AstraAgentGitHook{Provider: "gitee", Repo: "acme/demo", APIBase: srv.URL + "/api/v5", AccessToken: "gitee-token"}
	res, err = astraAgentVerifyGiteeHook(ge)
	if err != nil || res["can_push"] != true || res["can_create_pr"] != true || res["default_branch"] != "master" {
		t.Fatalf("gitee verify = %#v, %v", res, err)
	}
	// 仓库不存在时不能把 access_token 拼进错误信息。
	bad := &model.AstraAgentGitHook{Provider: "gitee", Repo: "acme/missing", APIBase: srv.URL + "/api/v5", AccessToken: "gitee-token"}
	_, err = astraAgentVerifyGiteeHook(bad)
	if err == nil || strings.Contains(err.Error(), "gitee-token") {
		t.Fatalf("gitee error must not leak token: %v", err)
	}
}

func TestAstraAgentVerifyGitLabLowPermission(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"web_url":"https://gitlab.com/group/proj","default_branch":"main","permissions":{"project_access":{"access_level":20}}}`))
	}))
	defer srv.Close()
	h := &model.AstraAgentGitHook{Provider: "gitlab", Repo: "group/proj", APIBase: srv.URL, AccessToken: "tok"}
	res, err := astraAgentVerifyGitLabHook(h)
	if err != nil {
		t.Fatal(err)
	}
	if res["can_push"] != false || res["can_create_pr"] != false || res["access_level"] != 20 {
		t.Fatalf("unexpected low-permission result: %#v", res)
	}
	warnings, _ := res["warnings"].([]string)
	if len(warnings) == 0 || !strings.Contains(strings.Join(warnings, "；"), "Developer") {
		t.Fatalf("expected permission warning, got %v", warnings)
	}
}
