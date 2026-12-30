package controller

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAstraAgentRepoMapTool(t *testing.T) {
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

	out, err := astraAgentRepoMapTool(dir, `{"max_files":50,"max_symbols":50}`)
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
	if _, err := astraAgentRepoMapTool(dir, `{"path":"../"}`); err == nil {
		t.Fatal("path traversal must be rejected")
	}
	// 限制符号数并触发截断提示。
	out2, err := astraAgentRepoMapTool(dir, `{"max_symbols":1}`)
	if err != nil || !strings.Contains(out2, "已截断") {
		t.Fatalf("symbol limit truncation missing: err=%v out=%s", err, out2)
	}
}

func TestAstraAgentFindSymbolAndReferences(t *testing.T) {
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
	write("docs/note.md", "Server 启动说明\ninitialize 不应命中 init 引用\n")
	write("node_modules/skip/index.js", "function skipped() {}\n")

	out, err := astraAgentFindSymbolTool(dir, `{"query":"Server","exact":true}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "main.go:3: type Server") || strings.Contains(out, "skip") {
		t.Fatalf("unexpected find_symbol result:\n%s", out)
	}
	out, err = astraAgentFindSymbolTool(dir, `{"query":"run","kind":"def"}`)
	if err != nil || !strings.Contains(out, "pkg/app.py:4: def run") {
		t.Fatalf("find_symbol with kind failed: err=%v out=%s", err, out)
	}
	out, err = astraAgentFindSymbolTool(dir, `{"query":"worker"}`)
	if err != nil || !strings.Contains(out, "pkg/app.py:1: class Worker") {
		t.Fatalf("case-insensitive find_symbol failed: err=%v out=%s", err, out)
	}
	if _, err := astraAgentFindSymbolTool(dir, `{"path":"../","query":"x"}`); err == nil {
		t.Fatal("find_symbol path traversal must be rejected")
	}

	refs, err := astraAgentFindReferencesTool(dir, `{"query":"Server"}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"main.go:3:", "main.go:5:", "docs/note.md:1:"} {
		if !strings.Contains(refs, want) {
			t.Fatalf("references missing %q:\n%s", want, refs)
		}
	}
	if strings.Contains(refs, "skipped") {
		t.Fatalf("references should skip node_modules:\n%s", refs)
	}
	refs, err = astraAgentFindReferencesTool(dir, `{"query":"init","glob":"*.ts"}`)
	if err != nil || !strings.Contains(refs, "web/ui.ts:3:") || strings.Contains(refs, "note.md") {
		t.Fatalf("glob/case find_references failed: err=%v out=%s", err, refs)
	}
	if _, err := astraAgentFindReferencesTool(dir, `{"path":"../","query":"Server"}`); err == nil {
		t.Fatal("find_references path traversal must be rejected")
	}
}

func TestAstraAgentRepoMapRanksReferencedFiles(t *testing.T) {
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
	write("a_unused.go", "package main\n// "+strings.Repeat("padding ", 90)+"\nfunc UnusedHelper() {}\n")
	write("z_used.go", "package main\nfunc UsedEverywhere() {}\n")
	write("main.go", "package main\nfunc main() { UsedEverywhere() }\n")
	out, err := astraAgentRepoMapTool(dir, `{"max_files":10,"max_symbols":20,"max_chars":4000}`)
	if err != nil {
		t.Fatal(err)
	}
	zi := strings.Index(out, "z_used.go")
	ai := strings.Index(out, "a_unused.go")
	if zi < 0 || ai < 0 || zi > ai {
		t.Fatalf("referenced file should rank before unused file:\n%s", out)
	}
	// max_chars 很小时只输出部分文件并给截断提示
	for i := 0; i < 20; i++ {
		write(fmt.Sprintf("extra/file_%02d.go", i), fmt.Sprintf("package extra\nfunc ExtraFunctionNumber%02d() {}\n", i))
	}
	short, err := astraAgentRepoMapTool(dir, `{"max_files":50,"max_symbols":50,"max_chars":500}`)
	if err != nil || !strings.Contains(short, "已截断") {
		t.Fatalf("max_chars truncation missing: err=%v out=%s", err, short)
	}
}
