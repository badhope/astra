package controller

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func requireAstraExtensionSandbox(t *testing.T) {
	t.Helper()
	requireSandboxPrivileges(t)
	if _, err := exec.LookPath("systemd-run"); err != nil {
		t.Skip("requires systemd-run")
	}
	if st, err := os.Stat("/run/systemd/system"); err != nil || !st.IsDir() {
		t.Skip("requires a running systemd instance")
	}
}

func TestAstraAgentKnowledgeSearch(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "workspace")
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "docs", "guide.md"), []byte("# 部署指南\n\n生产环境使用 blue-green 蓝绿部署，健康检查失败会自动回滚。\n\n## 缓存\n提示缓存命中率用于观察上游缓存。\n"), 0o644)
	secret := filepath.Join(base, "secret.md")
	_ = os.WriteFile(secret, []byte("TOP_SECRET_SYMLINK_LEAK 蓝绿部署 回滚"), 0o644)
	if err := os.Symlink(secret, filepath.Join(dir, "docs", "leak.md")); err != nil {
		t.Fatal(err)
	}
	out, err := astraAgentSearchKnowledgeTool(dir, `{"query":"蓝绿部署 回滚 TOP_SECRET_SYMLINK_LEAK","max_results":5}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "docs/guide.md") || !strings.Contains(out, "蓝绿部署") {
		t.Fatalf("unexpected knowledge result: %s", out)
	}
	if strings.Contains(out, "docs/leak.md") || strings.Contains(out, "[1] leak.md") || strings.Contains(out, "secret.md") {
		t.Fatalf("knowledge search followed a symlink outside the workspace: %s", out)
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
	if _, err := astraAgentCallToolPlugin(context.Background(), dir, `{"name":"../etc/passwd"}`); err == nil {
		t.Fatal("invalid plugin name should fail")
	}
}

func TestAstraAgentToolPluginCallInSandbox(t *testing.T) {
	requireAstraExtensionSandbox(t)
	dir, err := os.MkdirTemp(astraAgentSandboxRoot, "ext-plugin-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if err := os.MkdirAll(filepath.Join(dir, ".astra", "plugins"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"name":"echo_args","description":"回显参数","command":"/bin/sh","args":["-c","cat"],"timeout_sec":5}`
	if err := os.WriteFile(filepath.Join(dir, ".astra", "plugins", "echo_args.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := astraAgentCallToolPlugin(context.Background(), dir, `{"name":"echo_args","arguments":{"hello":"world"}}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"hello":"world"`) {
		t.Fatalf("plugin output unexpected: %s", out)
	}
}

func TestAstraAgentExtensionSandboxPlan(t *testing.T) {
	props := strings.Join(astraAgentExtensionSandboxProps("/var/lib/astra-agent-runs/task-1-abc", 5), " ")
	for _, want := range []string{
		"--property=User=astraagent",
		"--property=Group=astraagent",
		"--property=ProtectSystem=strict",
		"--property=ProtectHome=yes",
		"--property=NoNewPrivileges=yes",
		"--property=PrivateNetwork=yes",
		"--property=RestrictAddressFamilies=AF_UNIX",
		"--property=CapabilityBoundingSet=",
		"--property=ReadWritePaths=/var/lib/astra-agent-runs/task-1-abc",
		"--property=RuntimeMaxSec=5s",
		"--setenv=BASH_ENV=/dev/null",
	} {
		if !strings.Contains(props, want) {
			t.Fatalf("sandbox props missing %q: %s", want, props)
		}
	}
	if strings.Contains(props, "--property=ProtectSystem=no") || strings.Contains(props, "--property=PrivateNetwork=no") {
		t.Fatalf("sandbox props weakened: %s", props)
	}
	wrapped := astraAgentWrapEnvArgv([]string{"/bin/sh", "-c", "true"}, []string{"ASTRA_PLUGIN_ARGS={\"x\":1}"})
	if wrapped[0] != "/usr/bin/env" || wrapped[1] != `ASTRA_PLUGIN_ARGS={"x":1}` || wrapped[2] != "/bin/sh" {
		t.Fatalf("unexpected env wrap: %#v", wrapped)
	}
	if astraAgentAllowedSystemExecutable("/etc/passwd") || astraAgentAllowedSystemExecutable("/opt/evil/bin/sh") {
		t.Fatal("non-system executable path must be rejected")
	}
	if !astraAgentAllowedSystemExecutable("/usr/bin/python3") || !astraAgentAllowedSystemExecutable("/bin/sh") {
		t.Fatal("system executable path should be allowed")
	}
	dir := t.TempDir()
	resolved, err := astraAgentResolveSandboxExecutable(dir, "cat")
	if err != nil || !strings.HasPrefix(resolved, "/") {
		t.Fatalf("resolve cat failed: %s %v", resolved, err)
	}
	if _, err := astraAgentResolveSandboxExecutable(dir, "../etc/passwd"); err == nil {
		t.Fatal("relative path traversal must be rejected")
	}
	if _, err := astraAgentResolveSandboxExecutable(dir, "/etc/passwd"); err == nil {
		t.Fatal("host path outside system bin dirs must be rejected")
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
	requireAstraExtensionSandbox(t)
	dir, err := os.MkdirTemp(astraAgentSandboxRoot, "ext-lsp-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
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
