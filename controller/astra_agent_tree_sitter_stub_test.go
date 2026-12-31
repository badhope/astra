//go:build !cgo

package controller

import (
	"os"
	"strings"
	"testing"
)

func TestAstraAgentTreeSitterStubFallback(t *testing.T) {
	if _, _, ok := astraRepoMapASTExtract("a.go", "package p\nfunc Real() {}\n"); ok {
		t.Fatal("stub must report ok=false")
	}
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/a.go", []byte("package p\nfunc Real() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := astraAgentRepoMapTool(dir, `{}`)
	if err != nil || !strings.Contains(out, "func Real") {
		t.Fatalf("regex fallback repo map failed: out=%q err=%v", out, err)
	}
	out2, err := astraAgentFindSymbolTool(dir, `{"query":"Real"}`)
	if err != nil || !strings.Contains(out2, "a.go:2: func Real") {
		t.Fatalf("regex fallback find_symbol failed: out=%q err=%v", out2, err)
	}
}
