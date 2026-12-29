package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTaskDetailPathUsesCIMountForProjectTokens(t *testing.T) {
	cases := []struct {
		isCI bool
		id   int
		want string
	}{
		{true, 42, "/api/astra/agent/ci/tasks/42"},
		{false, 42, "/api/astra/agent/tasks/42"},
	}
	for _, tc := range cases {
		if got := taskDetailPath(tc.isCI, tc.id); got != tc.want {
			t.Fatalf("taskDetailPath(%v, %d) = %q, want %q", tc.isCI, tc.id, got, tc.want)
		}
	}
}

func TestCheckArtifactContent(t *testing.T) {
	if why := checkArtifactContent("main.go", "package main\nfunc add(a, b int) int { return a + b }", []string{"func add", "RETURN A + B"}); why != "" {
		t.Fatalf("unexpected failure: %s", why)
	}
	if why := checkArtifactContent("main.go", "package main", []string{"func add"}); !strings.Contains(why, "未包含预期文本") {
		t.Fatalf("missing needle should fail, got %q", why)
	}
}

func TestFetchArtifactContent(t *testing.T) {
	var gotAuth, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		_, _ = w.Write([]byte("hello artifact"))
	}))
	defer srv.Close()
	body, err := fetchArtifactContent(srv.Client(), srv.URL, "pat_test", 7, "report.md")
	if err != nil || body != "hello artifact" {
		t.Fatalf("fetch failed: body=%q err=%v", body, err)
	}
	if gotAuth != "Bearer pat_test" || gotPath != "/api/astra/agent/tasks/7/artifacts/report.md" {
		t.Fatalf("unexpected request auth=%q path=%q", gotAuth, gotPath)
	}
}
