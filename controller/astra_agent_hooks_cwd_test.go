package controller

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAstraAgentProjectHookRunsInWorkspaceDir(t *testing.T) {
	requireAstraExtensionSandbox(t)
	dir, err := os.MkdirTemp(astraAgentSandboxRoot, "ext-hook-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if err := os.WriteFile(filepath.Join(dir, "marker.txt"), []byte("workspace-marker"), 0o644); err != nil {
		t.Fatal(err)
	}
	blocked, msg := astraAgentRunHookList(context.Background(), 1, "PreToolUse", map[string]any{"tool": "x"},
		[]astraAgentHookConfig{{Event: "PreToolUse", Command: "cat marker.txt", TimeoutMs: 2000}}, "project", dir)
	if blocked {
		t.Fatalf("hook unexpectedly blocked: %q", msg)
	}
	if !strings.Contains(msg, "workspace-marker") {
		t.Fatalf("project hook did not run in workspace dir: %q", msg)
	}
}

func TestAstraAgentAdminHookStillRunsInTempDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("workspace-secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, msg := astraAgentRunHookList(context.Background(), 1, "PreToolUse", map[string]any{"tool": "x"},
		[]astraAgentHookConfig{{Event: "PreToolUse", Command: "cat secret.txt 2>/dev/null || echo no-workspace-file", TimeoutMs: 2000}}, "admin", os.TempDir())
	if strings.Contains(msg, "workspace-secret") {
		t.Fatalf("admin hook should not inherit project workspace: %q", msg)
	}
	if !strings.Contains(msg, "no-workspace-file") {
		t.Fatalf("admin hook unexpected output: %q", msg)
	}
}
