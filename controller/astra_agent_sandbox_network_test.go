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

func TestAstraAgentSandboxNetworkProps(t *testing.T) {
	props, err := astraAgentSandboxNetworkProps(0)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(props, "\n")
	for _, want := range []string{
		"--property=PrivateNetwork=no",
		"--property=RestrictAddressFamilies=AF_INET AF_INET6",
		"--property=IPAddressDeny=any",
		"--property=IPAddressAllow=127.0.0.99/32",
		"--setenv=HTTP_PROXY=http://127.0.0.99:3128",
		"--setenv=HTTPS_PROXY=http://127.0.0.99:3128",
		"--setenv=http_proxy=http://127.0.0.99:3128",
		"--setenv=NO_PROXY=",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("sandbox network props missing %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "PrivateNetwork=yes") {
		t.Fatal("sandbox must not use full network isolation while egress proxy is enabled")
	}
}

func TestAstraAgentSandboxEgressIntegration(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requires root for systemd-run sandbox")
	}
	if _, err := exec.LookPath("systemd-run"); err != nil {
		t.Skip("systemd-run unavailable")
	}
	health, _ := exec.Command("curl", "--noproxy", "*", "-fsS", "--max-time", "3", "http://127.0.0.99:3128/__health").CombinedOutput()
	if !strings.Contains(string(health), `"ok":true`) {
		t.Skip("egress proxy is not running: " + strings.TrimSpace(string(health)))
	}
	astraM11RequireSandboxIDs(t)
	taskId := 895000 + int(time.Now().UnixNano()%30000)
	wsDir := filepath.Join(astraAgentSandboxRoot, fmt.Sprintf("task-%d-0123456789abcdef", taskId))
	artDir := filepath.Join(astraAgentArtifactRoot, fmt.Sprintf("%d", taskId))
	t.Cleanup(func() { _ = os.RemoveAll(wsDir); _ = os.RemoveAll(artDir) })
	if err := os.MkdirAll(wsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	out, _, err := astraAgentRunCommand(context.Background(), taskId, wsDir, 1, `curl -s -o /dev/null -w '%{http_code}' --max-time 15 https://github.com`)
	if err != nil || !strings.Contains(out, "200") {
		t.Fatalf("sandbox allowlisted egress failed: out=%q err=%v", out, err)
	}
	out2, _, _ := astraAgentRunCommand(context.Background(), taskId, wsDir, 1, `curl -s -o /dev/null -w '%{http_code}' --max-time 6 http://127.0.0.1:80/api/status`)
	if strings.Contains(out2, "200") {
		t.Fatalf("sandbox reached internal API through proxy: %q", out2)
	}
	out3, _, _ := astraAgentRunCommand(context.Background(), taskId, wsDir, 1, `curl --noproxy '*' -s -o /dev/null -w '%{http_code}' --max-time 5 http://127.0.0.1:80/api/status`)
	if strings.Contains(out3, "200") {
		t.Fatalf("sandbox reached internal API directly: %q", out3)
	}
	pyOut, _, pyErr := astraAgentRunPython(context.Background(), taskId, wsDir, 1, `import urllib.request
print(urllib.request.urlopen("https://pypi.org", timeout=15).status)
`)
	if pyErr != nil || !strings.Contains(pyOut, "200") {
		t.Fatalf("python sandbox allowlisted egress failed: out=%q err=%v", pyOut, pyErr)
	}
}
