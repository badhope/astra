package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/badhope/astra/model"
)

func TestAstraAgentP16AlertEnvDefaults(t *testing.T) {
	t.Setenv("ASTRA_AGENT_ALERT_COOLDOWN_SECONDS", "")
	t.Setenv("ASTRA_AGENT_ALERT_EVAL_SECONDS", "")
	if got := astraAgentAlertCooldownSeconds(); got != 1800 {
		t.Fatalf("cooldown default = %d, want 1800", got)
	}
	if got := astraAgentAlertEvalSeconds(); got != 30 {
		t.Fatalf("eval default = %d, want 30", got)
	}
	t.Setenv("ASTRA_AGENT_ALERT_COOLDOWN_SECONDS", "5")
	t.Setenv("ASTRA_AGENT_ALERT_EVAL_SECONDS", "abc")
	if got := astraAgentAlertCooldownSeconds(); got != 1800 {
		t.Fatalf("invalid cooldown = %d, want 1800", got)
	}
	if got := astraAgentAlertEvalSeconds(); got != 30 {
		t.Fatalf("invalid eval = %d, want 30", got)
	}
	t.Setenv("ASTRA_AGENT_ALERT_COOLDOWN_SECONDS", "60")
	t.Setenv("ASTRA_AGENT_ALERT_EVAL_SECONDS", "15")
	if got := astraAgentAlertCooldownSeconds(); got != 60 {
		t.Fatalf("cooldown = %d, want 60", got)
	}
	if got := astraAgentAlertEvalSeconds(); got != 15 {
		t.Fatalf("eval = %d, want 15", got)
	}
}

func TestAstraAgentP16AlertStateTransitions(t *testing.T) {
	db := astraP14TestDB(t)
	if err := db.AutoMigrate(&model.AstraAgentAlertState{}, &model.AstraAgentNotifyChannel{}); err != nil {
		t.Fatal(err)
	}
	ok, err := model.ClaimAstraAgentAlertNotify("k1", "m1", 1000, 60)
	if err != nil || !ok {
		t.Fatalf("first claim = %v, %v; want true", ok, err)
	}
	ok, err = model.ClaimAstraAgentAlertNotify("k1", "m2", 1010, 60)
	if err != nil || ok {
		t.Fatalf("cooldown claim = %v, %v; want false", ok, err)
	}
	if err := model.TouchAstraAgentAlertMessage("k1", "m2", 1010); err != nil {
		t.Fatal(err)
	}
	ok, err = model.ClaimAstraAgentAlertNotify("k1", "m3", 1059, 60)
	if err != nil || ok {
		t.Fatalf("before cooldown expiry = %v, %v; want false", ok, err)
	}
	ok, err = model.ClaimAstraAgentAlertNotify("k1", "m3", 1060, 60)
	if err != nil || !ok {
		t.Fatalf("cooldown expiry claim = %v, %v; want true", ok, err)
	}
	resolved, prev, err := model.ResolveAstraAgentAlert("k1", 1100)
	if err != nil || !resolved || prev != "m3" {
		t.Fatalf("resolve = %v, %q, %v; want true,m3", resolved, prev, err)
	}
	resolved, _, err = model.ResolveAstraAgentAlert("k1", 1101)
	if err != nil || resolved {
		t.Fatalf("second resolve = %v, %v; want false", resolved, err)
	}
	states, err := model.ListAstraAgentAlertStates(10)
	if err != nil || len(states) != 1 || states[0].Active || states[0].ResolvedAt != 1100 {
		t.Fatalf("states = %+v err=%v", states, err)
	}
}

