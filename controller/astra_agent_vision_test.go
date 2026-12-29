package controller

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/badhope/astra/model"
)

func TestAstraAgentReadImageToolAndSafety(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o700); err != nil {
		t.Fatal(err)
	}
	img := filepath.Join(dir, "assets", "shot.PNG")
	if err := os.WriteFile(img, []byte("fake-png-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := astraAgentReadImageTool(1, dir, `{"name":"assets/shot.PNG"}`)
	if err != nil || !strings.Contains(out, "workspace:assets/shot.PNG") || !strings.Contains(out, "image/png") {
		t.Fatalf("read_image = %q, %v", out, err)
	}
	refs := astraAgentReadImageRefs(1, dir, `{"name":"assets/shot.PNG"}`)
	if len(refs) != 1 || refs[0] != "workspace:assets/shot.PNG" {
		t.Fatalf("refs = %v", refs)
	}
	// 路径穿越必须拒绝
	if _, err := astraAgentReadImageTool(1, dir, `{"name":"../etc/passwd"}`); err == nil {
		t.Fatal("traversal should fail")
	}
	// 非图片扩展名必须拒绝
	txt := filepath.Join(dir, "secret.txt")
	_ = os.WriteFile(txt, []byte("x"), 0o600)
	if _, err := astraAgentReadImageTool(1, dir, `{"name":"secret.txt"}`); err == nil {
		t.Fatal("non-image should fail")
	}
	// 符号链接必须拒绝
	link := filepath.Join(dir, "assets", "link.png")
	if err := os.Symlink(txt, link); err == nil {
		if _, err := astraAgentReadImageTool(1, dir, `{"name":"assets/link.png"}`); err == nil {
			t.Fatal("symlink should fail")
		}
	}
	// 超过 8MB 必须拒绝
	big := filepath.Join(dir, "big.jpg")
	if err := os.WriteFile(big, make([]byte, 9<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := astraAgentReadImageTool(1, dir, `{"name":"big.jpg"}`); err == nil || !strings.Contains(err.Error(), "过大") {
		t.Fatalf("oversized should fail: %v", err)
	}
}

func TestAstraAgentStepImageMessageWorkspace(t *testing.T) {
	ws := filepath.Join(astraAgentSandboxRoot, "task-987654-0123456789abcdef")
	if err := os.MkdirAll(ws, 0o700); err != nil {
		t.Skipf("workspace root unavailable: %v", err)
	}
	defer os.RemoveAll(ws)
	if err := os.WriteFile(filepath.Join(ws, "a.png"), []byte("fake-image"), 0o600); err != nil {
		t.Fatal(err)
	}
	task := &model.AstraAgentTask{Id: 987654, Workspace: "task-987654-0123456789abcdef"}
	st := astraAgentStep{Index: 2, Action: "read_image", Images: []string{"workspace:a.png"}}
	msg := astraAgentStepImageMessage(task, st)
	if msg == nil || msg["role"] != "user" {
		t.Fatalf("image msg missing: %+v", msg)
	}
	raw, _ := json.Marshal(msg)
	if !strings.Contains(string(raw), "data:image/png;base64,") || !strings.Contains(string(raw), "image_url") {
		t.Fatalf("image msg payload wrong: %s", raw)
	}
	// 再次验证上下文重建会带上多模态 content parts
	msgs := astraAgentBuildStepMessagesTier(task, []astraAgentStep{st}, "system", astraAgentContextTiers[0])
	found := false
	for _, m := range msgs {
		if parts, ok := m["content"].([]any); ok && len(parts) >= 2 {
			if p0, ok := parts[0].(map[string]any); ok && p0["type"] == "text" {
				if p1, ok := parts[1].(map[string]any); ok && p1["type"] == "image_url" {
					found = true
				}
			}
		}
	}
	if !found {
		t.Fatalf("context builder did not attach image parts")
	}
}
