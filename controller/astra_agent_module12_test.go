package controller

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAstraAgentWorkspaceReadTools(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("line one\nTARGET line two\nline three\nline four\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "app.py"), []byte("def target_func():\n    return 'astra'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "bin.dat"), []byte{0x00, 0x01, 0x02}, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".hidden"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.py"), []byte("print('scratch')"), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("outside-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link.txt")); err != nil {
		t.Fatal(err)
	}

	out, err := astraAgentListFilesTool(dir, `{"depth":2,"limit":50}`)
	if err != nil {
		t.Fatalf("list_files: %v", err)
	}
	for _, want := range []string{"README.md", "src/", "src/app.py"} {
		if !strings.Contains(out, want) {
			t.Fatalf("list_files missing %q: %s", want, out)
		}
	}
	for _, unwanted := range []string{"main.py", ".hidden", "link.txt"} {
		if strings.Contains(out, unwanted) {
			t.Fatalf("list_files should skip %q: %s", unwanted, out)
		}
	}
	if _, err := astraAgentListFilesTool(dir, `{"path":"../"}`); err == nil {
		t.Fatal("list_files must reject path traversal")
	}

	readOut, err := astraAgentReadFileTool(dir, `{"path":"README.md","start_line":2,"max_lines":2}`)
	if err != nil {
		t.Fatalf("read_file: %v", err)
	}
	if !strings.Contains(readOut, "2| TARGET line two") || !strings.Contains(readOut, "3| line three") || strings.Contains(readOut, "line one") || strings.Contains(readOut, "line four") {
		t.Fatalf("read_file range wrong: %s", readOut)
	}
	if _, err := astraAgentReadFileTool(dir, `{"path":"link.txt"}`); err == nil || !strings.Contains(err.Error(), "符号链接") {
		t.Fatalf("read_file symlink must reject: %v", err)
	}
	if _, err := astraAgentReadFileTool(dir, `{"path":"src/bin.dat"}`); err == nil || !strings.Contains(err.Error(), "二进制") {
		t.Fatalf("read_file binary must reject: %v", err)
	}
	if _, err := astraAgentReadFileTool(dir, `{"path":"src"}`); err == nil {
		t.Fatal("read_file directory must reject")
	}

	searchOut, err := astraAgentSearchFilesTool(dir, `{"query":"target","glob":"*.py","case_sensitive":false}`)
	if err != nil {
		t.Fatalf("search_files: %v", err)
	}
	if !strings.Contains(searchOut, "src/app.py:1:") || !strings.Contains(searchOut, "target_func") {
		t.Fatalf("search_files result wrong: %s", searchOut)
	}
	searchOut2, err := astraAgentSearchFilesTool(dir, `{"query":"TARGET","glob":"*.md"}`)
	if err != nil || !strings.Contains(searchOut2, "README.md:2:") || strings.Contains(searchOut2, "app.py") {
		t.Fatalf("search_files glob wrong: %s err=%v", searchOut2, err)
	}
	if _, err := astraAgentSearchFilesTool(dir, `{"query":"["}`); err == nil {
		t.Fatal("invalid regexp must fail")
	}
	searchOut3, err := astraAgentSearchFilesTool(dir, `{"query":"outside-secret"}`)
	if err != nil || !strings.Contains(searchOut3, "未找到匹配") || strings.Contains(searchOut3, "link.txt:") {
		t.Fatalf("search_files must not follow symlink: %s err=%v", searchOut3, err)
	}
}

