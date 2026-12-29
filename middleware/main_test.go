package middleware

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "astra-middleware-test-*")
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
