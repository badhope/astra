package controller

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAstraAgentDiagnosticsTool(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, content string) {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("main.go", "package main\nfunc broken( {\n")
	write("bad.json", `{"a": 1,}`)
	write("app.py", "def broken(:\n    pass\n")
	write("run.sh", "if [ 1 = 1 ]; then\n  echo hi\n")
	out, err := astraAgentDiagnosticsTool(context.Background(), dir, `{}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"main.go:", "bad.json:", "app.py:", "run.sh:"} {
		if !strings.Contains(out, want) {
			t.Fatalf("diagnostics missing %q:\n%s", want, out)
		}
	}
	// 修复后应通过。
	write("main.go", "package main\nfunc ok() {}\n")
	write("bad.json", `{"a": 1}`)
	write("app.py", "def ok():\n    pass\n")
	write("run.sh", "if [ 1 = 1 ]; then\n  echo hi\nfi\n")
	out2, err := astraAgentDiagnosticsTool(context.Background(), dir, `{"max_files":50}`)
	if err != nil || !strings.Contains(out2, "诊断通过") {
		t.Fatalf("fixed workspace should pass: err=%v out=%s", err, out2)
	}
	if _, err := astraAgentDiagnosticsTool(context.Background(), dir, `{"path":"../"}`); err == nil {
		t.Fatal("path traversal must be rejected")
	}
}