func TestAstraAgentWorkspaceInstructionHierarchy(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("root-base"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.override.md"), []byte("root-override"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "pkg", "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pkg", "AGENTS.md"), []byte("pkg-rule"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pkg", "sub", "AGENTS.md"), []byte("sub-rule"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := astraAgentLoadWorkspaceInstructions(dir)
	for _, want := range []string{"root-override", "【pkg/AGENTS.md】", "pkg-rule", "【pkg/sub/AGENTS.md】", "sub-rule"} {
		if !strings.Contains(out, want) {
			t.Fatalf("hierarchy missing %q: %s", want, out)
		}
	}
	if strings.Contains(out, "root-base") {
		t.Fatalf("AGENTS.override.md should take precedence: %s", out)
	}

	// 符号链接指令文件必须跳过
	dir2 := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.md")
	if err := os.WriteFile(outside, []byte("outside-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir2, "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	if got := astraAgentLoadWorkspaceInstructions(dir2); strings.Contains(got, "outside-secret") {
		t.Fatalf("symlink AGENTS must be skipped: %q", got)
	}
}

func TestAstraAgentWorkspaceNativeArgsAndPermissions(t *testing.T) {
	tc, err := astraAgentNativeToolToCall(astraAgentNativeToolCall{Name: "read_file", Arguments: `{"path":"src/a.py","start_line":2}`})
	if err != nil || tc.Action != "read_file" || !strings.Contains(astraAgentInputString(tc.Input), "src/a.py") {
		t.Fatalf("native read_file parse wrong: %+v err=%v", tc, err)
	}
	if _, err := astraAgentNativeToolToCall(astraAgentNativeToolCall{Name: "read_file", Arguments: `{}`}); err == nil {
		t.Fatal("read_file without path must fail")
	}
	if _, err := astraAgentNativeToolToCall(astraAgentNativeToolCall{Name: "search_files", Arguments: `{"query":""}`}); err == nil {
		t.Fatal("search_files without query must fail")
	}
	tc2, err := astraAgentNativeToolToCall(astraAgentNativeToolCall{Name: "run_command", Arguments: `{"command":"ls -la"}`})
	if err != nil || astraAgentInputString(tc2.Input) != "ls -la" {
		t.Fatalf("native run_command parse wrong: %+v err=%v", tc2, err)
	}
	if !astraAgentModeAllowsTool("plan", "read_file") || !astraAgentModeAllowsTool("plan", "search_files") || astraAgentModeAllowsTool("plan", "run_command") {
		t.Fatal("plan mode read tools policy wrong")
	}
	if !astraAgentModeAllowsTool("edit", "list_files") || astraAgentModeAllowsTool("edit", "run_command") {
		t.Fatal("edit mode read tool policy wrong")
	}
	if !astraAgentModeAllowsTool("build", "run_command") || !astraAgentModeRequiresApproval("guarded", "run_command") || astraAgentModeRequiresApproval("build", "run_command") {
		t.Fatal("run_command exec approval policy wrong")
	}
	if !astraAgentModeRequiresApproval("guarded", "run_python") || !astraAgentModeRequiresApproval("guarded", "write_file") {
		t.Fatal("existing guarded approval policy wrong")
	}
}

func TestAstraAgentRunCommandSandbox(t *testing.T) {
	astraM11RequireSandboxIDs(t)
	if os.Geteuid() != 0 {
		t.Skip("requires root for systemd-run sandbox")
	}
	if _, err := exec.LookPath("systemd-run"); err != nil {
		t.Skip("systemd-run unavailable")
	}
	taskId := 890000 + int(time.Now().UnixNano()%50000)
	wsName := fmt.Sprintf("task-%d-0123456789abcdef", taskId)
	wsDir := filepath.Join(astraAgentSandboxRoot, wsName)
	artDir := filepath.Join(astraAgentArtifactRoot, fmt.Sprintf("%d", taskId))
	t.Cleanup(func() { _ = os.RemoveAll(wsDir); _ = os.RemoveAll(artDir) })
	if err := os.MkdirAll(wsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, "hello.txt"), []byte("from-workspace\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := `echo shell-ok && cat hello.txt && printf 'shell-data\n' > shell_out.txt && python3 -c "print('py-ok')" && pwd`
	out, _, err := astraAgentRunCommand(context.Background(), taskId, wsDir, 1, cmd)
	if err != nil {
		t.Fatalf("run_command: %v", err)
	}
	pwdWant := wsDir
	if astraAgentSandboxUsesContainer() {
		pwdWant = astraAgentContainerWorkDir
	}
	for _, want := range []string{"shell-ok", "from-workspace", "py-ok", pwdWant} {
		if !strings.Contains(out, want) {
			t.Fatalf("run_command output missing %q: %s", want, out)
		}
	}
	data, err := os.ReadFile(filepath.Join(wsDir, "shell_out.txt"))
	if err != nil || string(data) != "shell-data\n" {
		t.Fatalf("sandbox file write wrong: %q err=%v", data, err)
	}
	out7, _, err7 := astraAgentRunCommand(context.Background(), taskId, wsDir, 1, "exit 7")
	if err7 != nil || !strings.Contains(out7, "退出码：7") {
		t.Fatalf("nonzero exit code should be reported: out=%q err=%v", out7, err7)
	}
}