func TestAstraAgentP16AlertNotifyCooldownAndRecovery(t *testing.T) {
	db := astraP14TestDB(t)
	if err := db.AutoMigrate(&model.AstraAgentAlertState{}, &model.AstraAgentNotifyChannel{}); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	payloads := make([]map[string]any, 0, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p map[string]any
		if err := json.NewDecoder(r.Body).Decode(&p); err == nil {
			mu.Lock()
			payloads = append(payloads, p)
			mu.Unlock()
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	t.Setenv("ASTRA_AGENT_NOTIFY_CHANNELS", `[{"type":"webhook","url":"`+srv.URL+`"}]`)
	t.Setenv("ASTRA_AGENT_APPROVAL_WEBHOOK", "")
	t.Setenv("ASTRA_AGENT_ALERT_COOLDOWN_SECONDS", "60")

	now := time.Now().Unix()
	// 无在线 Worker + 一个失联 Worker：应产生 workers_offline 与 workers_stale 两条告警。
	if err := model.HeartbeatAstraAgentWorker("w-stale", "h", 1, now-300); err != nil {
		t.Fatal(err)
	}
	astraAgentEvaluateQueueAlerts(now)
	snapshot := func() []map[string]any {
		mu.Lock()
		defer mu.Unlock()
		out := make([]map[string]any, len(payloads))
		copy(out, payloads)
		return out
	}
	got := snapshot()
	if len(got) != 2 {
		t.Fatalf("initial notifications = %d, want 2; payloads=%v", len(got), got)
	}
	seen := map[string]bool{}
	for _, p := range got {
		key, _ := p["alert_key"].(string)
		seen[key] = true
		if p["type"] != "agent_queue_alert" || p["active"] != true || p["resolved"] != false {
			t.Fatalf("unexpected firing payload: %+v", p)
		}
		if msg, _ := p["message"].(string); strings.TrimSpace(msg) == "" {
			t.Fatalf("empty alert message: %+v", p)
		}
	}
	if !seen["workers_offline"] || !seen["workers_stale"] {
		t.Fatalf("missing expected alert keys: %+v", seen)
	}
	// 冷却期内不重复通知
	astraAgentEvaluateQueueAlerts(now + 10)
	if n := len(snapshot()); n != 2 {
		t.Fatalf("notifications during cooldown = %d, want 2", n)
	}
	// 冷却到期后重复通知
	astraAgentEvaluateQueueAlerts(now + 61)
	if n := len(snapshot()); n != 4 {
		t.Fatalf("notifications after cooldown = %d, want 4", n)
	}
	// 恢复正常：删除失联记录并注册在线 Worker，应发送两条恢复通知，且只发一次。
	if err := db.Where("worker_id = ?", "w-stale").Delete(&model.AstraAgentWorker{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := model.HeartbeatAstraAgentWorker("w-on", "h", 2, now+62); err != nil {
		t.Fatal(err)
	}
	astraAgentEvaluateQueueAlerts(now + 62)
	got = snapshot()
	if len(got) != 6 {
		t.Fatalf("notifications after resolve = %d, want 6", len(got))
	}
	resolvedKeys := map[string]bool{}
	for _, p := range got[4:] {
		key, _ := p["alert_key"].(string)
		resolvedKeys[key] = true
		if p["type"] != "agent_queue_alert_resolved" || p["active"] != false || p["resolved"] != true {
			t.Fatalf("unexpected resolved payload: %+v", p)
		}
		if msg, _ := p["message"].(string); strings.TrimSpace(msg) == "" {
			t.Fatalf("empty resolved message: %+v", p)
		}
	}
	if !resolvedKeys["workers_offline"] || !resolvedKeys["workers_stale"] {
		t.Fatalf("missing resolved keys: %+v", resolvedKeys)
	}
	astraAgentEvaluateQueueAlerts(now + 63)
	if n := len(snapshot()); n != 6 {
		t.Fatalf("repeated resolve notification = %d, want 6", n)
	}
	states, err := model.ListAstraAgentAlertStates(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(states) != 2 {
		t.Fatalf("states = %+v", states)
	}
	for _, st := range states {
		if st.Active || st.ResolvedAt != now+62 {
			t.Fatalf("state not resolved: %+v", st)
		}
	}
}

func TestAstraAgentP16TrackedTaskCounter(t *testing.T) {
	before := astraAgentActiveTaskCount()
	started := make(chan struct{})
	release := make(chan struct{})
	astraAgentStartTrackedTask(func() {
		close(started)
		<-release
	})
	<-started
	if got := astraAgentActiveTaskCount(); got != before+1 {
		t.Fatalf("active tasks = %d, want %d", got, before+1)
	}
	close(release)
	deadline := 0
	for astraAgentActiveTaskCount() != before && deadline < 200 {
		timeSleep10ms()
		deadline++
	}
	if got := astraAgentActiveTaskCount(); got != before {
		t.Fatalf("active tasks after finish = %d, want %d", got, before)
	}
}

func timeSleep10ms() {
	time.Sleep(10 * time.Millisecond)
}

func TestAstraAgentP16AlertNotifyBuilders(t *testing.T) {
	payload := map[string]any{"type": "agent_queue_alert", "alert_key": "workers_stale"}
	title := "🚨 Astra Agent 队列告警"
	text := "**告警详情**\nmessage"
	cases := []struct {
		typ  string
		want string
	}{
		{"feishu", `"msg_type":"interactive"`},
		{"lark", `"template":"red"`},
		{"wecom", `"msgtype":"markdown"`},
		{"dingtalk", `"title":"`},
		{"webhook", `"agent_queue_alert"`},
	}
	for _, tc := range cases {
		raw, _, err := astraAgentBuildQueueAlertNotifyRequest(astraAgentNotifyChannel{Type: tc.typ, URL: "https://example.test/hook"}, title, text, payload, false, "https://astra.badhope.top/admin?tab=agentops")
		if err != nil {
			t.Fatalf("%s build err: %v", tc.typ, err)
		}
		if !strings.Contains(string(raw), tc.want) {
			t.Fatalf("%s payload missing %s: %s", tc.typ, tc.want, string(raw))
		}
	}
	// 恢复通知：飞书卡片使用绿色模板
	raw, _, err := astraAgentBuildQueueAlertNotifyRequest(astraAgentNotifyChannel{Type: "feishu", URL: "https://example.test/hook"}, "✅ 恢复", text, payload, true, "https://astra.badhope.top/admin?tab=agentops")
	if err != nil || !strings.Contains(string(raw), `"template":"green"`) {
		t.Fatalf("resolved feishu card unexpected: err=%v raw=%s", err, string(raw))
	}
	// Webhook 带 secret 时不改 URL，由发送层负责加 header
	raw, target, err := astraAgentBuildQueueAlertNotifyRequest(astraAgentNotifyChannel{Type: "dingtalk", URL: "https://example.test/hook", Secret: "s3cr3t"}, title, text, payload, false, "")
	if err != nil || !strings.Contains(target, "sign=") || !strings.Contains(string(raw), "markdown") {
		t.Fatalf("dingtalk signed request unexpected: target=%s err=%v", target, err)
	}
}
