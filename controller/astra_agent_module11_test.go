package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/badhope/astra/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func astraM11RequireSandboxIDs(t *testing.T) {
	t.Helper()
	if _, _, err := astraAgentSandboxIDs(); err != nil {
		t.Skipf("sandbox user unavailable: %v", err)
	}
}

func TestAstraAgentApplyPatchOperationsAndRollback(t *testing.T) {
	astraM11RequireSandboxIDs(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("line1\r\nline2\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	patch1 := `*** Begin Patch
*** Add File: src/hello.py
+print("hi")
+print("ok")
*** Update File: a.txt
@@
 line1
-line2
+LINE2
*** End Patch
`
	sum1, err := astraAgentApplyPatch(dir, patch1)
	if err != nil {
		t.Fatalf("patch1 failed: %v", err)
	}
	if len(sum1.Files) != 2 || sum1.Added < 3 || sum1.Deleted != 1 {
		t.Fatalf("unexpected summary1: %+v", sum1)
	}
	gotA, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
	if string(gotA) != "line1\r\nLINE2\r\n" {
		t.Fatalf("CRLF not preserved / update wrong: %q", gotA)
	}
	gotPy, _ := os.ReadFile(filepath.Join(dir, "src", "hello.py"))
	if string(gotPy) != "print(\"hi\")\nprint(\"ok\")\n" {
		t.Fatalf("added file wrong: %q", gotPy)
	}

	patch2 := `*** Begin Patch
*** Update File: src/hello.py
*** Move to: src/renamed.py
@@
 print("hi")
-print("ok")
+print("done")
*** Delete File: a.txt
*** End Patch
`
	sum2, err := astraAgentApplyPatch(dir, patch2)
	if err != nil {
		t.Fatalf("patch2 failed: %v", err)
	}
	if len(sum2.Files) != 2 {
		t.Fatalf("summary2=%+v", sum2)
	}
	if _, err := os.Lstat(filepath.Join(dir, "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("a.txt should be deleted")
	}
	if _, err := os.Lstat(filepath.Join(dir, "src", "hello.py")); !os.IsNotExist(err) {
		t.Fatalf("moved source should be removed")
	}
	gotRenamed, _ := os.ReadFile(filepath.Join(dir, "src", "renamed.py"))
	if string(gotRenamed) != "print(\"hi\")\nprint(\"done\")\n" {
		t.Fatalf("renamed content wrong: %q", gotRenamed)
	}

	// 事务回滚：b.txt 更新成功、c.txt 上下文不匹配 => b.txt 必须恢复原样。
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("keep\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "c.txt"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	badPatch := `*** Begin Patch
*** Update File: b.txt
@@
-keep
+changed
*** Update File: c.txt
@@
-y
+z
*** End Patch
`
	if _, err := astraAgentApplyPatch(dir, badPatch); err == nil {
		t.Fatal("mismatched patch should fail")
	}
	gotB, _ := os.ReadFile(filepath.Join(dir, "b.txt"))
	if string(gotB) != "keep\n" {
		t.Fatalf("rollback did not restore b.txt: %q", gotB)
	}

	// 路径穿越、缺少 End、空补丁必须拒绝。
	for _, p := range []string{
		"*** Begin Patch\n*** Add File: ../escape.txt\n+hi\n*** End Patch\n",
		"*** Begin Patch\n*** Add File: /tmp/abs.txt\n+hi\n*** End Patch\n",
		"*** Begin Patch\n*** Add File: ok.txt\n+hi\n",
		"*** Begin Patch\n*** End Patch\n",
	} {
		if _, err := astraAgentApplyPatch(dir, p); err == nil {
			t.Fatalf("dangerous/invalid patch accepted: %q", p)
		}
	}
}

func TestAstraAgentUpdatePlanTool(t *testing.T) {
	var got []astraAgentPlanItem
	env := astraAgentToolEnv{OnPlan: func(items []astraAgentPlanItem) { got = items }}
	out, err := astraAgentUpdatePlanTool(env, `{"explanation":"先检索","plan":[{"step":"检索资料","status":"in_progress"},{"step":"写报告","status":"pending"}]}`)
	if err != nil {
		t.Fatalf("update_plan failed: %v", err)
	}
	if len(got) != 2 || got[0].Status != "in_progress" || got[1].Step != "写报告" || !strings.Contains(out, "进行中 1") {
		t.Fatalf("plan not applied: got=%+v out=%q", got, out)
	}
	if _, err := astraAgentUpdatePlanTool(env, `{"plan":[{"step":"x","status":"bogus"}]}`); err == nil {
		t.Fatal("invalid status should fail")
	}
	if _, err := astraAgentUpdatePlanTool(astraAgentToolEnv{}, `{"plan":[{"step":"x","status":"pending"}]}`); err == nil {
		t.Fatal("nil OnPlan should fail")
	}
}

func TestAstraAgentTraceSummaryMetrics(t *testing.T) {
	task := &model.AstraAgentTask{StartedAt: 100, FinishedAt: 110, CostQuota: 68493}
	steps := []astraAgentStep{
		{Action: "web_search", PromptTokens: 1000, CompletionTokens: 100, CachedTokens: 800, DurationMs: 500, Output: "ok"},
		{Action: "apply_patch", PromptTokens: 500, CompletionTokens: 50, CachedTokens: 200, DurationMs: 300, Output: "工具执行出错：bad patch"},
	}
	sum := astraAgentTraceSummary(task, steps)
	if sum["model_calls"].(int) != 2 || sum["tool_calls"].(int) != 2 || sum["failed_tool_calls"].(int) != 1 {
		t.Fatalf("summary counters wrong: %+v", sum)
	}
	if sum["prompt_tokens"].(int) != 1500 || sum["completion_tokens"].(int) != 150 || sum["cached_tokens"].(int) != 1000 {
		t.Fatalf("summary tokens wrong: %+v", sum)
	}
	rate := sum["cache_hit_rate"].(float64)
	if rate < 0.66 || rate > 0.67 {
		t.Fatalf("cache_hit_rate=%v", rate)
	}
	if sum["duration_ms"].(int64) != 10000 || sum["tool_duration_ms"].(int64) != 800 {
		t.Fatalf("durations wrong: %+v", sum)
	}
	if sum["cost_cny"].(float64) < 0.99 {
		t.Fatalf("cost_cny=%v", sum["cost_cny"])
	}
	actions := sum["actions"].(map[string]gin.H)
	if actions["apply_patch"]["failed"].(int) != 1 || actions["web_search"]["calls"].(int) != 1 {
		t.Fatalf("actions wrong: %+v", actions)
	}
}

func TestAstraAgentArtifactsTraceAndResumeHTTP(t *testing.T) {
	requireSandboxPrivileges(t)
	gin.SetMode(gin.TestMode)
	tmp := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(tmp, "m11.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	defer func() { model.DB = oldDB }()
	if err := db.AutoMigrate(&model.AstraAgentTask{}, &model.AstraAgentTraceEvent{}, &model.AstraAgentTaskEvent{}); err != nil {
		t.Fatal(err)
	}
	taskId := 880000 + int(time.Now().UnixNano()%50000)
	wsName := "task-" + fmt.Sprintf("%d", taskId) + "-0123456789abcdef"
	task := &model.AstraAgentTask{
		Id: taskId, UserId: 77, Title: "模块11测试", Prompt: "test", Model: "m", Group: "free",
		PermissionMode: "build", Status: "failed", Error: "中断测试", MaxSteps: 4, CostQuota: 0, Workspace: wsName,
		StepsJson: `[{"index":1,"action":"write_file","input":"{}","output":"ok","duration_ms":200,"prompt_tokens":100,"completion_tokens":20,"cached_tokens":60,"at":101}]`,
		CreatedAt: 100, UpdatedAt: 110, StartedAt: 100, FinishedAt: 110,
	}
	if err := db.Create(task).Error; err != nil {
		t.Fatal(err)
	}
	artDir := filepath.Join(astraAgentArtifactRoot, fmt.Sprintf("%d", taskId))
	defer os.RemoveAll(artDir)
	wsDir := filepath.Join(astraAgentSandboxRoot, wsName)
	t.Cleanup(func() { _ = os.RemoveAll(wsDir) })
	if err := os.MkdirAll(wsDir, 0o700); err != nil {
		t.Fatal(err)
	}

	if _, err := astraAgentSaveArtifact(taskId, "report.md", []byte("hello\nworld\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := astraAgentSaveArtifact(taskId, "report.md", []byte("hello\nastra\nworld\n")); err != nil {
		t.Fatal(err)
	}
	params := gin.Params{{Key: "id", Value: fmt.Sprintf("%d", taskId)}, {Key: "name", Value: "report.md"}}
	withUser := func(fn func(*gin.Context)) func(*gin.Context) {
		return func(c *gin.Context) { c.Set("id", 77); fn(c) }
	}
	code, out := astraPerformJSON(t, http.MethodGet, "/versions", nil, withUser(AstraAgentArtifactVersions), params)
	if code != 200 || out["success"] != true {
		t.Fatalf("versions code=%d out=%v", code, out)
	}
	data, _ := out["data"].(map[string]any)
	versions, _ := data["versions"].([]any)
	if len(versions) != 2 {
		t.Fatalf("want current + 1 history, got %v", data["versions"])
	}
	first, _ := versions[0].(map[string]any)
	second, _ := versions[1].(map[string]any)
	if first["version"] != "current" || first["current"] != true || second["current"] != false {
		t.Fatalf("versions order wrong: %v", versions)
	}
	histVersion, _ := second["version"].(string)
	if histVersion == "" || histVersion == "current" {
		t.Fatalf("history version invalid: %v", second)
	}

	code, out = astraPerformJSON(t, http.MethodGet, "/diff", nil, withUser(AstraAgentArtifactDiff), params)
	if code != 200 || out["success"] != true {
		t.Fatalf("diff code=%d out=%v", code, out)
	}
	diffData, _ := out["data"].(map[string]any)
	diffText, _ := diffData["diff"].(string)
	if !strings.Contains(diffText, "+astra") || diffData["added"].(float64) != 1 || diffData["deleted"].(float64) != 0 {
		t.Fatalf("diff wrong: %v", diffData)
	}

	code, out = astraPerformJSON(t, http.MethodPost, "/restore", map[string]any{"version": histVersion}, withUser(AstraAgentArtifactRestore), params)
	if code != 200 || out["success"] != true {
		t.Fatalf("restore code=%d out=%v", code, out)
	}
	cur, _ := os.ReadFile(filepath.Join(artDir, "report.md"))
	if string(cur) != "hello\nworld\n" {
		t.Fatalf("restored content wrong: %q", cur)
	}
	code, out = astraPerformJSON(t, http.MethodGet, "/versions", nil, withUser(AstraAgentArtifactVersions), params)
	data, _ = out["data"].(map[string]any)
	versions, _ = data["versions"].([]any)
	if code != 200 || len(versions) != 3 {
		t.Fatalf("after restore want current + 2 history, got %v", data["versions"])
	}

	// Trace 接口
	astraTraceEvent(taskId, "model_call", map[string]any{"prompt_tokens": 100, "cached_tokens": 60}, 120)
	code, out = astraPerformJSON(t, http.MethodGet, "/trace", nil, withUser(AstraAgentTaskTrace), gin.Params{{Key: "id", Value: fmt.Sprintf("%d", taskId)}})
	if code != 200 || out["success"] != true {
		t.Fatalf("trace code=%d out=%v", code, out)
	}
	tdata, _ := out["data"].(map[string]any)
	if evs, _ := tdata["events"].([]any); len(evs) < 1 {
		t.Fatalf("trace events missing: %v", tdata)
	}
	if summary, _ := tdata["summary"].(map[string]any); summary["tool_calls"].(float64) != 1 || summary["prompt_tokens"].(float64) != 100 {
		t.Fatalf("trace summary wrong: %v", tdata["summary"])
	}

	// 断点续跑：任务为 failed 且有工作区 => 200 并重置为 queued；done 状态 => 409。
	code, out = astraPerformJSON(t, http.MethodPost, "/resume", map[string]any{"extra_steps": 5}, withUser(AstraAgentResumeTask), gin.Params{{Key: "id", Value: fmt.Sprintf("%d", taskId)}})
	if code != 200 || out["success"] != true {
		t.Fatalf("resume code=%d out=%v", code, out)
	}
	rdata, _ := out["data"].(map[string]any)
	if rdata["status"] != "queued" || rdata["can_resume"] != false {
		t.Fatalf("resume DTO wrong: %v", rdata)
	}
	var fresh model.AstraAgentTask
	if err := db.First(&fresh, taskId).Error; err != nil {
		t.Fatal(err)
	}
	if fresh.Status != "queued" || fresh.ResumeCount != 1 || fresh.MaxSteps != 6 || fresh.FinishedAt != 0 || fresh.TokenId != 0 || fresh.Workspace != wsName {
		t.Fatalf("resume DB state wrong: status=%s resume=%d max=%d finished=%d token=%d ws=%q", fresh.Status, fresh.ResumeCount, fresh.MaxSteps, fresh.FinishedAt, fresh.TokenId, fresh.Workspace)
	}

	// 再次续跑（当前 queued）应 409。
	code, _ = astraPerformJSON(t, http.MethodPost, "/resume", map[string]any{}, withUser(AstraAgentResumeTask), gin.Params{{Key: "id", Value: fmt.Sprintf("%d", taskId)}})
	if code != http.StatusConflict {
		t.Fatalf("resume queued should be 409, got %d", code)
	}

	// 没有工作区时 failed/stopped 也不能续跑。
	_ = os.RemoveAll(wsDir)
	_ = db.Model(&model.AstraAgentTask{}).Where("id = ?", taskId).Updates(map[string]any{"status": "stopped", "workspace": wsName}).Error
	code, _ = astraPerformJSON(t, http.MethodPost, "/resume", map[string]any{}, withUser(AstraAgentResumeTask), gin.Params{{Key: "id", Value: fmt.Sprintf("%d", taskId)}})
	if code != http.StatusConflict {
		t.Fatalf("resume without workspace should be 409, got %d", code)
	}

	// JSON 序列化检查（保证 plan 字段结构可被前端消费）
	var plan []astraAgentPlanItem
	if err := json.Unmarshal([]byte(`[{"step":"a","status":"completed"}]`), &plan); err != nil || len(plan) != 1 {
		t.Fatalf("plan json: %v %v", plan, err)
	}
}

func TestAstraAgentResumeCapsFreeStepsAndCountsDailyQuota(t *testing.T) {
	requireSandboxPrivileges(t)
	gin.SetMode(gin.TestMode)
	tmp := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(tmp, "m11_resume.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB
	model.DB = db
	defer func() { model.DB = oldDB }()
	if err := db.AutoMigrate(&model.AstraAgentTask{}, &model.AstraAgentTraceEvent{}, &model.AstraAgentTaskEvent{}); err != nil {
		t.Fatal(err)
	}
	taskId := 890000 + int(time.Now().UnixNano()%50000)
	wsName := "task-" + fmt.Sprintf("%d", taskId) + "-fedcba9876543210"
	wsDir := filepath.Join(astraAgentSandboxRoot, wsName)
	t.Cleanup(func() { _ = os.RemoveAll(wsDir) })
	if err := os.MkdirAll(wsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	steps18 := "[" + strings.Repeat("{}", 1) + strings.Repeat(",{}", 17) + "]"
	task := &model.AstraAgentTask{
		Id: taskId, UserId: 78, Title: "续跑步数测试", Prompt: "test", Model: "free-m", Group: "free",
		PermissionMode: "build", Status: "failed", MaxSteps: 18, Workspace: wsName,
		StepsJson: steps18, CreatedAt: 100, UpdatedAt: 110, FinishedAt: 110,
	}
	if err := db.Create(task).Error; err != nil {
		t.Fatal(err)
	}
	withUser := func(fn func(*gin.Context)) func(*gin.Context) {
		return func(c *gin.Context) { c.Set("id", 78); fn(c) }
	}
	params := gin.Params{{Key: "id", Value: fmt.Sprintf("%d", taskId)}}
	// 免费任务续跑最多只能到 20 步，不能通过 resume 扩到 60 步。
	code, out := astraPerformJSON(t, http.MethodPost, "/resume", map[string]any{"extra_steps": 30}, withUser(AstraAgentResumeTask), params)
	if code != 200 || out["success"] != true {
		t.Fatalf("free resume code=%d out=%v", code, out)
	}
	var fresh model.AstraAgentTask
	if err := db.First(&fresh, taskId).Error; err != nil {
		t.Fatal(err)
	}
	if fresh.MaxSteps != 20 || fresh.ResumeCount != 1 {
		t.Fatalf("free resume should cap max_steps at 20, got max=%d resume=%d", fresh.MaxSteps, fresh.ResumeCount)
	}

	// 已经到 20 步后不能继续续跑。
	steps20 := "[" + strings.Repeat("{}", 1) + strings.Repeat(",{}", 19) + "]"
	_ = db.Model(&model.AstraAgentTask{}).Where("id = ?", taskId).Updates(map[string]any{"status": "failed", "steps_json": steps20, "max_steps": 20}).Error
	code, _ = astraPerformJSON(t, http.MethodPost, "/resume", map[string]any{"extra_steps": 10}, withUser(AstraAgentResumeTask), params)
	if code != http.StatusConflict {
		t.Fatalf("resume at cap should be 409, got %d", code)
	}

	// 续跑也计入当日配额。
	_ = db.Model(&model.AstraAgentTask{}).Where("id = ?", taskId).Updates(map[string]any{"status": "failed", "steps_json": steps18, "max_steps": 18}).Error
	t.Setenv("ASTRA_AGENT_FREE_DAILY_TASKS", "1")
	code, out = astraPerformJSON(t, http.MethodPost, "/resume", map[string]any{"extra_steps": 5}, withUser(AstraAgentResumeTask), params)
	if code != http.StatusTooManyRequests {
		t.Fatalf("resume over daily quota should be 429, got code=%d out=%v", code, out)
	}
}
