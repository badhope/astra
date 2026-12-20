package controller

import (
	"strings"
	"testing"
)

func TestXjAgentParseUserQuestion(t *testing.T) {
	q, err := xjAgentParseUserQuestion(`{"question":" 请确认部署环境 ","options":["测试","生产","测试",""]}`)
	if err != nil || q.Question != "请确认部署环境" {
		t.Fatalf("parse question failed: %+v err=%v", q, err)
	}
	if len(q.Options) != 2 || q.Options[0] != "测试" || q.Options[1] != "生产" {
		t.Fatalf("options dedupe failed: %+v", q.Options)
	}
	if _, err := xjAgentParseUserQuestion(`{"question":""}`); err == nil {
		t.Fatal("empty question must fail")
	}
	if _, err := xjAgentParseUserQuestion(`not json`); err == nil {
		t.Fatal("invalid json must fail")
	}
	if _, err := xjAgentParseUserQuestion(`{"question":"` + strings.Repeat("长", xjAgentQuestionMaxChars+1) + `"}`); err == nil {
		t.Fatal("oversized question must fail")
	}
}

func TestXjAgentPendingQuestionDTO(t *testing.T) {
	pa := &xjAgentPendingApproval{Kind: "question", Action: "ask_user_question", Question: "选择哪个方案？", Options: []string{"A", "B"}, Input: `{"question":"选择哪个方案？"}`}
	dto := xjAgentPendingApprovalDTO(pa)
	if dto["kind"] != "question" || dto["question"] != "选择哪个方案？" {
		t.Fatalf("question dto mismatch: %+v", dto)
	}
	if opts, ok := dto["options"].([]string); !ok || len(opts) != 2 {
		t.Fatalf("question options missing: %+v", dto)
	}
	pa2 := &xjAgentPendingApproval{Action: "write_file", Input: "{}"}
	if dto2 := xjAgentPendingApprovalDTO(pa2); dto2["kind"] != "approval" {
		t.Fatalf("approval kind mismatch: %+v", dto2)
	}
}

func TestXjAgentAppendSteerPrompt(t *testing.T) {
	got := xjAgentAppendSteerPrompt("原始任务\n\n", "改为只输出摘要")
	if !strings.Contains(got, xjAgentFollowupMarker+"改为只输出摘要") {
		t.Fatalf("steer prompt not appended: %q", got)
	}
	if got2 := xjAgentAppendSteerPrompt(got, "再补充一句"); len(xjAgentFollowupPrompts(got2)) != 2 {
		t.Fatalf("steer count mismatch: %q", got2)
	}
}
