//go:build !windows

package controller

import (
	"os"
	"syscall"
)

// openNoFollow prevents following symlinks when opening workspace files on Unix.
const openNoFollow = syscall.O_NOFOLLOW

// setProcessCredential drops the child process to the sandbox UID/GID on Unix.
func setProcessCredential(attr *syscall.SysProcAttr, uid, gid int) {
	attr.Credential = &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}
}

// xjDiskStats returns total and available capacity in GiB for a filesystem path.
func xjDiskStats(path string) (totalGB, freeGB float64, err error) {
	var st syscall.Statfs_t
	if err = syscall.Statfs(path, &st); err != nil {
		return 0, 0, err
	}
	const gb = 1024 * 1024 * 1024
	total := float64(st.Blocks) * float64(st.Bsize)
	free := float64(st.Bavail) * float64(st.Bsize)
	return total / gb, free / gb, nil
}

// xjAgentChown applies Unix ownership to sandbox workspaces.
func xjAgentChown(path string, uid, gid int) error { return os.Chown(path, uid, gid) }

// xjAgentDefaultSandboxRoot is the host sandbox workspace root.
func xjAgentDefaultSandboxRoot() string { return "/var/lib/astra-agent-runs" }

// xjAgentSkipUnixOwnership is false on Unix where sandbox UID/GID matters.
func xjAgentSkipUnixOwnership() bool { return false }
