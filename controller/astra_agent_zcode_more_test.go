package controller

import (
	"fmt"
	"testing"
)

func TestAstraAgentZCodeRouterHelpers(t *testing.T) {
	if !astraAgentModelToolCapable("gpt-6.3-astra-OLG01") || !astraAgentModelToolCapable("claude-sonnet-4-5") || !astraAgentModelToolCapable("deepseek-v3") {
		t.Fatal("text/tool models should be capable")
	}
	for _, m := range []string{"gpt-image-1", "sora-2", "text-embedding-3-large", "whisper-1", "seedream-4", ""} {
		if astraAgentModelToolCapable(m) {
			t.Fatalf("model %q must not pass capability gate", m)
		}
	}
	cases := map[string]string{
		"gpt-6.3-astra-OLG01": "gpt-6.3-astra",
		"gpt-6.2-sol-BM":      "gpt-6.2-sol",
		"gpt-6-luna-TOG01":    "gpt-6-luna",
		"claude-sonnet-4-5":   "claude-sonnet-4-5",
		"deepseek-v3":         "deepseek-v3",
	}
	for in, want := range cases {
		if got := astraAgentModelFamily(in); got != want {
			t.Fatalf("family(%q) = %q, want %q", in, got, want)
		}
	}
	r := astraAgentParseRoute(`{"planner":"a","executor":"b","reason":"test"}`)
	if r == nil || r.Planner != "a" || r.Executor != "b" || r.Reason != "test" {
		t.Fatalf("parse route = %+v", r)
	}
	if astraAgentParseRoute(`{"planner":"a"}`) != nil || astraAgentParseRoute("bad") != nil {
		t.Fatal("invalid route must return nil")
	}
	if got := astraAgentRouteJSON(nil); got != "" {
		t.Fatalf("nil route json = %q", got)
	}
}

func TestAstraAgentZCodeBrowserSessionSanitize(t *testing.T) {
	cases := map[string]string{
		"":               "default",
		"tab 1!@#$":      "tab1",
		"my_tab-2":       "my_tab-2",
		"../../etc/pass": "etcpass",
		"中文":             "default",
	}
	for in, want := range cases {
		if got := astraAgentBrowserSanitizeSession(in); got != want {
			t.Fatalf("sanitize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAstraAgentExecutorQualityGate(t *testing.T) {
	if astraAgentModelExecutorQualityOK("gpt-6-luna-TOG01", 0.032, 0.6235) {
		t.Fatal("luna ultra-cheap model must be rejected as executor")
	}
	if astraAgentModelExecutorQualityOK("gpt-6.2-sol-BM", 0.06, 0.6235) {
		t.Fatal("executor below 12% of planner ratio must be rejected")
	}
	if !astraAgentModelExecutorQualityOK("gpt-6.3-astra-A6", 0.6235, 1.449) {
		t.Fatal("same-family astra A6 must be allowed")
	}
	if astraAgentModelExecutorQualityOK("gpt-6.5-mini", 0.2, 1.4) || astraAgentModelExecutorQualityOK("claude-haiku-x", 0.2, 1.4) {
		t.Fatal("small-tier models must be rejected")
	}
}

func TestAstraAgentFallbackCandidateRanking(t *testing.T) {
	ratios := map[string]float64{
		"gpt-6.3-astra-OLG01": 1.449,
		"gpt-6.3-astra-A6":    0.6235,
		"gpt-6.2-sol-BM":      0.175,
		"gpt-6.2-sol-A6":      0.059,
		"gpt-6-luna-TOG01":    0.032,
		"claude-sonnet-4-5":   1.4,
		"gpt-6.5-mini":        0.2,
		"gpt-6.3-astra-X9":    2.6,
	}
	models := []string{"gpt-6.3-astra-OLG01", "gpt-6.3-astra-A6", "gpt-6.2-sol-BM", "gpt-6-luna-TOG01", "claude-sonnet-4-5", "gpt-6.5-mini", "gpt-6.3-astra-X9"}
	got := astraAgentRankFallbackCandidates("gpt-6.3-astra-OLG01", "gpt-default", models, func(m string) (float64, bool) {
		r, ok := ratios[m]
		return r, ok
	})
	if len(got) < 2 || got[0] != "gpt-6.3-astra-A6" {
		t.Fatalf("same-family fallback must come first, got %v", got)
	}
	for _, bad := range []string{"gpt-6-luna-TOG01", "gpt-6.5-mini", "gpt-6.3-astra-X9", "gpt-6.3-astra-OLG01"} {
		for _, m := range got {
			if m == bad {
				t.Fatalf("bad/expensive/self candidate %q must not be included: %v", bad, got)
			}
		}
	}
	gotFree := astraAgentRankFallbackCandidates("gpt-6.2-sol-BM", "free", []string{"gpt-6.2-sol-BM", "gpt-6.2-sol-A6", "gpt-6-luna-TOG01"}, func(m string) (float64, bool) {
		r, ok := ratios[m]
		return r, ok
	})
	if len(gotFree) != 1 || gotFree[0] != "gpt-6.2-sol-A6" {
		t.Fatalf("free group fallback ranking got %v", gotFree)
	}
}

func TestAstraAgentModelFallbackAllowed(t *testing.T) {
	if !astraAgentModelFallbackAllowed(fmt.Errorf("模型调用失败（HTTP 502）：bad gateway")) {
		t.Fatal("upstream 502 should allow fallback")
	}
	if !astraAgentModelFallbackAllowed(fmt.Errorf("模型调用失败（HTTP 429）：rate limit")) {
		t.Fatal("upstream 429 should allow fallback")
	}
	for _, msg := range []string{"余额不足", "token quota is not enough", "已达到单任务金额上限 ¥5.00", "invalid token", "令牌已被禁用"} {
		if astraAgentModelFallbackAllowed(fmt.Errorf("%s", msg)) {
			t.Fatalf("billing/auth error %q must not trigger model fallback", msg)
		}
	}
}
