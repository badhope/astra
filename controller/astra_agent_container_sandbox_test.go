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

func TestAstraAgentContainerWrapArgs(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap not installed")
	}
	t.Setenv(astraAgentSandboxBackendEnv, "bwrap")
	work := filepath.Join(astraAgentSandboxRoot, "container-wrap-test")
	cacheRoot := t.TempDir()
	userCache := filepath.Join(cacheRoot, "u9")
	if err := os.MkdirAll(filepath.Join(userCache, "pip"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ASTRA_AGENT_CACHE_ROOT", cacheRoot)
	props := []string{
		"--property=User=astraagent",
		"--property=RestrictNamespaces=yes",
		"--property=ReadWritePaths=" + work,
		"--setenv=HOME=" + work,
		"--setenv=TMPDIR=" + work + "/tmp",
		"--setenv=MPLCONFIGDIR=" + work + "/.mpl",
		"--setenv=PIP_CACHE_DIR=" + filepath.Join(userCache, "pip"),
	}
	outProps, args, err := astraAgentContainerWrap(work, props, []string{"/bin/bash", "-c", "echo hi"})
	if err != nil {
		t.Fatalf("wrap: %v", err)
	}
	joinedProps := strings.Join(outProps, "\n")
	for _, want := range []string{"--property=RestrictNamespaces=no", "--setenv=HOME=/work", "--setenv=TMPDIR=/work/tmp", "--setenv=MPLCONFIGDIR=/work/.mpl", "--setenv=PIP_CACHE_DIR=" + filepath.Join(userCache, "pip")} {
		if !strings.Contains(joinedProps, want) {
			t.Fatalf("props missing %q:\n%s", want, joinedProps)
		}
	}
	if len(args) < 10 || args[0] != "bwrap" {
		t.Fatalf("unexpected bwrap args: %v", args)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"--unshare-pid", "--unshare-ipc", "--unshare-uts", "--cap-drop ALL", "--ro-bind /usr /usr", "--dev /dev", "--proc /proc", "--tmpfs /tmp", "--bind " + userCache + " " + userCache, "--bind " + work + " /work", "--chdir /work", "-- /bin/bash -c echo hi"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("bwrap args missing %q:\n%s", want, joined)
		}
	}
	// 默认 auto 在 bwrap 存在时也应选择容器后端。
	t.Setenv(astraAgentSandboxBackendEnv, "")
	if _, err := exec.LookPath("bwrap"); err == nil && !astraAgentSandboxUsesContainer() {
		t.Fatalf("auto backend should prefer bwrap when installed")
	}
}

func TestAstraAgentContainerWrapFailsClosedWhenMissing(t *testing.T) {
	t.Setenv(astraAgentSandboxBackendEnv, "bwrap")
	t.Setenv("PATH", "/nonexistent")
	work := filepath.Join(astraAgentSandboxRoot, "container-missing-test")
	if _, _, err := astraAgentContainerWrap(work, nil, []string{"/bin/true"}); err == nil {
		t.Fatal("explicit bwrap backend must fail closed when bwrap is missing")
	}
}

func TestAstraAgentContainerSandboxIsolation(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requires root for systemd-run container sandbox")
	}
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bwrap not installed")
	}
	if _, err := exec.LookPath("systemd-run"); err != nil {
		t.Skip("systemd-run unavailable")
	}
	if _, _, err := astraAgentSandboxIDs(); err != nil {
		t.Skipf("sandbox user unavailable: %v", err)
	}
	t.Setenv(astraAgentSandboxBackendEnv, "bwrap")
	work := filepath.Join(astraAgentSandboxRoot, fmt.Sprintf("container-iso-test-%d", time.Now().UnixNano()))
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Skipf("mkdir work: %v", err)
	}
	defer os.RemoveAll(work)
	ctx := context.Background()
	cmd := `{"command":"test ! -e /opt/astra/one-api.db && test ! -e /etc/astra-token.key && test ! -e /var/lib/astra-agent-runs && echo ISO_OK && echo data > out.txt && python3 -c 'print(6*7)'","timeout_sec":30}`
	out, _, err := astraAgentRunCommand(ctx, 991122, work, 1, cmd)
	if err != nil {
		t.Fatalf("run command failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "ISO_OK") || !strings.Contains(out, "42") {
		t.Fatalf("unexpected sandbox output: %s", out)
	}
	data, err := os.ReadFile(filepath.Join(work, "out.txt"))
	if err != nil || strings.TrimSpace(string(data)) != "data" {
		t.Fatalf("workspace write not visible on host: %q err=%v", string(data), err)
	}
	pyOut, _, err := astraAgentRunPython(ctx, 991122, work, 2, "print('PY_ISO', 6*7)\nopen('py_out.txt','w').write('py-data')\n")
	if err != nil {
		t.Fatalf("run_python in container failed: %v\n%s", err, pyOut)
	}
	if !strings.Contains(pyOut, "PY_ISO 42") {
		t.Fatalf("unexpected python output: %s", pyOut)
	}
	pyData, err := os.ReadFile(filepath.Join(work, "py_out.txt"))
	if err != nil || strings.TrimSpace(string(pyData)) != "py-data" {
		t.Fatalf("python workspace write not visible: %q err=%v", string(pyData), err)
	}
}
