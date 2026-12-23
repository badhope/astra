package controller

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestXjAgentRepoMapTool(t *testing.T) {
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
	write("main.go", "package main\n\ntype Server struct{}\n\nfunc (s *Server) Start() error {\n\treturn nil\n}\n\nfunc helper() {}\n")
	write("pkg/app.py", "class Worker:\n    pass\n\ndef run():\n    pass\n")
	write("web/ui.ts", "export class Panel {}\nexport function render() {}\nexport const init = () => {}\n")
	write("node_modules/skip/index.js", "function skipped() {}\n")
	write(".hidden/secret.go", "func hidden() {}\n")
	write("README.md", "# title\n")

	out, err := xjAgentRepoMapTool(dir, `{"max_files":50,"max_symbols":50}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"main.go", "func Start", "type Server", "func helper", "pkg/app.py", "class Worker", "def run", "web/ui.ts", "class Panel", "function render", "const init()"} {
		if !strings.Contains(out, want) {
			t.Fatalf("repo map missing %q:\n%s", want, out)
		}
	}
	for _, bad := range []string{"skipped", "hidden"} {
		if strings.Contains(out, bad) {
			t.Fatalf("repo map should skip %s:\n%s", bad, out)
		}
	}
	if _, err := xjAgentRepoMapTool(dir, `{"path":"../"}`); err == nil {
		t.Fatal("path traversal must be rejected")
	}
	// 限制符号数并触发截断提示。
	out2, err := xjAgentRepoMapTool(dir, `{"max_symbols":1}`)
	if err != nil || !strings.Contains(out2, "已截断") {
		t.Fatalf("symbol limit truncation missing: err=%v out=%s", err, out2)
	}
}
