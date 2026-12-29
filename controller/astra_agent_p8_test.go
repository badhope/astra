package controller

import (
	"strings"
	"testing"
	"time"
)

func TestAstraAgentCronParseAndNext(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	base := time.Date(2026, 12, 19, 10, 30, 45, 0, loc)
	next, err := astraAgentCronNext("*/15 * * * *", base)
	if err != nil {
		t.Fatalf("parse */15: %v", err)
	}
	want := time.Date(2026, 12, 19, 10, 45, 0, 0, loc)
	if !next.Equal(want) {
		t.Fatalf("*/15 next = %v, want %v", next, want)
	}
	next, err = astraAgentCronNext("0 9 * * 1-5", time.Date(2026, 12, 19, 10, 0, 0, 0, loc)) // Saturday
	if err != nil {
		t.Fatalf("parse weekday: %v", err)
	}
	want = time.Date(2026, 12, 21, 9, 0, 0, 0, loc) // Monday
	if !next.Equal(want) {
		t.Fatalf("weekday next = %v, want %v", next, want)
	}
	next, err = astraAgentCronNext("@daily", base)
	if err != nil {
		t.Fatalf("parse @daily: %v", err)
	}
	want = time.Date(2026, 12, 20, 0, 0, 0, 0, loc)
	if !next.Equal(want) {
		t.Fatalf("@daily next = %v, want %v", next, want)
	}
	next, err = astraAgentCronNext("30 8 1 * *", time.Date(2026, 12, 19, 10, 0, 0, 0, loc))
	if err != nil {
		t.Fatalf("parse monthly: %v", err)
	}
	want = time.Date(2027, 1, 1, 8, 30, 0, 0, loc)
	if !next.Equal(want) {
		t.Fatalf("monthly next = %v, want %v", next, want)
	}
	next, err = astraAgentCronNext("0 0 * * 7", time.Date(2026, 12, 19, 10, 0, 0, 0, loc)) // Sunday
	if err != nil {
		t.Fatalf("parse dow7: %v", err)
	}
	want = time.Date(2026, 12, 20, 0, 0, 0, 0, loc)
	if !next.Equal(want) {
		t.Fatalf("dow7 next = %v, want %v", next, want)
	}
	if _, err := astraAgentCronNext("61 * * * *", base); err == nil {
		t.Fatalf("expected error for minute 61")
	}
	if _, err := astraAgentCronNext("* * *", base); err == nil {
		t.Fatalf("expected error for 3 fields")
	}
	if _, err := astraAgentCronNext("0 0 * *", base); err == nil {
		t.Fatalf("expected error for 4 fields")
	}
}

func TestAstraAgentCronDowNormalization(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	// 2026-12-18 是周五。
	friday := time.Date(2026, 12, 18, 10, 0, 0, 0, loc)
	next, err := astraAgentCronNext("0 0 * * 5-7", friday)
	if err != nil {
		t.Fatalf("parse fri-sun range: %v", err)
	}
	if want := time.Date(2026, 12, 19, 0, 0, 0, 0, loc); !next.Equal(want) {
		t.Fatalf("fri-sun next = %v, want %v", next, want)
	}
	next, err = astraAgentCronNext("0 0 * * 1-7/2", friday)
	if err != nil {
		t.Fatalf("parse stepped range with 7: %v", err)
	}
	if want := time.Date(2026, 12, 20, 0, 0, 0, 0, loc); !next.Equal(want) {
		t.Fatalf("1-7/2 next = %v, want %v (Sunday)", next, want)
	}
	next, err = astraAgentCronNext("0 9 * * FRI-SUN", friday)
	if err != nil {
		t.Fatalf("parse named wrap range: %v", err)
	}
	if want := time.Date(2026, 12, 19, 9, 0, 0, 0, loc); !next.Equal(want) {
		t.Fatalf("FRI-SUN next = %v, want %v", next, want)
	}
	if _, err := astraAgentCronNext("0 0 * * 8", friday); err == nil {
		t.Fatalf("expected error for weekday 8")
	}
}

func TestAstraAgentCITokenHelpers(t *testing.T) {
	token := astraAgentCITokenPlain()
	if !strings.HasPrefix(token, "astraci_") || len(token) != len("astraci_")+48 {
		t.Fatalf("token format invalid: %q", token)
	}
	if !astraAgentIsCIToken(token) || astraAgentIsCIToken("sk-not-ci") {
		t.Fatalf("CI token prefix detection is wrong")
	}
	if astraAgentCITokenHash(token) == astraAgentCITokenHash(token+"x") {
		t.Fatalf("hash should differ")
	}
	if astraAgentCITokenDisplayPrefix(token) != token[:12] {
		t.Fatalf("prefix mismatch")
	}
}

func TestAstraAgentNormalizeGoalFields(t *testing.T) {
	on, goal, accept, err := astraAgentNormalizeGoalFields(false, " ", "", "修复登录")
	if err != nil || on || goal != "" || accept != "" {
		t.Fatalf("empty goal fields should stay off: on=%v goal=%q accept=%q err=%v", on, goal, accept, err)
	}
	on, goal, accept, err = astraAgentNormalizeGoalFields(true, "", "", "修复登录")
	if err != nil || !on || goal != "修复登录" || accept != "" {
		t.Fatalf("explicit goal_mode should default goal to prompt: on=%v goal=%q accept=%q err=%v", on, goal, accept, err)
	}
	on, goal, accept, err = astraAgentNormalizeGoalFields(false, "接口返回 200", "测试通过", "修复登录")
	if err != nil || !on || goal != "接口返回 200" || accept != "测试通过" {
		t.Fatalf("goal fields should enable goal mode: on=%v goal=%q accept=%q err=%v", on, goal, accept, err)
	}
	if _, _, _, err := astraAgentNormalizeGoalFields(false, strings.Repeat("目", 4001), "", "修复登录"); err == nil {
		t.Fatal("oversized goal should be rejected")
	}
}
