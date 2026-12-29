package controller

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestAstraAgentHookBufferCapsOutput(t *testing.T) {
	b := newAstraAgentHookBuffer(8)
	n, err := b.Write([]byte("0123456789abcdef"))
	if err != nil || n != 16 {
		t.Fatalf("write n=%d err=%v", n, err)
	}
	if got := b.String(); got != "01234567" {
		t.Fatalf("capped output=%q", got)
	}
	// Additional writes report success but do not grow the buffer.
	if n, err := b.Write([]byte("more")); err != nil || n != 4 {
		t.Fatalf("second write n=%d err=%v", n, err)
	}
	if got := b.String(); got != "01234567" {
		t.Fatalf("buffer grew past limit: %q", got)
	}
}

func TestAstraAgentHookWaitDelayBoundsInheritedPipe(t *testing.T) {
	start := time.Now()
	_, msg := astraAgentRunHookList(context.Background(), 1, "PreToolUse", map[string]any{"tool": "x"},
		[]astraAgentHookConfig{{Event: "PreToolUse", Command: "sleep 5 & echo started", TimeoutMs: 1000}}, "admin", "")
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("hook waited for background child: %v", elapsed)
	}
	if !strings.Contains(msg, "started") {
		t.Fatalf("hook output missing: %q", msg)
	}
}
