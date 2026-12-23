package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func withTestPricing(t *testing.T, body string, status int) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if status > 0 {
			w.WriteHeader(status)
		}
		if body != "" {
			_, _ = fmt.Fprint(w, body)
		}
	}))
	oldBase := xjAgentHTTPBaseOverride
	xjAgentHTTPBaseOverride = srv.URL
	xjAgentPricingMu.Lock()
	oldCache := xjAgentPricingCache
	oldCached := xjAgentPricingCached
	xjAgentPricingCache = nil
	xjAgentPricingCached = time.Time{}
	xjAgentPricingMu.Unlock()
	t.Cleanup(func() {
		srv.Close()
		xjAgentHTTPBaseOverride = oldBase
		xjAgentPricingMu.Lock()
		xjAgentPricingCache = oldCache
		xjAgentPricingCached = oldCached
		xjAgentPricingMu.Unlock()
	})
}

func TestXjAgentFreeDefaults(t *testing.T) {
	total := xjAgentTotalConcurrencyLimit()
	if got := xjAgentFreeConcurrencyLimit(); got < 1 || got > total {
		t.Fatalf("free concurrency = %d, want 1..%d", got, total)
	}
	if got := xjAgentPaidConcurrencyLimit(); got < 1 || got > total {
		t.Fatalf("paid concurrency = %d, want 1..%d", got, total)
	}
	if xjAgentFreeMaxSteps != 20 {
		t.Fatalf("free max steps = %d, want 20", xjAgentFreeMaxSteps)
	}
	withTestPricing(t, `{"data":[{"model_name":"any","model_ratio":0,"completion_ratio":1,"quota_type":0,"enable_groups":["free"]}],"group_ratio":{"free":0,"universal-default":0.145}}`, http.StatusOK)
	est, err := xjAgentEstimateInfo("帮我分析一下这份数据", "any", "free")
	if err != nil {
		t.Fatal(err)
	}
	if !est.Free || est.MaxSteps != 20 {
		t.Fatalf("free estimate = %+v, want free max_steps 20", est)
	}
}

func TestXjAgentEstimateEnforcesGroupModelBoundary(t *testing.T) {
	withTestPricing(t, `{"data":[{"model_name":"free-ok","model_ratio":0,"completion_ratio":1,"quota_type":0,"enable_groups":["free"]},{"model_name":"paid-only","model_ratio":2,"completion_ratio":1,"quota_type":0,"enable_groups":["universal-default"]}],"group_ratio":{"free":0,"universal-default":0.145}}`, http.StatusOK)

	if _, err := xjAgentEstimateInfo("写一个脚本", "paid-only", "free"); err == nil || !strings.Contains(err.Error(), "分组") {
		t.Fatalf("paid model in free group must be rejected, err=%v", err)
	}
	if _, err := xjAgentEstimateInfo("写一个脚本", "missing-model", "free"); err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("missing model must be rejected, err=%v", err)
	}
	if _, err := xjAgentEstimateInfo("写一个脚本", "free-ok", "universal-default"); err == nil || !strings.Contains(err.Error(), "分组") {
		t.Fatalf("free-only model in paid group must be rejected, err=%v", err)
	}
	paid, err := xjAgentEstimateInfo("写一个脚本", "paid-only", "universal-default")
	if err != nil || paid.Free || paid.EstCostCNY <= 0 {
		t.Fatalf("paid model estimate wrong: est=%+v err=%v", paid, err)
	}
}

func TestXjAgentEstimateFailsClosedWhenPricingUnavailable(t *testing.T) {
	withTestPricing(t, "", http.StatusBadGateway)
	if _, err := xjAgentEstimateInfo("写一个脚本", "any", "free"); err == nil {
		t.Fatal("free estimate must fail closed when pricing service is unavailable")
	}
	if _, err := xjAgentEstimateInfo("写一个脚本", "any", "universal-default"); err == nil {
		t.Fatal("paid estimate must fail closed when pricing service is unavailable")
	}
}

