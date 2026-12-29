package controller

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/badhope/astra/model"
)

func TestAstraAgentPRResolveRemoteURL(t *testing.T) {
	project := &model.AstraAgentProject{RepoUrl: "https://github.com/acme/demo.git"}
	h := &model.AstraAgentGitHook{Provider: "github", Repo: "acme/demo"}
	got, err := astraAgentPRResolveRemoteURL(project, h)
	if err != nil || got != "https://github.com/acme/demo.git" {
		t.Fatalf("github remote = %q, %v", got, err)
	}
	// 项目未填地址时按仓库自动化推导。
	got, err = astraAgentPRResolveRemoteURL(&model.AstraAgentProject{}, h)
	if err != nil || got != "https://github.com/acme/demo.git" {
		t.Fatalf("github derived remote = %q, %v", got, err)
	}
	gl := &model.AstraAgentGitHook{Provider: "gitlab", Repo: "group/proj", APIBase: "https://gitlab.example.com"}
	got, err = astraAgentPRResolveRemoteURL(&model.AstraAgentProject{}, gl)
	if err != nil || got != "https://gitlab.example.com/group/proj.git" {
		t.Fatalf("gitlab derived remote = %q, %v", got, err)
	}
	ge := &model.AstraAgentGitHook{Provider: "gitee", Repo: "acme/demo"}
	got, err = astraAgentPRResolveRemoteURL(&model.AstraAgentProject{}, ge)
	if err != nil || got != "https://gitee.com/acme/demo.git" {
		t.Fatalf("gitee derived remote = %q, %v", got, err)
	}
	// 非回环 HTTP 仓库地址必须拒绝。
	if _, err := astraAgentPRResolveRemoteURL(&model.AstraAgentProject{RepoUrl: "http://evil.example.com/acme/demo.git"}, h); err == nil {
		t.Fatal("insecure non-loopback remote must be rejected")
	}
}

func TestAstraAgentPRHookReady(t *testing.T) {
	cases := []struct {
		h    *model.AstraAgentGitHook
		want bool
	}{
		{&model.AstraAgentGitHook{Enabled: true, Provider: "github", Repo: "a/b"}, false},
		{&model.AstraAgentGitHook{Enabled: false, Provider: "github", Repo: "a/b", AccessToken: "t"}, false},
		{&model.AstraAgentGitHook{Enabled: true, Provider: "github", Repo: "a/b", AccessToken: "t"}, true},
		{&model.AstraAgentGitHook{Enabled: true, Provider: "github", Repo: "a/b", GitHubAppId: 1, GitHubInstallationId: 2, GitHubAppPrivateKey: "k"}, true},
		{&model.AstraAgentGitHook{Enabled: true, Provider: "gitlab", Repo: "a/b"}, false},
		{&model.AstraAgentGitHook{Enabled: true, Provider: "gitlab", Repo: "a/b", AccessToken: "t"}, true},
		{&model.AstraAgentGitHook{Enabled: true, Provider: "gitee", Repo: "a/b", AccessToken: "t"}, true},
		{&model.AstraAgentGitHook{Enabled: true, Provider: "gitcode", Repo: "a/b", AccessToken: "t"}, false},
	}
	for i, tc := range cases {
		if got := astraAgentPRHookReady(tc.h); got != tc.want {
			t.Fatalf("case %d: ready = %v want %v", i, got, tc.want)
		}
	}
}

