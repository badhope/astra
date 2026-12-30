package controller

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAstraAgentKnowledgeSearch(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "docs", "guide.md"), []byte("# 部署指南\n\n生产环境使用 blue-green 蓝绿部署，健康检查失败会自动回滚。\n\n## 缓存\n提示缓存命中率用于观察上游缓存。\n"), 0o644)
	out, err := astraAgentSearchKnowledgeTool(dir, `{"query":"蓝绿部署 回滚","max_results":2}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "docs/guide.md") || !strings.Contains(out, "蓝绿部署") {
		t.Fatalf("unexpected knowledge result: %s", out)
	}
}

func TestAstraAgentToolPluginListAndCall(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".astra", "plugins"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"name":"echo_args","description":"回显参数","command":"/bin/sh","args":["-c","cat"],"timeout_sec":5}`
	if err := os.WriteFile(filepath.Join(dir, ".astra", "plugins", "echo_args.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	list, err := astraAgentListToolPluginsTool(dir)
	if err != nil || !strings.Contains(list, "echo_args") {
		t.Fatalf("plugin list failed: %v %s", err, list)
	}
	out, err := astraAgentCallToolPlugin(context.Background(), dir, `{"name":"echo_args","arguments":{"hello":"world"}}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"hello":"world"`) {
		t.Fatalf("plugin output unexpected: %s", out)
	}
	if _, err := astraAgentCallToolPlugin(context.Background(), dir, `{"name":"../etc/passwd"}`); err == nil {
		t.Fatal("invalid plugin name should fail")
	}
}

const fakeLSPServer = `import sys, json

def read_msg():
    length = 0
    while True:
        line = sys.stdin.buffer.readline()
        if not line:
            return None
        line = line.decode().strip()
        if line == "":
            break
        if line.lower().startswith("content-length:"):
            length = int(line.split(":", 1)[1].strip())
    body = sys.stdin.buffer.read(length)
    return json.loads(body.decode())

def send(obj):
    data = json.dumps(obj).encode()
    sys.stdout.buffer.write(b"Content-Length: %d\r\n\r\n" % len(data))
    sys.stdout.buffer.write(data)
    sys.stdout.buffer.flush()

def main():
    while True:
        msg = read_msg()
        if msg is None:
            break
        method = msg.get("method")
        if method == "initialize":
            send({"jsonrpc": "2.0", "id": msg["id"], "result": {"capabilities": {}}})
        elif method == "textDocument/didOpen":
            uri = msg["params"]["textDocument"]["uri"]
            send({"jsonrpc": "2.0", "method": "textDocument/publishDiagnostics", "params": {"uri": uri, "diagnostics": [{"range": {"start": {"line": 0, "character": 0}, "end": {"line": 0, "character": 1}}, "severity": 1, "message": "fake type error"}]}})
        elif method == "textDocument/hover":
            send({"jsonrpc": "2.0", "id": msg["id"], "result": {"contents": {"kind": "markdown", "value": "fake hover info"}}})
        elif method == "textDocument/definition":
            send({"jsonrpc": "2.0", "id": msg["id"], "result": {"uri": "file:///tmp/main.go", "range": {"start": {"line": 0, "character": 0}, "end": {"line": 0, "character": 1}}}})
        elif method == "textDocument/references":
            send({"jsonrpc": "2.0", "id": msg["id"], "result": []})
        elif method == "shutdown":
            send({"jsonrpc": "2.0", "id": msg["id"], "result": None})
        elif method == "exit":
            break
if __name__ == "__main__":
    main()
`

func TestAstraAgentLSPClientWithFakeServer(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, ".astra"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, ".astra", "fake_lsp.py"), []byte(fakeLSPServer), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, _ := json.Marshal(map[string]any{"servers": map[string]any{"go": map[string]any{"command": "python3", "args": []string{".astra/fake_lsp.py"}}}})
	_ = os.WriteFile(filepath.Join(dir, ".astra", "lsp.json"), cfg, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644)
	out, err := astraAgentLSPTool(context.Background(), dir, `{"action":"diagnostics","file":"main.go"}`)
	if err != nil || !strings.Contains(out, "fake type error") {
		t.Fatalf("diagnostics failed: %v %s", err, out)
	}
	hover, err := astraAgentLSPTool(context.Background(), dir, `{"action":"hover","file":"main.go","line":2,"character":1}`)
	if err != nil || !strings.Contains(hover, "fake hover info") {
		t.Fatalf("hover failed: %v %s", err, hover)
	}
	def, err := astraAgentLSPTool(context.Background(), dir, `{"action":"definition","file":"main.go","line":2,"character":1}`)
	if err != nil || !strings.Contains(def, "file:///tmp/main.go") {
		t.Fatalf("definition failed: %v %s", err, def)
	}
	refs, err := astraAgentLSPTool(context.Background(), dir, `{"action":"references","file":"main.go","line":2,"character":1}`)
	if err != nil || !strings.Contains(refs, "无结果") {
		t.Fatalf("references failed: %v %s", err, refs)
	}
}
