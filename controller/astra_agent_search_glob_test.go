package controller

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAstraAgentSearchFilesDoublestarGlob(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "a", "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a", "b", "deep.txt"), []byte("needle deep\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "top.txt"), []byte("needle top\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "top.md"), []byte("needle md\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	out, err := astraAgentSearchFilesTool(dir, `{"query":"needle","glob":"**/*.txt"}`)
	if err != nil {
		t.Fatalf("search_files: %v", err)
	}
	if !strings.Contains(out, "a/b/deep.txt:1:") || !strings.Contains(out, "top.txt:1:") {
		t.Fatalf("doublestar glob did not match nested file: %s", out)
	}
	if strings.Contains(out, "top.md") {
		t.Fatalf("glob should filter non-txt files: %s", out)
	}

	// 超过 6 层目录的文件仍不搜索（与原递归深度上限一致）。
	deepDir := filepath.Join(dir, "d1", "d2", "d3", "d4", "d5", "d6", "d7")
	if err := os.MkdirAll(deepDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(deepDir, "deep.txt"), []byte("needle beyond depth\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err = astraAgentSearchFilesTool(dir, `{"query":"needle","glob":"**/*.txt"}`)
	if err != nil {
		t.Fatalf("search_files: %v", err)
	}
	if strings.Contains(out, "d7/deep.txt") {
		t.Fatalf("depth beyond 6 should be skipped: %s", out)
	}
}
