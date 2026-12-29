package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/badhope/astra/model"
)

func TestAstraAgentP13GitLabInlineDiscussions(t *testing.T) {
	var mu sync.Mutex
	notes, versions, discussions := 0, 0, 0
	var gotPos map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("PRIVATE-TOKEN") != "tok" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/merge_requests/5/notes"):
			notes++
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":1}`))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/merge_requests/5/versions"):
			versions++
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"id":11,"base_sha":"base123","head_sha":"head456","start_sha":"start789"}]`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/merge_requests/5/discussions"):
			discussions++
			var body struct {
				Body     string         `json:"body"`
				Position map[string]any `json:"position"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotPos = body.Position
			if !strings.Contains(body.Body, "Bug") {
				http.Error(w, "missing body", http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"disc1"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	h := &model.AstraAgentGitHook{Provider: "gitlab", Repo: "group/proj", APIBase: srv.URL, AccessToken: "tok"}
	review := &model.AstraAgentReview{Id: 3, Number: 5, Verdict: "block", Summary: "需要修复", BlockOn: "high", Repo: "group/proj"}
	findings := []astraAgentReviewFinding{
		{Severity: "high", Path: "a.go", Line: 10, Title: "Bug", Body: "Fix it", Rule: "rules/security", Inline: true},
		{Severity: "low", Path: "b.go", Line: 0, Title: "Note", Body: "No line", Inline: false},
	}
	err := astraAgentReviewPost(h, review, findings)
	if err != nil {
		t.Fatalf("post failed: %v", err)
	}
	if notes != 1 || versions != 1 || discussions != 1 {
		t.Fatalf("unexpected calls notes=%d versions=%d discussions=%d", notes, versions, discussions)
	}
	if gotPos["base_sha"] != "base123" || gotPos["head_sha"] != "head456" || gotPos["start_sha"] != "start789" ||
		gotPos["new_path"] != "a.go" || gotPos["new_line"] != float64(10) || gotPos["position_type"] != "text" {
		t.Fatalf("unexpected position: %#v", gotPos)
	}
}

func TestAstraAgentP13GitLabInlineFailureSurfaces(t *testing.T) {
	discussions := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/notes"):
			_, _ = w.Write([]byte(`{}`))
		case strings.HasSuffix(r.URL.Path, "/versions"):
			_, _ = w.Write([]byte(`[{"base_sha":"b","head_sha":"h","start_sha":"s"}]`))
		case strings.HasSuffix(r.URL.Path, "/discussions"):
			discussions++
			http.Error(w, "line rejected", http.StatusUnprocessableEntity)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	h := &model.AstraAgentGitHook{Provider: "gitlab", Repo: "group/proj", APIBase: srv.URL, AccessToken: "tok"}
	review := &model.AstraAgentReview{Number: 5, Verdict: "warn", Summary: "s"}
	err := astraAgentReviewPost(h, review, []astraAgentReviewFinding{{Severity: "high", Path: "a.go", Line: 2, Title: "t", Body: "b", Inline: true}})
	if err == nil || !strings.Contains(err.Error(), "行级讨论发布失败") || discussions != 1 {
		t.Fatalf("expected surfaced discussion failure, got err=%v calls=%d", err, discussions)
	}
}

func TestAstraAgentP13ValidateCloneURL(t *testing.T) {
	if _, err := astraAgentP13ValidateCloneURL("http://127.0.0.1:9999/repo.git", "http://127.0.0.1:8888"); err != nil {
		t.Fatalf("loopback http should be allowed: %v", err)
	}
	if _, err := astraAgentP13ValidateCloneURL("http://example.com/repo.git", "https://api.github.com"); err == nil {
		t.Fatalf("public http should be rejected")
	}
	if _, err := astraAgentP13ValidateCloneURL("file:///tmp/repo.git", "http://127.0.0.1:8888"); err == nil {
		t.Fatalf("file scheme should be rejected")
	}
	if _, err := astraAgentP13ValidateCloneURL("https://user:pass@github.com/a/b.git", "https://api.github.com"); err == nil {
		t.Fatalf("embedded credentials should be rejected")
	}
}
