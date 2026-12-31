package controller

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func setupDockerPlanTest(t *testing.T) (root, work, fakeDocker string) {
	t.Helper()
	root = t.TempDir()
	work = filepath.Join(root, "task-docker")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	fakeDocker = filepath.Join(t.TempDir(), "docker")
	if err := os.WriteFile(fakeDocker, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	oldRoot := astraAgentSandboxRoot
	astraAgentSandboxRoot = root
	t.Cleanup(func() { astraAgentSandboxRoot = oldRoot })
	t.Setenv(astraAgentDockerBinaryEnv, fakeDocker)
	t.Setenv(astraAgentSandboxBackendEnv, "docker")
	t.Setenv(astraAgentDockerHostEnv, "tcp://10.0.0.5:2376")
	t.Setenv(astraAgentDockerImageEnv, "registry.example/astra-sandbox:1.2")
	return
}

func TestAstraAgentDockerSandboxPlan(t *testing.T) {
	_, work, fakeDocker := setupDockerPlanTest(t)
	backend, err := astraAgentSandboxBackendName()
	if err != nil || backend != "docker" {
		t.Fatalf("backend=%q err=%v", backend, err)
	}
	if !astraAgentExtensionUsesContainerBoolForTest(t) {
		t.Fatal("docker backend must be treated as a container backend for path mapping")
	}
	st, err := os.Lstat(work)
	if err != nil {
		t.Fatal(err)
	}
	sys := st.Sys().(*syscall.Stat_t)
	wantUser := fmt.Sprintf("%d:%d", sys.Uid, sys.Gid)

	bin, args, err := astraAgentDockerBuildCommandArgs(work, 30, "astra-agent-test-1", []string{"/bin/sh", "-c", "echo hi"}, []string{"MPLCONFIGDIR=" + filepath.Join(work, ".mpl"), "PYTHONIOENCODING=utf-8"})
	if err != nil {
		t.Fatal(err)
	}
	if bin != fakeDocker {
		t.Fatalf("docker binary=%q want %q", bin, fakeDocker)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"--host tcp://10.0.0.5:2376",
		"run --rm -i",
		"--name astra-agent-test-1",
		"--network none",
		"--read-only",
		"--cap-drop ALL",
		"--security-opt no-new-privileges",
		"--pids-limit 64",
		"--memory 512m",
		"--memory-swap 512m",
		"--cpus 1",
		"--user " + wantUser,
		"--tmpfs /tmp:rw,noexec,nosuid,size=64m",
		"--mount type=bind,src=" + work + ",dst=/work,rw",
		"--workdir /work",
		"-e HOME=/work",
		"-e TMPDIR=/work",
		"-e MPLCONFIGDIR=/work/.mpl",
		"-e PYTHONIOENCODING=utf-8",
		"registry.example/astra-sandbox:1.2 /bin/sh -c echo hi",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("docker args missing %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "--privileged") || strings.Contains(joined, "--user 0") || strings.Contains(joined, wantUser[:strings.Index(wantUser, ":")]+":0 ") {
		t.Fatalf("docker args weakened: %s", joined)
	}
	// Extension command builder must use the docker CLI directly (not systemd-run).
	full, unit, err := astraAgentBuildExtensionCommand(work, 5, "astra-agent-hook", []string{"/bin/sh", "-c", "true"})
	if err != nil {
		t.Fatal(err)
	}
	if full[0] != fakeDocker || !strings.Contains(strings.Join(full, " "), "run --rm -i") || !strings.HasPrefix(unit, "astra-agent-hook-") {
		t.Fatalf("unexpected docker extension command: unit=%s args=%v", unit, full)
	}
}

func TestAstraAgentDockerSandboxFailClosed(t *testing.T) {
	root, work, _ := setupDockerPlanTest(t)
	// Invalid image is refused before launching anything.
	t.Setenv(astraAgentDockerImageEnv, "--evil")
	if _, _, err := astraAgentDockerBuildCommandArgs(work, 5, "astra-agent-x", []string{"/bin/true"}, nil); err == nil {
		t.Fatal("invalid image must fail closed")
	}
	// Missing CLI is refused.
	t.Setenv(astraAgentDockerImageEnv, "astra-agent-sandbox:latest")
	t.Setenv(astraAgentDockerBinaryEnv, filepath.Join(root, "no-such-docker"))
	if _, err := astraAgentSandboxBackendName(); err == nil {
		t.Fatal("missing docker CLI must fail closed")
	}
	// Restore a fake CLI and verify network-policy props are rejected for docker.
	fakeDocker := filepath.Join(t.TempDir(), "docker")
	_ = os.WriteFile(fakeDocker, []byte("#!/bin/sh\nexit 0\n"), 0o755)
	t.Setenv(astraAgentDockerBinaryEnv, fakeDocker)
	if _, _, err := astraAgentBuildExtensionCommand(work, 5, "astra-agent-hook", []string{"/bin/true"}); err != nil {
		t.Fatalf("valid docker plan failed: %v", err)
	}
	if _, _, _, err := astraAgentSandboxExecCommand(work, 5, "", []string{"--property=IPAddressDeny=any"}, []string{"/bin/true"}); err == nil {
		t.Fatal("docker backend must reject systemd egress policy props instead of bypassing them")
	}
	if _, _, _, err := astraAgentSandboxExecCommand(work, 5, "", []string{"--setenv=HTTP_PROXY=http://127.0.0.99:3128"}, []string{"/bin/true"}); err == nil {
		t.Fatal("docker backend must reject proxy env policy props")
	}
	// Workdir outside the sandbox root is rejected.
	outside := t.TempDir()
	if _, _, err := astraAgentDockerBuildCommandArgs(outside, 5, "astra-agent-x", []string{"/bin/true"}, nil); err == nil {
		t.Fatal("workdir outside sandbox root must be rejected")
	}
	// Root-owned workspace must be rejected (only meaningful when we can create root ownership).
	if os.Geteuid() == 0 {
		rootWork := filepath.Join(root, "root-owned")
		_ = os.MkdirAll(rootWork, 0o700)
		if _, err := astraAgentDockerUserForWork(rootWork); err == nil {
			t.Fatal("root-owned workspace must be rejected in docker sandbox")
		}
	}
}

func astraAgentExtensionUsesContainerBoolForTest(t *testing.T) bool {
	t.Helper()
	ok, err := astraAgentExtensionUsesContainer()
	if err != nil {
		t.Fatalf("container check: %v", err)
	}
	return ok
}

// Keep os/exec referenced for platforms where test helper compilation differs.
var _ = exec.ErrNotFound
