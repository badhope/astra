package controller

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
)

// Remote Docker sandbox backend. Unlike the local systemd/bwrap sandbox, the
// container boundary is enforced by a Docker daemon which may live on another
// host (DOCKER_HOST / ASTRA_AGENT_DOCKER_HOST). The CLI stays on the Astra
// host; the workspace is bind-mounted from the shared filesystem path, so
// remote daemons must share the same workspace path (e.g. via NFS or a
// mounted volume). All untrusted commands run non-root, read-only rootfs,
// with no network, dropped capabilities and cgroup resource limits.
const (
	astraAgentDockerBackendEnv = "ASTRA_AGENT_SANDBOX_BACKEND"
	astraAgentDockerImageEnv   = "ASTRA_AGENT_DOCKER_IMAGE"
	astraAgentDockerHostEnv    = "ASTRA_AGENT_DOCKER_HOST"
	astraAgentDockerBinaryEnv  = "ASTRA_AGENT_DOCKER_BIN"
	astraAgentDockerDefaultImg = "astra-agent-sandbox:latest"
)

func astraAgentDockerBinary() (string, error) {
	name := strings.TrimSpace(common.AgentEnv(astraAgentDockerBinaryEnv))
	if name == "" {
		name = "docker"
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("已要求远程 Docker 沙箱但未找到 docker CLI（%s）", name)
	}
	return path, nil
}

func astraAgentDockerHost() string {
	if h := strings.TrimSpace(common.AgentEnv(astraAgentDockerHostEnv)); h != "" {
		return h
	}
	return strings.TrimSpace(os.Getenv("DOCKER_HOST"))
}

func astraAgentDockerImage() (string, error) {
	image := strings.TrimSpace(common.AgentEnv(astraAgentDockerImageEnv))
	if image == "" {
		image = astraAgentDockerDefaultImg
	}
	if len(image) > 512 || strings.HasPrefix(image, "-") || strings.ContainsAny(image, " \t\r\n\x00") {
		return "", fmt.Errorf("ASTRA_AGENT_DOCKER_IMAGE 非法")
	}
	return image, nil
}

// astraAgentDockerUserForWork runs the container as the workspace owner so the
// bind mount is writable without granting root. A root-owned workspace is
// refused: that would require running the container as root.
func astraAgentDockerUserForWork(work string) (string, error) {
	st, err := os.Lstat(work)
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("任务工作区不存在或不安全")
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return "", fmt.Errorf("无法读取任务工作区属主")
	}
	if sys.Uid == 0 {
		return "", fmt.Errorf("Docker 沙箱拒绝 root 属主工作区：请先准备 astraagent 工作区")
	}
	return fmt.Sprintf("%d:%d", sys.Uid, sys.Gid), nil
}

func astraAgentDockerBaseEnv() []string {
	return []string{
		"PATH=/usr/local/bin:/usr/bin:/bin",
		"HOME=/work",
		"TMPDIR=/work",
		"LC_ALL=C.UTF-8",
		"LANG=C.UTF-8",
		"BASH_ENV=/dev/null",
	}
}

// astraAgentDockerBuildCommandArgs builds the Docker CLI arguments for one
// sandboxed execution. extraEnv entries override the base environment; paths
// inside the workspace are rewritten to /work.
func astraAgentDockerBuildCommandArgs(work string, runtimeSec int, containerName string, argv []string, extraEnv []string) (string, []string, error) {
	if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
		return "", nil, fmt.Errorf("沙箱命令为空")
	}
	for _, a := range argv {
		if strings.ContainsRune(a, 0) {
			return "", nil, fmt.Errorf("沙箱命令包含非法字符")
		}
	}
	clean, err := astraAgentValidateSandboxWorkDir(work)
	if err != nil {
		return "", nil, err
	}
	bin, err := astraAgentDockerBinary()
	if err != nil {
		return "", nil, err
	}
	image, err := astraAgentDockerImage()
	if err != nil {
		return "", nil, err
	}
	user, err := astraAgentDockerUserForWork(clean)
	if err != nil {
		return "", nil, err
	}
	if strings.TrimSpace(containerName) == "" || strings.HasPrefix(containerName, "-") || strings.ContainsAny(containerName, " \t\r\n") {
		return "", nil, fmt.Errorf("Docker 容器名称非法")
	}
	if runtimeSec < 1 {
		runtimeSec = 1
	}
	envMap := map[string]string{}
	for _, kv := range astraAgentDockerBaseEnv() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			envMap[k] = v
		}
	}
	for _, kv := range extraEnv {
		if strings.ContainsRune(kv, 0) || !strings.Contains(kv, "=") {
			return "", nil, fmt.Errorf("Docker 沙箱环境变量非法")
		}
		k, v, _ := strings.Cut(kv, "=")
		if strings.TrimSpace(k) == "" {
			return "", nil, fmt.Errorf("Docker 沙箱环境变量名非法")
		}
		if v == clean {
			v = astraAgentContainerWorkDir
		} else if strings.HasPrefix(v, clean+string(os.PathSeparator)) {
			v = astraAgentContainerWorkDir + strings.TrimPrefix(v, clean)
		}
		envMap[k] = v
	}
	keys := make([]string, 0, len(envMap))
	for k := range envMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	args := make([]string, 0, 40+len(keys)*2+len(argv))
	if host := astraAgentDockerHost(); host != "" {
		args = append(args, "--host", host)
	}
	args = append(args,
		"run", "--rm", "-i",
		"--name", containerName,
		"--label", "astra.sandbox=docker",
		"--label", "astra.runtime_sec="+strconv.Itoa(runtimeSec),
		"--network", "none",
		"--read-only",
		"--cap-drop", "ALL",
		"--security-opt", "no-new-privileges",
		"--pids-limit", "64",
		"--memory", "512m",
		"--memory-swap", "512m",
		"--cpus", "1",
		"--user", user,
		"--tmpfs", "/tmp:rw,noexec,nosuid,size=64m",
		"--mount", "type=bind,src="+filepath.Clean(clean)+",dst=/work,rw",
		"--workdir", "/work",
	)
	for _, k := range keys {
		args = append(args, "-e", k+"="+envMap[k])
	}
	args = append(args, image)
	args = append(args, argv...)
	return bin, args, nil
}

