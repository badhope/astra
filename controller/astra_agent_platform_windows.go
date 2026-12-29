//go:build windows

package controller

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
	"syscall"
)

// Windows does not expose O_NOFOLLOW; the workspace helpers still validate
// paths with Lstat before opening files.
const openNoFollow = 0

// Windows has no Unix process credentials; keep the attribute unchanged.
func setProcessCredential(attr *syscall.SysProcAttr, uid, gid int) {}

// astraDiskStats returns total and available capacity in GiB for a drive path.
func astraDiskStats(path string) (totalGB, freeGB float64, err error) {
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, err
	}
	var freeAvailable, total, free uint64
	if err = windows.GetDiskFreeSpaceEx(ptr, &freeAvailable, &total, &free); err != nil {
		return 0, 0, err
	}
	const gb = 1024 * 1024 * 1024
	return float64(total) / gb, float64(freeAvailable) / gb, nil
}

// astraAgentChown is a no-op on Windows where Unix UID/GID ownership does not exist.
func astraAgentChown(path string, uid, gid int) error { return nil }

// astraAgentDefaultSandboxRoot keeps desktop task workspaces under LocalAppData.
func astraAgentDefaultSandboxRoot() string {
	base, err := os.UserCacheDir()
	if err != nil || base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "Astra", "agent-runs")
}

// astraAgentSkipUnixOwnership lets desktop mode run without an astraagent account.
func astraAgentSkipUnixOwnership() bool { return true }
