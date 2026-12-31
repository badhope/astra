//go:build cgo

package controller

import (
	"os"
	"strings"
	"testing"
)

func TestAstraAgentTreeSitterSymbolsAndLines(t *testing.T) {
	py := "class Outer:\n    # def fake_comment():\n    def method(self):\n        def nested():\n            return 1\n        return nested\n"
	syms, refs, ok := astraRepoMapASTExtract("sample.py", py)
	if !ok {
		t.Fatal("python AST extraction unavailable")
	}
	want := []astraRepoMapSymbol{
		{Line: 1, Text: "class Outer"},
		{Line: 3, Text: "def method"},
		{Line: 4, Text: "def nested"},
	}
	if len(syms) != len(want) {
		t.Fatalf("symbols=%#v want %#v", syms, want)
	}
	for i := range want {
		if syms[i] != want[i] {
			t.Fatalf("symbol[%d]=%#v want %#v (all=%#v)", i, syms[i], want[i], syms)
		}
	}
	for _, s := range syms {
		if strings.Contains(s.Text, "fake_comment") {
			t.Fatalf("comment was parsed as symbol: %#v", syms)
		}
	}
	refSet := map[string]bool{}
	for _, r := range refs {
		refSet[r] = true
	}
	if !refSet["nested"] || !refSet["Outer"] {
		t.Fatalf("refs missing identifiers: %#v", refs)
	}
	if refSet["fake_comment"] {
		t.Fatalf("comment identifier leaked into refs: %#v", refs)
	}
}

func TestAstraAgentTreeSitterMultiLanguage(t *testing.T) {
	cases := []struct {
		file string
		src  string
		want []string
		deny []string
	}{
		{
			file: "a.go",
			src:  "package p\n// func CommentFake() {}\nfunc Real(x int) { f := func() {}; _ = f }\ntype Thing struct{}\n",
			want: []string{"func Real", "type Thing"},
			deny: []string{"CommentFake"},
		},
		{
			file: "a.js",
			src:  "// function fakeComment() {}\nexport const arrow = () => 1;\nexport function hello() {}\nclass Widget {}\n",
			want: []string{"const arrow()", "function hello", "class Widget"},
			deny: []string{"fakeComment"},
		},
		{
			file: "a.ts",
			src:  "// function fakeTs() {}\nexport interface Shape { area(): number }\nexport type Alias = string;\nexport function run(): void {}\n",
			want: []string{"interface Shape", "type Alias", "function run"},
			deny: []string{"fakeTs"},
		},
		{
			file: "a.tsx",
			src:  "export function App() { return <div/>; }\nconst Inner = () => null;\n",
			want: []string{"function App", "const Inner()"},
		},
		{
			file: "a.rs",
			src:  "// fn fake_rs() {}\npub fn run() {}\nstruct S;\nenum E { A }\ntrait T {}\n",
			want: []string{"fn run", "struct S", "enum E", "trait T"},
			deny: []string{"fake_rs"},
		},
	}
	for _, tc := range cases {
		syms, _, ok := astraRepoMapASTExtract(tc.file, tc.src)
		if !ok {
			t.Fatalf("%s: AST extraction failed", tc.file)
		}
		joined := []string{}
		for _, s := range syms {
			joined = append(joined, s.Text)
		}
		got := strings.Join(joined, "|")
		for _, w := range tc.want {
			if !strings.Contains(got, w) {
				t.Fatalf("%s: missing %q in %q", tc.file, w, got)
			}
		}
		for _, d := range tc.deny {
			if strings.Contains(got, d) {
				t.Fatalf("%s: comment symbol leaked %q in %q", tc.file, d, got)
			}
		}
	}
	if _, _, ok := astraRepoMapASTExtract("x.rb", "def hello\nend\n"); ok {
		t.Fatal("unsupported ruby should report ok=false for regex fallback")
	}
}

func TestAstraAgentTreeSitterScoringRefsAndBoundaries(t *testing.T) {
	if astraRepoMapWordBoundaryContains("foobar", "foo") {
		t.Fatal("substring must not satisfy word boundary")
	}
	if !astraRepoMapWordBoundaryContains("call Foo()", "Foo") {
		t.Fatal("word boundary match failed")
	}
	_, refs, ok := astraRepoMapASTExtract("caller.go", "package p\n// SharedComment\nfunc Caller() { Shared(); fooBar() }\n")
	if !ok {
		t.Fatal("go AST failed")
	}
	refSet := map[string]bool{}
	for _, r := range refs {
		refSet[r] = true
	}
	if !refSet["Shared"] || !refSet["fooBar"] {
		t.Fatalf("AST refs missing identifiers: %#v", refs)
	}
	if refSet["SharedComment"] {
		t.Fatalf("comment leaked into refs: %#v", refs)
	}
	files := []astraRepoMapFile{
		{Path: "def.go", Symbols: []astraRepoMapSymbol{{Line: 1, Text: "func Shared"}}},
		{Path: "caller.go", refs: refSet, content: "package p\nfunc Caller() { Shared() }"},
		{Path: "comment.go", refs: map[string]bool{"Other": true}, content: "// Shared\nfunc Other(){}"},
	}
	astraRepoMapScoreFiles(files)
	if files[0].score <= files[2].score {
		t.Fatalf("AST refs should rank referenced definition above comment-only file: %#v", files)
	}
}

func TestAstraAgentFindSymbolPrefersAST(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/a.py", []byte("class Widget:\n    # def nested_fake(): pass\n    def render(self):\n        pass\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := astraAgentFindSymbolTool(dir, `{"query":"render","kind":"def"}`)
	if err != nil || !strings.Contains(out, "a.py:3: def render") {
		t.Fatalf("find_symbol AST result=%q err=%v", out, err)
	}
	out2, err := astraAgentFindSymbolTool(dir, `{"query":"nested_fake"}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out2, "def nested_fake") || !strings.Contains(out2, "未找到") {
		t.Fatalf("comment symbol must not be reported: %q", out2)
	}
}
