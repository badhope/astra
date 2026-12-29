package controller

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestAstraLimitedBufferTruncatesAndKeepsDraining(t *testing.T) {
	b := &astraLimitedBuffer{limit: 8}
	n, err := b.Write([]byte("1234567890"))
	if err != nil || n != 10 {
		t.Fatalf("Write() = %d, %v; want 10, nil", n, err)
	}
	n, err = b.Write([]byte("abcdef"))
	if err != nil || n != 6 {
		t.Fatalf("Write() second = %d, %v; want 6, nil", n, err)
	}
	got := b.String()
	if !strings.HasPrefix(got, "12345678") || !strings.Contains(got, "已截断") {
		t.Fatalf("String() = %q; want prefix 12345678 and truncation marker", got)
	}
}

func TestAstraAgentReadArtifactFileOnlyRegular(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "ok.txt")
	if err := os.WriteFile(good, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	data, err := astraAgentReadArtifactFile(dir, "ok.txt")
	if err != nil || string(data) != "hello" {
		t.Fatalf("regular file read = %q, %v; want hello, nil", data, err)
	}

	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := astraAgentReadArtifactFile(dir, "link.txt"); err == nil {
		t.Fatal("symlink must be rejected")
	}

	if err := syscall.Mkfifo(filepath.Join(dir, "pipe.txt"), 0o600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	if _, err := astraAgentReadArtifactFile(dir, "pipe.txt"); err == nil {
		t.Fatal("fifo must be rejected")
	}

	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := astraAgentReadArtifactFile(dir, "sub"); err == nil {
		t.Fatal("directory must be rejected")
	}
}
