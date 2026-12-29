package controller

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/badhope/astra/model"
)

func TestAstraAgentReviewDiffParseAndGate(t *testing.T) {
	diff := "diff --git a/src/a.go b/src/a.go\n" +
		"--- a/src/a.go\n" +
		"+++ b/src/a.go\n" +
		"@@ -10,3 +10,4 @@ func main() {\n" +
		" context1\n" +
		"-oldLine\n" +
		"+newLine1\n" +
		"+newLine2\n" +
		" context2\n" +
		"diff --git a/README.md b/README.md\n" +
		"--- a/README.md\n" +
		"+++ b/README.md\n" +
		"@@ -1,1 +1,2 @@\n" +
		" # title\n" +
		"+added doc\n"
	info := astraAgentReviewParseDiff(diff)
	if info.Stats.Additions != 3 || info.Stats.Deletions != 1 || len(info.Stats.Files) != 2 {
		t.Fatalf("unexpected stats: %+v", info.Stats)
	}
	if !info.AddedLines["src/a.go"][11] || !info.AddedLines["src/a.go"][12] || !info.AddedLines["README.md"][2] {
		t.Fatalf("unexpected added lines: %+v", info.AddedLines)
	}
	if info.AddedLines["src/a.go"][10] || info.AddedLines["src/a.go"][13] {
		t.Fatalf("context line must not be treated as added")
	}
	raw := []astraAgentReviewFinding{
		{Severity: "warning", Path: "b/src/a.go", Line: 11, Title: "空指针风险", Body: "需要判空"},
		{Severity: "info", Path: "src/a.go", Line: 99, Title: "非新增行", Body: "不应行内评论"},
	}
	findings := astraAgentReviewFinalizeFindings(info, raw, 10)
	if len(findings) != 2 {
		t.Fatalf("want 2 findings, got %d", len(findings))
	}
	if findings[0].Severity != "medium" || findings[0].Path != "src/a.go" || !findings[0].Inline {
		t.Fatalf("unexpected first finding: %+v", findings[0])
	}
	if findings[1].Inline {
		t.Fatalf("finding on non-added line must not be inline")
	}
	if v := astraAgentReviewVerdict("high", findings); v != "warn" {
		t.Fatalf("medium finding should warn under high gate, got %s", v)
	}
	findings = append(findings, astraAgentReviewFinding{Severity: "high", Path: "src/a.go", Line: 12, Title: "权限绕过", Body: "需要校验"})
	findings = astraAgentReviewFinalizeFindings(info, findings, 10)
	if v := astraAgentReviewVerdict("high", findings); v != "block" {
		t.Fatalf("high finding should block under high gate, got %s", v)
	}
	if v := astraAgentReviewVerdict("never", findings); v != "warn" {
		t.Fatalf("never gate should not block, got %s", v)
	}
	if v := astraAgentReviewVerdict("critical", findings); v != "warn" {
		t.Fatalf("critical gate should not block on high, got %s", v)
	}
	if v := astraAgentReviewVerdict("any", []astraAgentReviewFinding{{Severity: "low"}}); v != "block" {
		t.Fatalf("any gate should block on low, got %s", v)
	}
	if v := astraAgentReviewVerdict("high", nil); v != "pass" {
		t.Fatalf("no findings should pass, got %s", v)
	}
}

func TestAstraAgentReviewJSONExtraction(t *testing.T) {
	raw := "审查完成：\n```json\n{\"summary\":\"发现 1 个安全问题\",\"findings\":[{\"severity\":\"critical\",\"path\":\"a.go\",\"line\":12,\"title\":\"硬编码密钥\",\"body\":\"移除密钥\"}]}\n```\n谢谢"
	summary, findings, ok := astraAgentReviewExtractJSON(raw)
	if !ok || summary != "发现 1 个安全问题" || len(findings) != 1 || findings[0].Severity != "critical" {
		t.Fatalf("unexpected extraction: ok=%v summary=%q findings=%+v", ok, summary, findings)
	}
	if _, _, ok := astraAgentReviewExtractJSON("模型只输出了普通文字，没有 JSON"); ok {
		t.Fatalf("plain text should not parse as JSON")
	}
}

func TestAstraAgentReviewRulesFromRepoFile(t *testing.T) {
	requireSandboxPrivileges(t)
	root := astraAgentSandboxRoot
	if err := os.MkdirAll(root, 0o711); err != nil {
		t.Fatal(err)
	}
	name := "project-991-0123456789abcdef"
	ws := filepath.Join(root, name)
	_ = os.RemoveAll(ws)
	defer os.RemoveAll(ws)
	if err := os.MkdirAll(filepath.Join(ws, ".astra"), 0o755); err != nil {
		t.Fatal(err)
	}
	content := `{"block_on":"critical","rules":["禁止 SQL 拼接","必须补测试"],"instructions":"只审 src","max_findings":5}`
	if err := os.WriteFile(filepath.Join(ws, ".astra", "review.json"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	project := &model.AstraAgentProject{Id: 991, Workspace: name}
	hook := &model.AstraAgentGitHook{ReviewBlockOn: "high"}
	rules, source := astraAgentReviewLoadRules(project, hook)
	if source != "repo" || rules.BlockOn != "critical" || len(rules.Rules) != 2 || rules.Rules[0] != "禁止 SQL 拼接" || rules.MaxFindings != 5 || rules.Instructions != "只审 src" {
		t.Fatalf("unexpected rules: source=%s %+v", source, rules)
	}
	// 文件损坏时退回默认规则和 hook 配置
	if err := os.WriteFile(filepath.Join(ws, ".astra", "review.json"), []byte("{bad json"), 0o644); err != nil {
		t.Fatal(err)
	}
	rules, source = astraAgentReviewLoadRules(project, hook)
	if source != "default_invalid" || rules.BlockOn != "high" || rules.MaxFindings == 0 {
		t.Fatalf("invalid rules should fall back: source=%s %+v", source, rules)
	}
}
