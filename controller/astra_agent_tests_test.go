package controller

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAstraAgentRunTestsDetection(t *testing.T) {
	dir := t.TempDir()
	// 空目录：给明确提示而不是报错。
	out, _, err := astraAgentRunTestsTool(context.Background(), 1, dir, 1, `{}`)
	if err != nil || !strings.Contains(out, "未检测到") {
		t.Fatalf("empty workspace: %q %v", out, err)
	}
	// 命令注入形状的 target 必须拒绝。
	if _, _, err := astraAgentRunTestsTool(context.Background(), 1, dir, 1, `{"framework":"go","target":"./...; rm -rf /"}`); err == nil {
		t.Fatal("unsafe target must be rejected")
	}
	if _, _, err := astraAgentRunTestsTool(context.Background(), 1, dir, 1, `{"framework":"unknown"}`); err == nil {
		t.Fatal("unknown framework must be rejected")
	}
	// 项目探测辅助函数。
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !astraAgentTestPathExists(dir, "go.mod") {
		t.Fatal("go.mod should be detected")
	}
	if astraAgentTestNpmHasTest(dir) || astraAgentTestHasPythonTests(dir) {
		t.Fatal("unexpected npm/python detection")
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"scripts":{"test":"echo ok","dev":"x"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if !astraAgentTestNpmHasTest(dir) {
		t.Fatal("npm test script should be detected")
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"scripts":{"dev":"x"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if astraAgentTestNpmHasTest(dir) {
		t.Fatal("package.json without test script should not match")
	}
	if err := os.MkdirAll(filepath.Join(dir, "tests"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tests", "test_demo.py"), []byte("def test_ok():\n    assert 1 == 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !astraAgentTestHasPythonTests(dir) {
		t.Fatal("python tests should be detected")
	}
}