func TestXjAgentFinishGuardRequiresWorkForFileTasks(t *testing.T) {
	filePrompt := "请在工作区创建 `fix.py`，包含修正后的 second_largest；再创建 `test_fix.py`，并运行 `python3 test_fix.py`，全部通过后贴出输出。"
	if !xjAgentPromptNeedsWorkspaceWork(filePrompt) {
		t.Fatal("file task prompt should require workspace work")
	}
	chatPrompt := "请帮我写一个 Python 函数并解释思路"
	if xjAgentPromptNeedsWorkspaceWork(chatPrompt) {
		t.Fatal("plain code explanation should not require workspace work")
	}

	readOnlySteps := []xjAgentStep{
		{Action: "update_plan", Output: "计划已更新"},
		{Action: "list_files", Output: "fix.py"},
		{Action: "read_file", Output: "1\tdef second_largest(): pass"},
	}
	if !xjAgentFinishBlockedForMissingWork(filePrompt, xjAgentModeBuild, readOnlySteps, nil) {
		t.Fatal("finish after only read/meta steps should be blocked")
	}
	// 只读模式没有写文件/执行权限，不能要求它调用写工具。
	if xjAgentFinishBlockedForMissingWork(filePrompt, xjAgentModePlan, readOnlySteps, nil) {
		t.Fatal("plan mode should not be blocked by workspace work guard")
	}

	writeSteps := append(readOnlySteps, xjAgentStep{Action: "write_file", Output: "已写入 fix.py"})
	if xjAgentFinishBlockedForMissingWork(filePrompt, xjAgentModeBuild, writeSteps, nil) {
		t.Fatal("finish after successful write_file should be allowed")
	}

	failedWriteSteps := append(readOnlySteps, xjAgentStep{Action: "write_file", Output: "工具执行出错：permission denied"})
	if !xjAgentFinishBlockedForMissingWork(filePrompt, xjAgentModeBuild, failedWriteSteps, nil) {
		t.Fatal("failed write_file should not satisfy the guard")
	}
	if xjAgentFinishBlockedForMissingWork(filePrompt, xjAgentModeBuild, readOnlySteps, []xjAgentArtifact{{Name: "fix.py"}}) {
		t.Fatal("existing artifacts should satisfy the guard")
	}
}

func TestXjAgentFreeModelBreaker(t *testing.T) {
	xjAgentFreeHealthMu.Lock()
	xjAgentFreeHealth = map[string]*xjAgentFreeHealthState{}
	xjAgentFreeHealthMu.Unlock()
	defer func() {
		xjAgentFreeHealthMu.Lock()
		xjAgentFreeHealth = map[string]*xjAgentFreeHealthState{}
		xjAgentFreeHealthMu.Unlock()
	}()

	const m = "gpt-6.2-astra-CH"
	if _, blocked := xjAgentFreeModelBlocked(m); blocked {
		t.Fatal("model should not be blocked initially")
	}
	// 配额耗尽类 403 立即熔断，并且不影响其它模型或付费分组。
	xjAgentNoteFreeModelFailure(m, "free", `模型调用失败（HTTP 403）：{"error":{"message":"7天免费点数不足以支持本次请求，请等待当前额度窗口结束"}}`)
	msg, blocked := xjAgentFreeModelBlocked(m)
	if !blocked {
		t.Fatal("quota exhausted 403 should trip breaker immediately")
	}
	if !strings.Contains(msg, "上游免费点数或额度不足") {
		t.Fatalf("blocked message = %q, want readable reason", msg)
	}
	if _, blocked := xjAgentFreeModelBlocked("deepseek-v4.1-flash-CH"); blocked {
		t.Fatal("other models must not be affected")
	}

	// 一次成功清除熔断状态。
	xjAgentNoteFreeModelSuccess(m, "free")
	if _, blocked := xjAgentFreeModelBlocked(m); blocked {
		t.Fatal("success should clear breaker")
	}

	// 瞬时错误累计两次才熔断；付费分组完全忽略。
	xjAgentNoteFreeModelFailure("transient-model", "free", "模型调用失败（HTTP 503）：上游无可用通道")
	if _, blocked := xjAgentFreeModelBlocked("transient-model"); blocked {
		t.Fatal("single transient error should not trip breaker")
	}
	xjAgentNoteFreeModelFailure("transient-model", "free", "模型调用失败（HTTP 503）：上游无可用通道")
	if _, blocked := xjAgentFreeModelBlocked("transient-model"); !blocked {
		t.Fatal("two consecutive transient errors should trip breaker")
	}
	xjAgentNoteFreeModelFailure("paid-model", "default", "模型调用失败（HTTP 403）：quota exceeded")
	if _, blocked := xjAgentFreeModelBlocked("paid-model"); blocked {
		t.Fatal("paid group must not use free breaker")
	}
}
