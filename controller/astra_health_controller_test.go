package controller

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAstraLatestBackupSnapshotRecognizesEncryptedVaultBackup(t *testing.T) {
	now := time.Date(2026, 12, 26, 13, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	enc := filepath.Join(dir, "one-api-20261226.db.gz.enc")
	require.NoError(t, os.WriteFile(enc, make([]byte, 4096), 0o600))
	mod := now.Add(-9 * time.Hour)
	require.NoError(t, os.Chtimes(enc, mod, mod))

	age, size, ok := astraLatestBackupSnapshot(now, []string{dir})
	require.True(t, ok)
	assert.InDelta(t, 9, age, 0.01)
	assert.InDelta(t, 4096.0/(1024*1024), size, 0.0001)
}

func TestAstraLatestBackupSnapshotPrefersNewestAndRejectsStale(t *testing.T) {
	now := time.Date(2026, 12, 26, 13, 0, 0, 0, time.UTC)
	dir := t.TempDir()
	old := filepath.Join(dir, "one-api-20261224.db.gz.enc")
	fresh := filepath.Join(dir, "one-api-20261226.db.gz.enc")
	ignored := filepath.Join(dir, "one-api-pre-free-channels.db")
	require.NoError(t, os.WriteFile(old, []byte("old"), 0o600))
	require.NoError(t, os.WriteFile(fresh, []byte("fresh"), 0o600))
	require.NoError(t, os.WriteFile(ignored, []byte("ignored"), 0o600))
	oldMod := now.Add(-48 * time.Hour)
	freshMod := now.Add(-2 * time.Hour)
	require.NoError(t, os.Chtimes(old, oldMod, oldMod))
	require.NoError(t, os.Chtimes(fresh, freshMod, freshMod))
	require.NoError(t, os.Chtimes(ignored, freshMod, freshMod))

	age, _, ok := astraLatestBackupSnapshot(now, []string{filepath.Join(dir, "missing"), dir})
	require.True(t, ok)
	assert.InDelta(t, 2, age, 0.01)

	require.NoError(t, os.Remove(fresh))
	age, _, freshOK := astraLatestBackupSnapshot(now, []string{dir})
	require.False(t, freshOK) // stale backup must fail the 30h health threshold
	assert.InDelta(t, 48, age, 0.01)
}
