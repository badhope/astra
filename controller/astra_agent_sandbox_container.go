package controller

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/badhope/astra/common"
)

const (
	astraAgentSandboxBackendEnv = "ASTRA_AGENT_SANDBOX_BACKEND"
	astraAgentContainerWorkDir  = "/work"
)

var astraAgentContainerSkipSystemdProps = map[string]bool{
	"--property=ProtectSystem=strict":      true,
	"--property=ProtectHome=yes":           true,
	"--property=ProtectKernelTunables=yes": true,
	"--property=ProtectKernelModules=yes":  true,
	"--property=ProtectControlGroups=yes":  true,
	"--property=ProtectClock=yes":          true,
	"--property=RestrictSUIDSGID=yes":      true,
	"--property=RestrictRealtime=yes":      true,
	"--property=LockPersonality=yes":       true,
	"--property=PrivateDevices=yes":        true,
	"--property=PrivateTmp=yes":            true,
}

var astraAgentContainerCacheEnvKeys = map[string]bool{
	"PIP_CACHE_DIR":     true,
	"UV_CACHE_DIR":      true,
	"npm_config_cache":  true,
	"NPM_CONFIG_CACHE":  true,
	"YARN_CACHE_FOLDER": true,
	"GOMODCACHE":        true,
	"GOCACHE":           true,
	"XDG_CACHE_HOME":    true,
}

// astraAgentSandboxBackendName 决定任务执行沙箱后端：
// auto/未设置：有 bubblewrap 时默认 bwrap 容器级命名空间隔离，否则回退 systemd 沙箱；
// systemd：强制旧 systemd 沙箱（用于兼容与排障）；
// bwrap/container/bubblewrap：强制容器隔离，缺少 bwrap 时 fail closed，不静默降级。
func astraAgentSandboxBackendName() (string, error) {
	mode := strings.ToLower(strings.TrimSpace(common.AgentEnv(astraAgentSandboxBackendEnv)))
	switch mode {
	case "systemd", "legacy":
		return "systemd", nil
	case "bwrap", "container", "bubblewrap":
		if _, err := exec.LookPath("bwrap"); err != nil {
			return "", fmt.Errorf("已要求容器沙箱但未找到 bwrap（请安装 bubblewrap）")
		}
		return "bwrap", nil
	case "docker", "remote-docker":
		if _, err := astraAgentDockerBinary(); err != nil {
			return "", err
		}
		if _, err := astraAgentDockerImage(); err != nil {
			return "", err
		}
		return "docker", nil
	}
	if _, err := exec.LookPath("bwrap"); err == nil {
		return "bwrap", nil
	}
	return "systemd", nil
}

func astraAgentSandboxUsesContainer() bool {
	name, err := astraAgentSandboxBackendName()
	return err == nil && (name == "bwrap" || name == "docker")
}

