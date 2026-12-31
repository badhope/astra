package controller

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Workspace-controlled extensions (tool plugins, LSP servers and trusted
// project hooks) must execute inside the same unprivileged, read-only host
// sandbox as run_command. They never inherit the API server's root identity or
// environment.
const astraAgentExtensionPath = "/usr/local/bin:/usr/bin:/bin"

func astraAgentExtensionRuntimeSec(timeout time.Duration) int {
	if timeout <= 0 {
		return 1
	}
	sec := int(math.Ceil(timeout.Seconds()))
	if sec < 1 {
		return 1
	}
	return sec
}

func astraAgentValidateSandboxWorkDir(work string) (string, error) {
	clean := filepath.Clean(strings.TrimSpace(work))
	if clean == "" || clean == "." || !strings.HasPrefix(clean, filepath.Clean(astraAgentSandboxRoot)+string(os.PathSeparator)) {
		return "", fmt.Errorf("任务工作区路径非法")
	}
	li, err := os.Lstat(clean)
	if err != nil || !li.IsDir() || li.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("任务工作区不存在或不安全")
	}
	return clean, nil
}

// astraAgentExtensionSandboxProps returns the systemd-run hardening shared by
// all workspace-controlled extension processes. Network access is disabled
// entirely; only the workspace is writable and only a minimal environment is
// exposed.
func astraAgentExtensionSandboxProps(work string, runtimeSec int) []string {
	if runtimeSec < 1 {
		runtimeSec = 1
	}
	return []string{
		"--wait", "--collect", "--pipe", "--quiet",
		"--property=User=" + astraAgentSandboxUserName(),
		"--property=Group=" + astraAgentSandboxUserName(),
		"--property=PrivateDevices=yes",
		"--property=PrivateTmp=yes",
		"--property=NoNewPrivileges=yes",
		"--property=ProtectSystem=strict",
		"--property=ProtectHome=yes",
		"--property=ProtectKernelTunables=yes",
		"--property=ProtectKernelModules=yes",
		"--property=ProtectControlGroups=yes",
		"--property=ProtectClock=yes",
		"--property=RestrictSUIDSGID=yes",
		"--property=RestrictRealtime=yes",
		"--property=LockPersonality=yes",
		"--property=RestrictNamespaces=yes",
		"--property=CapabilityBoundingSet=",
		"--property=ReadWritePaths=" + work,
		"--property=WorkingDirectory=" + work,
		"--property=MemoryMax=512M",
		"--property=MemorySwapMax=0",
		"--property=CPUQuota=100%",
		"--property=TasksMax=64",
		fmt.Sprintf("--property=RuntimeMaxSec=%ds", runtimeSec),
		"--property=PrivateNetwork=yes",
		"--property=RestrictAddressFamilies=AF_UNIX",
		"--setenv=PATH=" + astraAgentExtensionPath,
		"--setenv=LC_ALL=C.UTF-8",
		"--setenv=LANG=C.UTF-8",
		"--setenv=HOME=" + work,
		"--setenv=TMPDIR=" + work,
		"--setenv=BASH_ENV=/dev/null",
	}
}

func astraAgentExtensionUnit(prefix string) string {
	raw := make([]byte, 6)
	if _, err := rand.Read(raw); err != nil {
		return fmt.Sprintf("%s-%d-%d", prefix, os.Getpid(), time.Now().UnixNano())
	}
	return fmt.Sprintf("%s-%d-%s", prefix, os.Getpid(), hex.EncodeToString(raw))
}

func astraAgentWrapEnvArgv(argv []string, env []string) []string {
	out := make([]string, 0, len(argv)+len(env)+1)
	out = append(out, "/usr/bin/env")
	out = append(out, env...)
	out = append(out, argv...)
	return out
}

// astraAgentBuildExtensionCommand assembles the systemd-run command (including
// the optional bubblewrap wrapper) for a sandboxed extension process. It is
// kept separate from execution so tests can assert the sandbox flags without
// requiring systemd.
func astraAgentBuildExtensionCommand(work string, runtimeSec int, unitPrefix string, argv []string) ([]string, string, error) {
	if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
		return nil, "", fmt.Errorf("扩展命令为空")
	}
	for _, arg := range argv {
		if strings.ContainsRune(arg, 0) {
			return nil, "", fmt.Errorf("扩展命令包含非法字符")
		}
	}
	clean, err := astraAgentValidateSandboxWorkDir(work)
	if err != nil {
		return nil, "", err
	}
	backend, berr := astraAgentSandboxBackendName()
	if berr != nil {
		return nil, "", berr
	}
	unit := astraAgentExtensionUnit(unitPrefix)
	if backend == "docker" {
		bin, dargs, derr := astraAgentDockerBuildCommandArgs(clean, runtimeSec, unit, argv, nil)
		if derr != nil {
			return nil, "", derr
		}
		return append([]string{bin}, dargs...), unit, nil
	}
	props := []string{"--unit=" + unit}
	props = append(props, astraAgentExtensionSandboxProps(clean, runtimeSec)...)
	props, finalArgs, err := astraAgentContainerWrap(clean, props, argv)
	if err != nil {
		return nil, "", err
	}
	args := make([]string, 0, len(props)+len(finalArgs)+1)
	args = append(args, "systemd-run")
	args = append(args, props...)
	args = append(args, finalArgs...)
	return args, unit, nil
}