func TestAstraAgentPRCreateRemoteProviders(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	var lastPath, lastAuth string
	var lastBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		lastPath = r.URL.EscapedPath()
		lastAuth = firstNonEmpty(r.Header.Get("PRIVATE-TOKEN"), r.Header.Get("Authorization"))
		lastBody = nil
		_ = json.NewDecoder(r.Body).Decode(&lastBody)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/v5/repos/acme/demo/pulls"):
			_, _ = w.Write([]byte(`{"html_url":"https://gitee.com/acme/demo/pulls/7","number":7,"state":"open"}`))
		case strings.Contains(r.URL.Path, "/api/v4/projects/") && strings.HasSuffix(r.URL.Path, "/merge_requests"):
			_, _ = w.Write([]byte(`{"web_url":"https://gitlab.example.com/group/proj/-/merge_requests/9","iid":9,"state":"opened"}`))
		case strings.HasSuffix(r.URL.Path, "/repos/acme/demo/pulls"):
			_, _ = w.Write([]byte(`{"html_url":"https://github.com/acme/demo/pull/42","number":42,"state":"open"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	gh := &model.AstraAgentGitHook{Provider: "github", Repo: "acme/demo", APIBase: srv.URL}
	res, err := astraAgentPRCreateRemote(gh, "gh-token", "feature/x", "main", "标题", "正文", false)
	if err != nil || res.URL != "https://github.com/acme/demo/pull/42" || res.Number != 42 || res.State != "open" {
		t.Fatalf("github create = %+v, %v", res, err)
	}
	if lastPath != "/repos/acme/demo/pulls" || lastAuth != "Bearer gh-token" || lastBody["head"] != "feature/x" || lastBody["base"] != "main" || lastBody["draft"] != false {
		t.Fatalf("github request mismatch path=%s auth=%s body=%#v", lastPath, lastAuth, lastBody)
	}

	gl := &model.AstraAgentGitHook{Provider: "gitlab", Repo: "group/proj", APIBase: srv.URL}
	res, err = astraAgentPRCreateRemote(gl, "gl-token", "feature/x", "main", "标题", "正文", false)
	if err != nil || res.URL != "https://gitlab.example.com/group/proj/-/merge_requests/9" || res.Number != 9 || res.State != "open" {
		t.Fatalf("gitlab create = %+v, %v", res, err)
	}
	if lastPath != "/api/v4/projects/group%2Fproj/merge_requests" || lastAuth != "gl-token" || lastBody["source_branch"] != "feature/x" || lastBody["target_branch"] != "main" {
		t.Fatalf("gitlab request mismatch path=%s auth=%s body=%#v", lastPath, lastAuth, lastBody)
	}

	ge := &model.AstraAgentGitHook{Provider: "gitee", Repo: "acme/demo", APIBase: srv.URL + "/api/v5"}
	res, err = astraAgentPRCreateRemote(ge, "gitee-token", "feature/x", "main", "标题", "正文", false)
	if err != nil || res.URL != "https://gitee.com/acme/demo/pulls/7" || res.Number != 7 {
		t.Fatalf("gitee create = %+v, %v", res, err)
	}
	if lastPath != "/api/v5/repos/acme/demo/pulls" || lastBody["access_token"] != "gitee-token" || lastBody["head"] != "feature/x" {
		t.Fatalf("gitee request mismatch path=%s body=%#v", lastPath, lastBody)
	}
	if calls != 3 {
		t.Fatalf("calls = %d", calls)
	}
}

func TestAstraAgentPRCreateRemoteErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"message":"A pull request already exists for acme:feature/x."}`))
	}))
	defer srv.Close()
	h := &model.AstraAgentGitHook{Provider: "github", Repo: "acme/demo", APIBase: srv.URL}
	_, err := astraAgentPRCreateRemote(h, "t", "feature/x", "main", "标题", "正文", false)
	if err == nil {
		t.Fatal("expected error")
	}
	var he *astraAgentPRHTTPError
	if !errors.As(err, &he) || he.Status != http.StatusUnprocessableEntity || !strings.Contains(he.Message, "already exists") {
		t.Fatalf("unexpected error: %#v", err)
	}
	if _, err := astraAgentPRCreateRemote(&model.AstraAgentGitHook{Provider: "gitlab", Repo: "a/b"}, "", "f", "main", "t", "b", false); err == nil {
		t.Fatal("missing token must fail")
	}
}

func TestAstraAgentPRDefaultTitleAndBody(t *testing.T) {
	if got := astraAgentPRDefaultTitle(nil); got == "" {
		t.Fatal("empty default title")
	}
	task := &model.AstraAgentTask{Id: 12, Title: "  支持 OAuth  ", Prompt: "p", Goal: "接入 OAuth", AcceptanceCriteria: "单测通过", GoalStatus: "passed", Result: "已实现并补充测试"}
	title := astraAgentPRDefaultTitle(task)
	if title != "支持 OAuth" {
		t.Fatalf("title = %q", title)
	}
	body := astraAgentPRDefaultBody(task, &model.AstraAgentProject{Name: "Astra"}, "feature/oauth", "main")
	for _, want := range []string{"#12", "feature/oauth", "main", "接入 OAuth", "单测通过", "已通过", "已实现并补充测试", "Astra"} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %q:\n%s", want, body)
		}
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
