package controller

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAstraAgentWorkspaceRecipeLoading(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".astra", "recipes"), 0o755); err != nil {
		t.Fatal(err)
	}
	recipe := `{"title":"修复并审查","parameters":["target"],"steps":[{"id":"fix","role":"coder","task":"修复 {{target}}"},{"id":"review","role":"reviewer","task":"审查 {{target}} 的修复","depends_on":["fix"]}]}`
	if err := os.WriteFile(filepath.Join(dir, ".astra", "recipes", "fix_review.json"), []byte(recipe), 0o644); err != nil {
		t.Fatal(err)
	}
	args, err := astraAgentLoadRecipe(dir, "fix_review", map[string]string{"target": "登录 bug"})
	if err != nil {
		t.Fatal(err)
	}
	if len(args.Steps) != 2 || args.Steps[0].Task != "修复 登录 bug" || args.Steps[1].Task != "审查 登录 bug 的修复" {
		t.Fatalf("unexpected recipe: %+v", args.Steps)
	}
	tpl, steps, err := astraAgentWorkflowNormalizeAndValidate(args)
	if err != nil || tpl != "fix_review" || len(steps) != 2 {
		t.Fatalf("normalize recipe failed: tpl=%s steps=%d err=%v", tpl, len(steps), err)
	}
	if _, err := astraAgentLoadRecipe(dir, "fix_review", map[string]string{}); err == nil {
		t.Fatal("missing required parameter should fail")
	}
	if _, err := astraAgentLoadRecipe(dir, "../etc/passwd", nil); err == nil {
		t.Fatal("invalid recipe name should fail")
	}
}
