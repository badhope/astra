package main

import "testing"

func TestTUILineStateEditing(t *testing.T) {
	var st tuiLineState
	st.insert("你好 world")
	if st.String() != "你好 world" || st.pos != 8 {
		t.Fatalf("insert failed: %q pos=%d", st.String(), st.pos)
	}
	st.move(-5)
	st.insert("Astra ")
	if st.String() != "你好 Astra world" {
		t.Fatalf("insert at cursor failed: %q", st.String())
	}
	st.backspace()
	if st.String() != "你好 Astraworld" {
		t.Fatalf("backspace failed: %q", st.String())
	}
	st.move(1)
	if !st.deleteAt() || st.String() != "你好 Astrawrld" {
		t.Fatalf("deleteAt unexpected: %q", st.String())
	}
	st.set("abc")
	st.pos = 0
	st.killAfter()
	if st.String() != "" || st.pos != 0 {
		t.Fatalf("killAfter failed: %q pos=%d", st.String(), st.pos)
	}
	st.set("alpha beta gamma")
	st.killBefore()
	if st.pos != 0 || st.String() != "" {
		t.Fatalf("killBefore failed: %q pos=%d", st.String(), st.pos)
	}
	st.set("alpha beta gamma")
	st.killWordBefore()
	if st.String() != "alpha beta " {
		t.Fatalf("killWordBefore failed: %q", st.String())
	}
	// 控制字符不进入输入缓冲区。
	st.set("")
	st.insert("a\x00b\nc")
	if st.String() != "abc" {
		t.Fatalf("control chars must be filtered: %q", st.String())
	}
}

func TestTUIWidthAndPrefix(t *testing.T) {
	if got := tuiDisplayWidth("中文a"); got != 5 {
		t.Fatalf("display width = %d, want 5", got)
	}
	if got := tuiDisplayWidth("astra"); got != 5 {
		t.Fatalf("display width = %d, want 5", got)
	}
	if got := tuiLongestCommonPrefix([]string{"/project", "/projects", "/probe"}); got != "/pro" {
		t.Fatalf("common prefix = %q", got)
	}
	if got := tuiLongestCommonPrefix([]string{"/diff"}); got != "/diff" {
		t.Fatalf("single prefix = %q", got)
	}
	if got := tuiLongestCommonPrefix(nil); got != "" {
		t.Fatalf("empty prefix = %q", got)
	}
}

func TestTUICompletionCommands(t *testing.T) {
	s := &tuiSession{}
	got := s.complete("/di")
	if len(got) != 1 || got[0] != "/diff" {
		t.Fatalf("unexpected /di completion: %v", got)
	}
	got = s.complete("/mode g")
	if len(got) != 1 || got[0] != "/mode guarded" {
		t.Fatalf("unexpected /mode completion: %v", got)
	}
	if got := s.complete("hello"); len(got) != 0 {
		t.Fatalf("plain text should not complete: %v", got)
	}
}
