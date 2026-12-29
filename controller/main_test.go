package controller

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "astra-controller-test-*")
	if err != nil {
		panic(err)
	}
	keyFile := filepath.Join(dir, "token.key")
	key := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	if err := os.WriteFile(keyFile, []byte(key), 0o600); err != nil {
		panic(err)
	}
	_ = os.Setenv("ASTRA_TOKEN_KEY_FILE", keyFile)
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// requireSandboxPrivileges skips host-sandbox tests when the test process cannot
// create sandbox directories or switch to the configured astraagent user.
func requireSandboxPrivileges(t *testing.T) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("requires root for astraagent sandbox ownership")
	}
	if _, _, err := astraAgentSandboxIDs(); err != nil {
		t.Skip("requires configured astraagent sandbox user")
	}
}
