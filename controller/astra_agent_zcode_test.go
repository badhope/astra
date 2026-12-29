package controller

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAstraAgentZCodeRetryClassification(t *testing.T) {
	for _, st := range []int{http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout, http.StatusRequestTimeout} {
		if !astraAgentRetryableStatus(st, "busy") {
			t.Fatalf("status %d should be retryable", st)
		}
	}
	for _, st := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusBadRequest, http.StatusPaymentRequired} {
		if astraAgentRetryableStatus(st, "bad request") {
			t.Fatalf("status %d should not be retryable", st)
		}
	}
	if !astraAgentRetryableError(errors.New("Post upstream: i/o timeout")) {
		t.Fatalf("timeout error should be retryable")
	}
	if astraAgentRetryableError(context.Canceled) {
		t.Fatalf("canceled error should not be retryable")
	}
}

func TestAstraAgentZCodeLoopGuard(t *testing.T) {
	g := &astraAgentLoopGuard{}
	for i := 1; i <= 2; i++ {
		if n, stop, _ := g.Observe("read_file", `{"path":"a.txt"}`, "same output", false); n != "" || stop {
			t.Fatalf("unexpected loop action at repeat %d: nudge=%q stop=%v", i, n, stop)
		}
	}
	n, stop, _ := g.Observe("read_file", `{"path":"a.txt"}`, "same output", false)
	if n == "" || stop {
		t.Fatalf("third repeated call should nudge, got nudge=%q stop=%v", n, stop)
	}
	_, stop, reason := g.Observe("read_file", `{"path":"a.txt"}`, "same output", false)
	if stop {
		t.Fatalf("fourth repeated call should not stop yet: %s", reason)
	}
	_, stop, reason = g.Observe("read_file", `{"path":"a.txt"}`, "same output", false)
	if !stop || reason == "" {
		t.Fatalf("fifth repeated call should stop")
	}
	// 不同输入应重置计数
	g2 := &astraAgentLoopGuard{}
	g2.Observe("read_file", "a", "out-a", false)
	g2.Observe("read_file", "b", "out-b", false)
	if _, stop, _ := g2.Observe("read_file", "c", "out-c", false); stop {
		t.Fatalf("different inputs must not stop")
	}
	// 连续工具错误触发重新规划提示
	g3 := &astraAgentLoopGuard{}
	g3.Observe("run_command", "1", "err1", true)
	g3.Observe("run_command", "2", "err2", true)
	if n, _, _ := g3.Observe("run_command", "3", "err3", true); !strings.Contains(n, "重新规划") {
		t.Fatalf("three consecutive errors should nudge replan, got %q", n)
	}
}

func TestAstraAgentZCodeBgTail(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.log")
	if err := os.WriteFile(p, []byte("0123456789abcdef"), 0o600); err != nil {
		t.Fatal(err)
	}
	tail := astraAgentBgTail(p, 6)
	if !strings.HasSuffix(tail, "abcdef") || len([]rune(tail)) > 8 {
		t.Fatalf("unexpected tail: %q", tail)
	}
	if got := astraAgentShellQuote("a'b"); got != "'a'\\''b'" {
		t.Fatalf("unexpected shell quote: %q", got)
	}
}

func TestAstraAgentZCodeBackgroundLifecycle(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("需要 root 运行 systemd 沙箱")
	}
	if _, err := exec.LookPath("systemd-run"); err != nil {
		t.Skip("没有 systemd-run")
	}
	work := filepath.Join(astraAgentSandboxRoot, fmt.Sprintf("zcode-bg-test-%d", time.Now().UnixNano()))
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Skipf("无法创建工作区: %v", err)
	}
	defer os.RemoveAll(work)
	defer astraAgentStopAllBgForTask(998877, work)
	ctx := context.Background()
	out, _, err := astraAgentRunCommand(ctx, 998877, work, 1, `{"command":"echo hello-bg; sleep 1; echo done-bg","background":true,"timeout_sec":30}`)
	if err != nil {
		t.Fatalf("start background failed: %v", err)
	}
	if !strings.Contains(out, "[后台任务已启动] bg_id=") {
		t.Fatalf("unexpected start output: %s", out)
	}
	bgID := ""
	if _, err := fmt.Sscanf(out, "[后台任务已启动] bg_id=%s", &bgID); err != nil {
		t.Fatalf("parse bg_id failed: %s", out)
	}
	bgID = strings.TrimSuffix(strings.Split(bgID, " ")[0], ",")
	deadline := time.Now().Add(15 * time.Second)
	var last string
	for time.Now().Before(deadline) {
		last, _, err = astraAgentTaskOutput(ctx, 998877, work, 2, fmt.Sprintf(`{"bg_id":"%s","max_chars":4000}`, bgID))
		if err != nil {
			t.Fatalf("task_output failed: %v", err)
		}
		if strings.Contains(last, "hello-bg") && strings.Contains(last, "done-bg") && !strings.Contains(last, "状态=active") {
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	if !strings.Contains(last, "done-bg") {
		t.Fatalf("background command did not finish with expected output: %s", last)
	}
	stopOut, err := astraAgentTaskStop(998877, work, `{"bg_id":"`+bgID+`"}`)
	if err != nil {
		t.Fatalf("task_stop failed: %v", err)
	}
	if !strings.Contains(stopOut, "已停止") {
		t.Fatalf("unexpected stop output: %s", stopOut)
	}
}
