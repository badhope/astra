package controller

import (
	"strings"
	"testing"
)

func TestAstraAgentWorkflowTemplatesAndValidation(t *testing.T) {
	for _, tpl := range []string{"research_report", "implement_test", "dual_review"} {
		a, err := astraAgentWorkflowParseArgs(`{"template":"` + tpl + `","task":"测试任务","max_steps":8}`)
		if err != nil {
			t.Fatalf("parse %s: %v", tpl, err)
		}
		norm, steps, err := astraAgentWorkflowNormalizeAndValidate(a)
		if err != nil || norm != tpl || len(steps) == 0 {
			t.Fatalf("template %s invalid: norm=%q steps=%d err=%v", tpl, norm, len(steps), err)
		}
		for _, st := range steps {
			if _, ok := astraAgentSubagentLookupRole(st.Role); !ok {
				t.Fatalf("template %s step %s bad role %s", tpl, st.ID, st.Role)
			}
			if strings.TrimSpace(st.Task) == "" {
				t.Fatalf("template %s step %s empty task", tpl, st.ID)
			}
			if st.MaxSteps != 8 {
				t.Fatalf("template %s step %s max_steps=%d, want 8", tpl, st.ID, st.MaxSteps)
			}
		}
	}
	if _, _, err := astraAgentWorkflowTemplateSteps("unknown", "x", ""); err == nil {
		t.Fatal("unknown template should fail")
	}
	if _, _, err := astraAgentWorkflowTemplateSteps("research_report", "", ""); err == nil {
		t.Fatal("missing task should fail")
	}

	valid := astraAgentWorkflowArgs{Steps: []astraAgentWorkflowStep{
		{ID: "a", Role: "researcher", Task: "查资料"},
		{ID: "b", Role: "reviewer", Task: "审查", DependsOn: []string{"a"}},
		{ID: "c", Role: "tester", Task: "测试", DependsOn: []string{"a", "b"}},
	}}
	tpl, steps, err := astraAgentWorkflowNormalizeAndValidate(valid)
	if err != nil || tpl != "custom" || len(steps) != 3 {
		t.Fatalf("valid custom workflow failed: tpl=%q steps=%d err=%v", tpl, len(steps), err)
	}
	cycle := astraAgentWorkflowArgs{Steps: []astraAgentWorkflowStep{
		{ID: "a", Role: "researcher", Task: "a", DependsOn: []string{"b"}},
		{ID: "b", Role: "coder", Task: "b", DependsOn: []string{"a"}},
	}}
	if _, _, err := astraAgentWorkflowNormalizeAndValidate(cycle); err == nil || !strings.Contains(err.Error(), "循环") {
		t.Fatalf("cycle should fail, got %v", err)
	}
	dup := astraAgentWorkflowArgs{Steps: []astraAgentWorkflowStep{
		{ID: "a", Role: "researcher", Task: "a"},
		{ID: "a", Role: "coder", Task: "b"},
	}}
	if _, _, err := astraAgentWorkflowNormalizeAndValidate(dup); err == nil {
		t.Fatal("duplicate step id should fail")
	}
	unknownDep := astraAgentWorkflowArgs{Steps: []astraAgentWorkflowStep{{ID: "a", Role: "coder", Task: "a", DependsOn: []string{"missing"}}}}
	if _, _, err := astraAgentWorkflowNormalizeAndValidate(unknownDep); err == nil {
		t.Fatal("unknown dependency should fail")
	}
	badRole := astraAgentWorkflowArgs{Steps: []astraAgentWorkflowStep{{ID: "a", Role: "unknown", Task: "a"}}}
	if _, _, err := astraAgentWorkflowNormalizeAndValidate(badRole); err == nil {
		t.Fatal("unknown role should fail")
	}
	if _, err := astraAgentWorkflowParseArgs("not-json"); err == nil {
		t.Fatal("non-JSON args should fail")
	}
	if strings.TrimSpace(astraAgentFormatSubtask(nil, 100)) != "" {
		t.Fatal("nil subtask should format empty")
	}
	if astraAgentSubtaskStatusLabel("stopped") != "已停止" || astraAgentSubtaskStatusLabel("queued") != "排队中" {
		t.Fatal("status labels wrong")
	}
}
