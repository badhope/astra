package controller

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/model"
)

func TestXjAgentP7GitSignature(t *testing.T) {
	secret := "whsec_test_123"
	body := []byte(`{"zen":"keep it logically awesome"}`)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	req, _ := http.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set("X-Hub-Signature-256", sig)
	if !xjAgentGitVerifySignature("github", secret, req, body) {
		t.Fatal("github valid signature rejected")
	}
	if xjAgentGitVerifySignature("github", secret, req, []byte(`{}`)) {
		t.Fatal("github tampered body accepted")
	}

	for _, tc := range []struct{ provider, header string }{
		{"gitlab", "X-Gitlab-Token"},
		{"gitee", "X-Gitee-Token"},
		{"gitcode", "X-Gitcode-Token"},
	} {
		r, _ := http.NewRequest(http.MethodPost, "/", nil)
		r.Header.Set(tc.header, secret)
		if !xjAgentGitVerifySignature(tc.provider, secret, r, body) {
			t.Fatalf("%s valid token rejected", tc.provider)
		}
		if xjAgentGitVerifySignature(tc.provider, secret, r, body[:0]) && tc.provider == "github" {
			t.Fatalf("%s empty body accepted", tc.provider)
		}
	}
}

func TestXjAgentP7GitParseAndTrigger(t *testing.T) {
	hGithubComment := http.Header{"X-Github-Event": []string{"issue_comment"}}
	payload := []byte(`{
		"action":"created",
		"issue":{"number":7,"title":"登录接口报错","body":"复现步骤...","html_url":"https://github.com/acme/demo/issues/7"},
		"comment":{"body":"@xingji 请帮忙修复这个问题","user":{"login":"alice"}},
		"repository":{"full_name":"acme/demo"},
		"sender":{"login":"alice"}
	}`)
	ev, err := xjAgentGitParsePayload("github", hGithubComment, payload)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Kind != "comment" || ev.Number != 7 || ev.IsPR || ev.Repo != "acme/demo" || ev.Actor != "alice" || !strings.Contains(ev.Comment, "@xingji") {
		t.Fatalf("unexpected parsed event: %+v", ev)
	}
	if ok, reason := xjAgentGitTriggerDecision(ev, "xj-agent", "@xingji"); !ok {
		t.Fatalf("comment mention should trigger: %s", reason)
	}
	if ok, _ := xjAgentGitTriggerDecision(ev, "xj-agent", "@someoneelse"); ok {
		t.Fatal("unmatched mention should not trigger")
	}

	hIssue := http.Header{"X-Github-Event": []string{"issues"}}
	issuePayload := []byte(`{
		"action":"labeled",
		"issue":{"number":12,"title":"需要重构","body":"","labels":[{"name":"xj-agent"}],"html_url":"https://github.com/acme/demo/issues/12"},
		"label":{"name":"xj-agent"},
		"repository":{"full_name":"acme/demo"},
		"sender":{"login":"bob"}
	}`)
	ev2, err := xjAgentGitParsePayload("github", hIssue, issuePayload)
	if err != nil {
		t.Fatal(err)
	}
	if ev2.Kind != "issue" || ev2.Number != 12 || ev2.Action != "labeled" {
		t.Fatalf("unexpected issue event: %+v", ev2)
	}
	if ok, reason := xjAgentGitTriggerDecision(ev2, "xj-agent", "@xingji"); !ok {
		t.Fatalf("label should trigger: %s", reason)
	}

	hPR := http.Header{"X-Github-Event": []string{"pull_request"}}
	prPayload := []byte(`{
		"action":"labeled",
		"pull_request":{"number":33,"title":"修复缓存","body":"改了缓存逻辑","labels":[{"name":"xj-agent"}],"html_url":"https://github.com/acme/demo/pull/33"},
		"label":{"name":"xj-agent"},
		"repository":{"full_name":"acme/demo"},
		"sender":{"login":"carol"}
	}`)
	ev3, err := xjAgentGitParsePayload("github", hPR, prPayload)
	if err != nil {
		t.Fatal(err)
	}
	if ev3.Kind != "pr" || !ev3.IsPR || ev3.Number != 33 {
		t.Fatalf("unexpected pr event: %+v", ev3)
	}
	if ok, reason := xjAgentGitTriggerDecision(ev3, "xj-agent", "@xingji"); !ok {
		t.Fatalf("pr label should trigger: %s", reason)
	}

	hGitlab := http.Header{"X-Gitlab-Event": []string{"Note Hook"}}
	glPayload := []byte(`{
		"object_kind":"note",
		"user":{"username":"dave"},
		"project":{"path_with_namespace":"team/sub/demo"},
		"object_attributes":{"note":"@xingji 看一下这个 MR","noteable_type":"MergeRequest","action":"create"},
		"merge_request":{"iid":5,"title":"优化队列","description":"说明","labels":[]}
	}`)
	ev4, err := xjAgentGitParsePayload("gitlab", hGitlab, glPayload)
	if err != nil {
		t.Fatal(err)
	}
	if ev4.Kind != "comment" || !ev4.IsPR || ev4.Number != 5 || ev4.Repo != "team/sub/demo" || ev4.Actor != "dave" {
		t.Fatalf("unexpected gitlab event: %+v", ev4)
	}
	if ok, reason := xjAgentGitTriggerDecision(ev4, "xj-agent", "@xingji"); !ok {
		t.Fatalf("gitlab note mention should trigger: %s", reason)
	}

	// 普通 push / note 不应触发。
	push := http.Header{"X-Github-Event": []string{"push"}}
	ev5, _ := xjAgentGitParsePayload("github", push, []byte(`{"repository":{"full_name":"acme/demo"},"ref":"refs/heads/main"}`))
	if ok, _ := xjAgentGitTriggerDecision(ev5, "xj-agent", "@xingji"); ok {
		t.Fatal("push event should not trigger")
	}
}

func TestXjAgentP7PromptAndTools(t *testing.T) {
	h := &model.XjAgentGitHook{Repo: "acme/demo", Provider: "github", Instructions: strings.Repeat("必须运行测试。", 50)}
	ev := &xjAgentGitParsedEvent{Kind: "comment", IsPR: true, Number: 7, Title: "登录接口报错", Body: strings.Repeat("复现步骤", 500), Comment: "@xingji 请修复", Actor: "alice"}
	p := xjAgentGitBuildPrompt(h, ev)
	if !strings.Contains(p, "acme/demo") || !strings.Contains(p, "#7") || !strings.Contains(p, "@xingji") {
		t.Fatalf("prompt missing key facts: %s", p[:min(len(p), 400)])
	}
	if n := len([]rune(p)); n > 4100 {
		t.Fatalf("prompt too long: %d runes", n)
	}
	if got := xjAgentNormalizeGitRepo("https://github.com/acme/demo.git"); got != "acme/demo" {
		t.Fatalf("normalize repo = %q", got)
	}
	if got := xjAgentNormalizeGitRepo("github.com/acme/demo/issues/1"); got != "acme/demo" {
		t.Fatalf("normalize repo url = %q", got)
	}
	events, ok := xjAgentNormalizeWebhookEvents("task.done, task.failed,bad")
	if ok || events != "" {
		t.Fatalf("invalid event accepted: %q", events)
	}
	events, ok = xjAgentNormalizeWebhookEvents("task.done,task.done, task.stopped")
	if !ok || events != "task.done,task.stopped" {
		t.Fatalf("normalize events = %q ok=%v", events, ok)
	}
}
