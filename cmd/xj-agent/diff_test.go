package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildUnifiedPatch(t *testing.T) {
	files := []cliDiffFile{
		{Path: "hello.txt", Status: "modified", Diff: "--- a/hello.txt\n+++ b/hello.txt\n@@ -1,2 +1,2 @@\n hello\n-world\n+astra\n"},
		{Path: "new.txt", Status: "added", Diff: "--- a/new.txt\n+++ b/new.txt\n@@ -1,0 +1,2 @@\n+one\n+two\n"},
		{Path: "old.txt", Status: "deleted", Diff: "--- a/old.txt\n+++ b/old.txt\n@@ -1,2 +1,0 @@\n-bye\n-gone\n"},
	}
	patch, err := buildUnifiedPatch(files)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"--- a/hello.txt\n+++ b/hello.txt\n@@ -1,2 +1,2 @@",
		"--- /dev/null\n+++ b/new.txt\n@@ -0,0 +1,2 @@",
		"--- a/old.txt\n+++ /dev/null\n@@ -1,2 +0,0 @@",
	} {
		if !strings.Contains(patch, want) {
			t.Fatalf("patch missing %q:\n%s", want, patch)
		}
	}

	badCases := []cliDiffFile{
		{Path: "bin.dat", Status: "modified", Binary: true, Diff: "--- a/bin.dat\n+++ b/bin.dat\n"},
		{Path: "big.txt", Status: "modified", Diff: "--- a/big.txt\n+++ b/big.txt\n@@ -1,1 +1,1 @@\n…（diff 过长，已截断）\n"},
		{Path: "../evil.txt", Status: "modified", Diff: "--- a/../evil.txt\n+++ b/../evil.txt\n@@ -1,1 +1,1 @@\n-a\n+b\n"},
		{Path: "bad space.txt", Status: "modified", Diff: "--- a/bad space.txt\n+++ b/bad space.txt\n@@ -1,1 +1,1 @@\n-a\n+b\n"},
		{Path: "mismatch.txt", Status: "added", Diff: "--- a/mismatch.txt\n+++ b/mismatch.txt\n@@ -1,1 +1,1 @@\n-a\n+b\n"},
	}
	for _, bad := range badCases {
		if _, err := buildUnifiedPatch([]cliDiffFile{bad}); err == nil {
			t.Fatalf("expected patch build to reject %+v", bad)
		}
	}
}

func TestApplyPatchInTempRepo(t *testing.T) {
	gitPath, gitErr := exec.LookPath("git")
	_, patchErr := exec.LookPath("patch")
	if gitErr != nil && patchErr != nil {
		t.Skip("git and patch are both unavailable")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("hello\nworld\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "old.txt"), []byte("bye\ngone\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if gitErr == nil {
		cmd := exec.Command(gitPath, "-C", dir, "init", "-q")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git init failed: %v %s", err, out)
		}
	}
	res := cliDiffResult{
		From: "c1", To: "current", ChangedFiles: 3, Added: 2, Deleted: 4,
		Files: []cliDiffFile{
			{Path: "hello.txt", Status: "modified", Diff: "--- a/hello.txt\n+++ b/hello.txt\n@@ -1,2 +1,2 @@\n hello\n-world\n+astra\n"},
			{Path: "new.txt", Status: "added", Diff: "--- a/new.txt\n+++ b/new.txt\n@@ -1,0 +1,2 @@\n+one\n+two\n"},
			{Path: "old.txt", Status: "deleted", Diff: "--- a/old.txt\n+++ b/old.txt\n@@ -1,2 +1,0 @@\n-bye\n-gone\n"},
		},
	}
	if err := applyDiffToDir(cliDiffOptions{Dir: dir}, "c1", res); err != nil {
		t.Fatalf("apply failed: %v", err)
	}
	check := func(name, want string) {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if string(raw) != want {
			t.Fatalf("%s = %q, want %q", name, raw, want)
		}
	}
	check("hello.txt", "hello\nastra\n")
	check("new.txt", "one\ntwo\n")
	if _, err := os.Stat(filepath.Join(dir, "old.txt")); !os.IsNotExist(err) {
		t.Fatalf("old.txt should be removed: %v", err)
	}

	// 与当前本地内容不再匹配时必须失败，并且不做任何部分修改。
	if err := applyDiffToDir(cliDiffOptions{Dir: dir}, "c1", res); err == nil {
		t.Fatal("re-applying a stale patch should fail")
	}
	check("hello.txt", "hello\nastra\n")

	truncated := res
	truncated.Truncated = true
	if err := applyDiffToDir(cliDiffOptions{Dir: dir}, "c1", truncated); err == nil {
		t.Fatal("truncated diff must not be applied")
	}
}

func TestParseDiffArgs(t *testing.T) {
	opts, err := parseDiffArgs([]string{"12", "--apply", "--dir", "/tmp/repo", "--checkpoint=abc", "--against", "current"})
	if err != nil {
		t.Fatal(err)
	}
	if opts.TaskID != 12 || !opts.Apply || opts.Dir != "/tmp/repo" || opts.Checkpoint != "abc" || opts.Against != "current" {
		t.Fatalf("unexpected opts: %+v", opts)
	}
	opts2, err := parseDiffArgs([]string{"--stat", "34"})
	if err != nil || opts2.TaskID != 34 || !opts2.Stat {
		t.Fatalf("unexpected opts2: %+v err=%v", opts2, err)
	}
	if _, err := parseDiffArgs([]string{"12", "--apply", "--json"}); err == nil {
		t.Fatal("--apply and --json must conflict")
	}
	if _, err := parseDiffArgs([]string{"0"}); err == nil {
		t.Fatal("invalid task id should fail")
	}
}