func astraAgentDockerStopContainer(unit string) {
	if strings.TrimSpace(unit) == "" {
		return
	}
	bin, err := astraAgentDockerBinary()
	if err != nil {
		return
	}
	args := make([]string, 0, 4)
	if host := astraAgentDockerHost(); host != "" {
		args = append(args, "--host", host)
	}
	args = append(args, "rm", "-f", unit)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, bin, args...).Run()
}

// astraAgentDockerTaskNetworkAllowed refuses tasks that need Astra's local
// egress whitelist proxy: a remote daemon cannot reach the host's loopback
// proxy, so silently switching would either break egress or bypass policy.
func astraAgentDockerTaskNetworkAllowed(taskId int) error {
	if taskId <= 0 || model.DB == nil {
		return nil
	}
	task, err := model.GetAstraAgentTaskById(taskId)
	if err != nil || task == nil {
		return nil
	}
	if len(astraAgentTaskAllowlist(task)) > 0 {
		return fmt.Errorf("远程 Docker 沙箱不支持任务级出站白名单（请切换到 bwrap/systemd 后端）")
	}
	return nil
}

// astraAgentSandboxExecCommand centralizes command construction for task
// run_command/Python/PDF across systemd, bwrap and docker backends. The
// returned exe/args are ready for exec.CommandContext; docker callers receive
// cleanupID to remove the container on timeout.
func astraAgentSandboxExecCommand(work string, timeoutSec int, cleanupID string, props []string, argv []string) (string, []string, string, error) {
	backend, err := astraAgentSandboxBackendName()
	if err != nil {
		return "", nil, "", err
	}
	if backend == "docker" {
		for _, p := range props {
			if strings.HasPrefix(p, "--property=IPAddress") || strings.HasPrefix(p, "--property=PrivateNetwork=no") ||
				strings.HasPrefix(p, "--setenv=HTTP_PROXY") || strings.HasPrefix(p, "--setenv=HTTPS_PROXY") ||
				strings.HasPrefix(p, "--setenv=ALL_PROXY") || strings.HasPrefix(p, "--setenv=http_proxy") ||
				strings.HasPrefix(p, "--setenv=https_proxy") || strings.HasPrefix(p, "--setenv=all_proxy") {
				return "", nil, "", fmt.Errorf("Docker 沙箱不支持 systemd 网络策略参数")
			}
		}
		var env []string
		for _, p := range props {
			if strings.HasPrefix(p, "--setenv=") {
				env = append(env, strings.TrimPrefix(p, "--setenv="))
			}
		}
		if cleanupID == "" {
			cleanupID = astraAgentExtensionUnit("astra-agent-run")
		}
		bin, args, err := astraAgentDockerBuildCommandArgs(work, timeoutSec, cleanupID, argv, env)
		if err != nil {
			return "", nil, "", err
		}
		return bin, args, cleanupID, nil
	}
	wrappedProps, finalArgs, err := astraAgentContainerWrap(work, props, argv)
	if err != nil {
		return "", nil, "", err
	}
	return "systemd-run", append(wrappedProps, finalArgs...), "", nil
}