func astraAgentStopExtensionUnit(unit string) {
	if strings.TrimSpace(unit) == "" {
		return
	}
	if backend, err := astraAgentSandboxBackendName(); err == nil && backend == "docker" {
		astraAgentDockerStopContainer(unit)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, "systemctl", "stop", "--", unit).Run()
}

// astraAgentRunExtensionCommand runs argv inside the extension sandbox and
// streams stdin/stdout/stderr. It returns the process exit code (or -1 when the
// process could not be started) and whether the configured timeout fired.
func astraAgentRunExtensionCommand(ctx context.Context, work string, timeout time.Duration, unitPrefix string, argv []string, env []string, stdin []byte, stdout, stderr io.Writer) (int, bool, error) {
	clean, err := astraAgentValidateSandboxWorkDir(work)
	if err != nil {
		return -1, false, err
	}
	if err := astraAgentPrepareSandboxWork(clean); err != nil {
		return -1, false, err
	}
	for _, entry := range env {
		if strings.ContainsRune(entry, 0) || !strings.Contains(entry, "=") {
			return -1, false, fmt.Errorf("扩展环境变量非法")
		}
	}
	runtimeSec := astraAgentExtensionRuntimeSec(timeout)
	fullArgs, unit, err := astraAgentBuildExtensionCommand(clean, runtimeSec, unitPrefix, astraAgentWrapEnvArgv(argv, env))
	if err != nil {
		return -1, false, err
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout+700*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(runCtx, fullArgs[0], fullArgs[1:]...)
	cmd.Dir = clean
	cmd.Env = []string{"PATH=" + astraAgentExtensionPath, "LC_ALL=C.UTF-8", "LANG=C.UTF-8"}
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = 500 * time.Millisecond
	started := time.Now()
	runErr := cmd.Run()
	if runCtx.Err() != nil {
		// The client was killed on timeout/cancellation; terminate the transient unit
		// explicitly so the sandboxed process cannot outlive the request.
		astraAgentStopExtensionUnit(unit)
	}
	code := 0
	if runErr != nil {
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			code = ee.ExitCode()
		} else {
			code = -1
		}
	}
	timedOut := runCtx.Err() == context.DeadlineExceeded || (runErr != nil && runCtx.Err() == nil && time.Since(started) >= timeout)
	return code, timedOut, runErr
}

func astraAgentExtensionUsesContainer() (bool, error) {
	name, err := astraAgentSandboxBackendName()
	if err != nil {
		return false, err
	}
	return name == "bwrap" || name == "docker", nil
}

func astraAgentSandboxPathForWork(work, hostPath string, container bool) string {
	if !container {
		return hostPath
	}
	cleanWork := filepath.Clean(work)
	cleanPath := filepath.Clean(hostPath)
	if cleanPath == cleanWork {
		return astraAgentContainerWorkDir
	}
	if strings.HasPrefix(cleanPath, cleanWork+string(os.PathSeparator)) {
		return astraAgentContainerWorkDir + strings.TrimPrefix(cleanPath, cleanWork)
	}
	return hostPath
}

func astraAgentAllowedSystemExecutable(path string) bool {
	for _, dir := range []string{"/usr/bin/", "/bin/", "/usr/local/bin/", "/usr/sbin/", "/sbin/"} {
		if strings.HasPrefix(path, dir) && len(path) > len(dir) {
			return true
		}
	}
	return false
}

// astraAgentResolveSandboxExecutable resolves a plugin/LSP command to an
// executable inside the sandbox. Only standard system binary directories and
// regular executable files inside the workspace are accepted; symlinks in the
// workspace and arbitrary host paths are rejected.
func astraAgentResolveSandboxExecutable(work, command string) (string, error) {
	command = strings.TrimSpace(command)
	if command == "" || strings.ContainsRune(command, 0) {
		return "", fmt.Errorf("扩展命令为空或非法")
	}
	container, err := astraAgentExtensionUsesContainer()
	if err != nil {
		return "", err
	}
	var hostPath string
	if strings.Contains(command, "/") {
		if filepath.IsAbs(command) {
			hostPath = filepath.Clean(command)
			if !astraAgentAllowedSystemExecutable(hostPath) {
				return "", fmt.Errorf("不允许执行系统目录之外的命令：%s", command)
			}
		} else {
			full, err := astraAgentWorkspaceSafePath(work, filepath.ToSlash(command))
			if err != nil {
				return "", err
			}
			hostPath = full
		}
	} else {
		found, err := exec.LookPath(command)
		if err != nil {
			return "", fmt.Errorf("找不到可执行文件：%s", command)
		}
		hostPath = filepath.Clean(found)
		if !astraAgentAllowedSystemExecutable(hostPath) {
			return "", fmt.Errorf("不允许执行系统目录之外的命令：%s", command)
		}
	}
	st, err := os.Stat(hostPath)
	if err != nil || !st.Mode().IsRegular() {
		return "", fmt.Errorf("不是可执行文件：%s", command)
	}
	if st.Mode().Perm()&0o111 == 0 {
		return "", fmt.Errorf("文件不可执行：%s", command)
	}
	return astraAgentSandboxPathForWork(work, hostPath, container), nil
}
