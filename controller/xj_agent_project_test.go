package controller

import (
	"strings"
	"testing"
)

func TestXjAgentProjectValidation(t *testing.T) {
	good := []string{
		"https://github.com/octocat/Hello-World",
		"https://github.com/octocat/Hello-World.git",
		"https://gitee.com/owner/repo/",
		"https://gitcode.com/owner/repo",
	}
	for _, raw := range good {
		got, err := xjAgentValidateRepoURL(raw)
		if err != nil || !strings.HasSuffix(got, ".git") || !strings.HasPrefix(got, "https://") {
			t.Fatalf("repo url %q got %q err %v", raw, got, err)
		}
	}
	bad := []string{
		"http://github.com/octocat/Hello-World",
		"https://127.0.0.1/a/b.git",
		"https://github.com:8443/a/b.git",
		"https://user:pass@github.com/a/b.git",
		"https://evil.com/a/b.git",
		"https://github.com/onlyone",
		"https://github.com/a/../b.git",
		"ssh://git@github.com/a/b.git",
	}
	for _, raw := range bad {
		if got, err := xjAgentValidateRepoURL(raw); err == nil {
			t.Fatalf("unsafe repo url %q accepted as %q", raw, got)
		}
	}
	for _, b := range []string{"main", "release/v1.2", "feature_abc-9"} {
		if _, err := xjAgentValidateGitBranch(b); err != nil {
			t.Fatalf("branch %q should be valid: %v", b, err)
		}
	}
	for _, b := range []string{"-upload-pack", "a..b", "a//b", "x;rm -rf /", "a b", "a/"} {
		if _, err := xjAgentValidateGitBranch(b); err == nil {
			t.Fatalf("branch %q should be rejected", b)
		}
	}
	if _, err := xjAgentValidateProjectName("  "); err == nil {
		t.Fatal("empty project name must fail")
	}
	if _, err := xjAgentValidateProjectName(strings.Repeat("长", 61)); err == nil {
		t.Fatal("too long project name must fail")
	}
}

func TestXjAgentProjectWorkspacePath(t *testing.T) {
	ok := "project-12-0123456789abcdef"
	dir, valid := xjAgentProjectWorkspacePath(12, ok)
	if !valid || !strings.HasSuffix(dir, "/"+ok) {
		t.Fatalf("valid project workspace rejected: %q %v", dir, valid)
	}
	for _, bad := range []string{"", "../x", "project-13-0123456789abcdef", "project-12-xyz", "task-12-0123456789abcdef"} {
		if _, valid := xjAgentProjectWorkspacePath(12, bad); valid {
			t.Fatalf("bad project workspace %q accepted", bad)
		}
	}
}

func TestXjAgentProjectMemoryValidation(t *testing.T) {
	got, err := xjAgentNormalizeProjectMemory("  line1\r\nline2  ")
	if err != nil || got != "line1\nline2" {
		t.Fatalf("normalize memory got %q err %v", got, err)
	}
	if _, err := xjAgentNormalizeProjectMemory(strings.Repeat("长", xjAgentProjectMaxMemory+1)); err == nil {
		t.Fatal("oversized project memory must fail")
	}
}
