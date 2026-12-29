package controller

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/badhope/astra/model"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupAstraGoalTestDB(t *testing.T) *model.AstraAgentTask {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = oldDB })
	if err := db.AutoMigrate(&model.AstraAgentTask{}, &model.AstraAgentTaskEvent{}, &model.AstraAgentTraceEvent{}); err != nil {
		t.Fatal(err)
	}
	task := &model.AstraAgentTask{
		UserId: 1, Title: "goal test", Prompt: "修好并验证", Status: "running", WorkerId: "worker-1",
		GoalMode: true, Goal: "通过全部测试", AcceptanceCriteria: "go test 通过", GoalStatus: "pending",
	}
	if err := db.Create(task).Error; err != nil {
		t.Fatal(err)
	}
	return task
}

func TestAstraAgentVerifyGoalValidationAndPersist(t *testing.T) {
	task := setupAstraGoalTestDB(t)
	if _, passed, err := astraAgentVerifyGoalSubmission(task.Id, "worker-1", "not json"); err == nil || passed {
		t.Fatal("invalid JSON must fail")
	}
	if _, passed, err := astraAgentVerifyGoalSubmission(task.Id, "worker-1", `{"passed":true,"checks":[]}`); err == nil || passed {
		t.Fatal("empty checks must fail")
	}
	if _, passed, err := astraAgentVerifyGoalSubmission(task.Id, "worker-1", `{"passed":true,"checks":[{"criterion":"go test","passed":true,"evidence":" "}]}`); err == nil || passed {
		t.Fatal("empty evidence must fail")
	}
	// 一项失败时即使模型声称 passed=true，整体也必须是 failed。
	sub := `{"passed":true,"summary":"部分通过","checks":[{"criterion":"编译","passed":true,"evidence":"go build ok"},{"criterion":"go test","passed":false,"evidence":"1 failing"}]}`
	if _, passed, err := astraAgentVerifyGoalSubmission(task.Id, "worker-1", sub); err != nil || passed {
		t.Fatalf("mixed checks should be failed: passed=%v err=%v", passed, err)
	}
	var row model.AstraAgentTask
	if err := model.DB.First(&row, task.Id).Error; err != nil {
		t.Fatal(err)
	}
	if row.GoalStatus != "failed" || !strings.Contains(row.VerificationJson, `"passed":false`) {
		t.Fatalf("failed verification not persisted: %s %s", row.GoalStatus, row.VerificationJson)
	}
	// 全部通过，且提供证据后持久化为 passed。
	okSub := `{"passed":true,"summary":"全部通过","checks":[{"criterion":"编译","passed":true,"evidence":"go build ok"},{"criterion":"go test","passed":true,"evidence":"go test ./... ok"}]}`
	if _, passed, err := astraAgentVerifyGoalSubmission(task.Id, "worker-1", okSub); err != nil || !passed {
		t.Fatalf("all checks should pass: passed=%v err=%v", passed, err)
	}
	if err := model.DB.First(&row, task.Id).Error; err != nil {
		t.Fatal(err)
	}
	if row.GoalStatus != "passed" {
		t.Fatalf("goal_status = %q", row.GoalStatus)
	}
	var saved map[string]any
	if err := json.Unmarshal([]byte(row.VerificationJson), &saved); err != nil || saved["passed"] != true {
		t.Fatalf("verification json = %s (%v)", row.VerificationJson, err)
	}
	// 非持有该任务的 worker 无权写验收结果。
	if _, _, err := astraAgentVerifyGoalSubmission(task.Id, "other-worker", okSub); err == nil {
		t.Fatal("other worker must not update goal verification")
	}
}

func TestAstraAgentGoalInvalidatesVerificationOnMutation(t *testing.T) {
	for _, a := range []string{"write_file", "apply_patch", "run_python", "run_command", "browser_click", "run_workflow"} {
		if !astraAgentGoalInvalidatesVerification(a) {
			t.Fatalf("%s should invalidate verification", a)
		}
	}
	for _, a := range []string{"read_file", "list_files", "web_search", "verify_goal", "finish"} {
		if astraAgentGoalInvalidatesVerification(a) {
			t.Fatalf("%s should not invalidate verification", a)
		}
	}
	prompt := astraAgentGoalPrompt(&model.AstraAgentTask{GoalMode: true, Goal: "修复登录", AcceptanceCriteria: "测试通过"})
	if !strings.Contains(prompt, "verify_goal") || !strings.Contains(prompt, "验收标准") || !strings.Contains(prompt, "修复登录") {
		t.Fatalf("goal prompt missing requirements: %s", prompt)
	}
	if astraAgentGoalPrompt(&model.AstraAgentTask{GoalMode: false, Goal: "x"}) != "" {
		t.Fatal("non-goal task must not get goal prompt")
	}
}
