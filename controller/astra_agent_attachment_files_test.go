package controller

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAstraAgentWorkspaceAttachmentPathsAndMaterialize(t *testing.T) {
	requireSandboxPrivileges(t)
	atts := []astraAgentAttachment{
		{ID: "1", Kind: "text", Name: "data.csv", Text: "a,b\n1,2\n"},
		{ID: "2", Kind: "text", Name: "data.csv", Text: "second"},
		{ID: "3", Kind: "text", Name: "report.pdf", Text: "PDF text"},
		{ID: "4", Kind: "image", Name: "shot", DataUrl: "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("PNGTEST"))},
	}
	rels := astraAgentWorkspaceAttachmentRelPaths(atts)
	want := []string{"attachments/data.csv", "attachments/data-2.csv", "attachments/report.pdf.txt", "attachments/shot.png"}
	if strings.Join(rels, ",") != strings.Join(want, ",") {
		t.Fatalf("rels = %v, want %v", rels, want)
	}
	work := filepath.Join(astraAgentSandboxRoot, "attprobe-test-"+t.Name())
	_ = os.RemoveAll(work)
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(work)
	if err := astraAgentPrepareSandboxWork(work); err != nil {
		t.Fatal(err)
	}
	saved, err := astraAgentMaterializeAttachments(work, atts)
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	if len(saved) != 4 {
		t.Fatalf("saved = %v", saved)
	}
	b, err := os.ReadFile(filepath.Join(work, "attachments", "data.csv"))
	if err != nil || string(b) != "a,b\n1,2\n" {
		t.Fatalf("data.csv content = %q err=%v", string(b), err)
	}
	b, _ = os.ReadFile(filepath.Join(work, "attachments", "report.pdf.txt"))
	if string(b) != "PDF text" {
		t.Fatalf("report text = %q", string(b))
	}
	b, _ = os.ReadFile(filepath.Join(work, "attachments", "shot.png"))
	if string(b) != "PNGTEST" {
		t.Fatalf("image = %q", string(b))
	}
	// 已存在不覆盖
	_ = os.WriteFile(filepath.Join(work, "attachments", "data.csv"), []byte("changed"), 0o600)
	if _, err := astraAgentMaterializeAttachments(work, atts); err != nil {
		t.Fatalf("second materialize: %v", err)
	}
	b, _ = os.ReadFile(filepath.Join(work, "attachments", "data.csv"))
	if string(b) != "changed" {
		t.Fatalf("existing file overwritten: %q", string(b))
	}
	prompt := astraAgentWorkspaceAttachmentPrompt(work)
	if !strings.Contains(prompt, "attachments/data.csv") || !strings.Contains(prompt, "attachments/report.pdf.txt") {
		t.Fatalf("prompt missing attachments: %s", prompt)
	}
}
