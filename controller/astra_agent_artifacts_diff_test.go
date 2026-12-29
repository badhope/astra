package controller

import (
	"strings"
	"testing"
)

func TestAstraAgentUnifiedDiff(t *testing.T) {
	diff, added, deleted := astraAgentUnifiedDiff("a.txt", "line1\nline2\nline3\n", "line1\nline2 changed\nline3\nline4\n")
	if added != 2 || deleted != 1 {
		t.Fatalf("added/deleted = %d/%d, want 2/1", added, deleted)
	}
	for _, want := range []string{
		"--- a/a.txt\n+++ b/a.txt\n@@ -1,3 +1,4 @@\n",
		" line1\n-line2\n+line2 changed\n line3\n+line4\n",
	} {
		if !strings.Contains(diff, want) {
			t.Fatalf("diff missing %q:\n%s", want, diff)
		}
	}

	// 新增文件：旧内容为空，hunk 头保持 `-1,0` 格式，供 CLI --apply 组装补丁。
	diff, added, deleted = astraAgentUnifiedDiff("new.txt", "", "a\nb\n")
	if added != 2 || deleted != 0 {
		t.Fatalf("added/deleted = %d/%d, want 2/0", added, deleted)
	}
	if !strings.Contains(diff, "@@ -1,0 +1,2 @@\n+a\n+b\n") {
		t.Fatalf("unexpected added-file diff:\n%s", diff)
	}

	if diff, added, deleted = astraAgentUnifiedDiff("same.txt", "x\n", "x\n"); diff != "" || added != 0 || deleted != 0 {
		t.Fatalf("identical text should produce empty diff, got %q %d %d", diff, added, deleted)
	}
}