// astraAgentContainerWrap 将 systemd-run 参数与执行命令包装为 bubblewrap 容器级隔离：
// 新 PID/IPC/UTS/cgroup 命名空间、只读最小根文件系统（只暴露 /usr 与白名单 /etc 文件）、
// 独立 /dev /proc /tmp、工作区绑定到 /work；cgroup 限额与出站网络白名单仍由外层 systemd-run 提供。
func astraAgentContainerWrap(work string, props, cmdArgs []string) ([]string, []string, error) {
	backend, err := astraAgentSandboxBackendName()
	if err != nil {
		return nil, nil, err
	}
	if backend != "bwrap" {
		return props, cmdArgs, nil
	}
	cleanWork := filepath.Clean(work)
	if cleanWork == "" || !strings.HasPrefix(cleanWork, astraAgentSandboxRoot+string(os.PathSeparator)) {
		return nil, nil, fmt.Errorf("任务工作区路径非法")
	}
	newProps := make([]string, 0, len(props)+2)
	cacheDirs := make(map[string]bool)
	cacheRoot := filepath.Clean(astraAgentCacheRoot())
	for _, p := range props {
		// 这些 systemd 加固项由 bwrap 的独立 rootfs/PID/mount/proc/dev 命名空间接管；
		// 同时保留会与外层 userns/bwrap mount 冲突（RestrictSUIDSGID 等会导致 open /usr ENOSYS），
		// 因此容器后端只保留 cgroup 资源限制、NoNewPrivileges、空 CapabilityBoundingSet 与网络白名单。
		if astraAgentContainerSkipSystemdProps[p] {
			continue
		}
		if p == "--property=RestrictNamespaces=yes" {
			newProps = append(newProps, "--property=RestrictNamespaces=no")
			continue
		}
		if strings.HasPrefix(p, "--setenv=") {
			key, val, ok := strings.Cut(strings.TrimPrefix(p, "--setenv="), "=")
			if ok {
				if val == cleanWork {
					val = astraAgentContainerWorkDir
				} else if strings.HasPrefix(val, cleanWork+string(os.PathSeparator)) {
					val = astraAgentContainerWorkDir + strings.TrimPrefix(val, cleanWork)
				}
				if astraAgentContainerCacheEnvKeys[key] && strings.HasPrefix(val, "/") && !strings.HasPrefix(val, astraAgentContainerWorkDir) {
					userDir := filepath.Dir(filepath.Clean(val))
					if userDir != cacheRoot && strings.HasPrefix(userDir, cacheRoot+string(os.PathSeparator)) {
						cacheDirs[userDir] = true
					}
				}
				newProps = append(newProps, "--setenv="+key+"="+val)
				continue
			}
		}
		newProps = append(newProps, p)
	}
	bwrapArgs := astraAgentContainerBaseArgs(cleanWork, cacheRoot, cacheDirs)
	bwrapArgs = append(bwrapArgs, "--")
	bwrapArgs = append(bwrapArgs, cmdArgs...)
	return newProps, bwrapArgs, nil
}

func astraAgentContainerBaseArgs(work, cacheRoot string, cacheDirs map[string]bool) []string {
	args := []string{
		"bwrap",
		"--die-with-parent",
		"--new-session",
		"--unshare-pid",
		"--unshare-ipc",
		"--unshare-uts",
		"--unshare-cgroup-try",
		"--cap-drop", "ALL",
		"--ro-bind", "/usr", "/usr",
	}
	for _, link := range [][2]string{{"usr/bin", "/bin"}, {"usr/sbin", "/sbin"}, {"usr/lib", "/lib"}, {"usr/lib64", "/lib64"}} {
		if _, err := os.Stat("/" + link[0]); err == nil {
			args = append(args, "--symlink", link[0], link[1])
		}
	}
	args = append(args, "--dir", "/etc")
	for _, dir := range []string{"/etc/alternatives", "/etc/ssl", "/etc/ca-certificates"} {
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			args = append(args, "--ro-bind", dir, dir)
		}
	}
	for _, file := range []string{
		"/etc/ld.so.cache", "/etc/passwd", "/etc/group", "/etc/nsswitch.conf",
		"/etc/hosts", "/etc/localtime", "/etc/timezone", "/etc/mime.types",
		"/etc/protocols", "/etc/services", "/etc/gitconfig",
	} {
		if st, err := os.Stat(file); err == nil && st.Mode().IsRegular() {
			args = append(args, "--ro-bind", file, file)
		}
	}
	args = append(args, "--dev", "/dev", "--proc", "/proc", "--tmpfs", "/tmp")

	dirs := make([]string, 0, len(cacheDirs))
	for dir := range cacheDirs {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	created := map[string]bool{"/": true, "/etc": true, "/usr": true, "/proc": true, "/dev": true, "/tmp": true}
	for _, dir := range dirs {
		clean := filepath.Clean(dir)
		if clean != cacheRoot && !strings.HasPrefix(clean, cacheRoot+string(os.PathSeparator)) {
			continue
		}
		st, err := os.Lstat(clean)
		if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			continue
		}
		cur := ""
		for _, part := range strings.Split(strings.TrimPrefix(clean, "/"), "/") {
			if part == "" {
				continue
			}
			cur += "/" + part
			if cur == clean {
				break
			}
			if !created[cur] {
				args = append(args, "--dir", cur)
				created[cur] = true
			}
		}
		args = append(args, "--bind", clean, clean)
	}
	args = append(args, "--bind", work, astraAgentContainerWorkDir, "--chdir", astraAgentContainerWorkDir)
	return args
}
