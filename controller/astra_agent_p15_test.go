package controller

import (
	"strings"
	"testing"
	"time"

	"github.com/badhope/astra/model"
)

func TestAstraAgentP15AlertThresholdAndWorkerInfos(t *testing.T) {
	db := astraP14TestDB(t)
	now := time.Now().Unix()
	if err := model.HeartbeatAstraAgentWorker("w-p15", "host-p15", 1001, now); err != nil {
		t.Fatal(err)
	}
	runTask := &model.AstraAgentTask{UserId: 1, Title: "running", Prompt: "p", Model: "m", Group: "g", Status: "running", Priority: 1, WorkerId: "w-p15", CreatedAt: now}
	if err := db.Create(runTask).Error; err != nil {
		t.Fatal(err)
	}
	queued := &model.AstraAgentTask{UserId: 2, Title: "queued", Prompt: "p", Model: "m", Group: "g", Status: "queued", Priority: 1, CreatedAt: now - 500}
	if err := db.Create(queued).Error; err != nil {
		t.Fatal(err)
	}
	t.Setenv("ASTRA_AGENT_QUEUE_ALERT_SECONDS", "5")
	if got := astraAgentQueueAlertSeconds(); got != 5 {
		t.Fatalf("alert threshold env not applied: %d", got)
	}
	stats, err := model.GetAstraAgentQueueStats(0)
	if err != nil {
		t.Fatal(err)
	}
	alerts := strings.Join(astraAgentQueueAlerts(stats), "|")
	if !strings.Contains(alerts, "已等待") || !strings.Contains(alerts, "阈值 5 秒") {
		t.Fatalf("expected configurable oldest-queued alert, got: %v", alerts)
	}
	infos, err := model.ListAstraAgentWorkerInfos(now)
	if err != nil || len(infos) != 1 {
		t.Fatalf("unexpected worker infos: %+v err=%v", infos, err)
	}
	if !infos[0].Online || infos[0].RunningTasks != 1 || infos[0].Hostname != "host-p15" {
		t.Fatalf("unexpected worker info: %+v", infos[0])
	}
	t.Setenv("ASTRA_AGENT_QUEUE_ALERT_SECONDS", "bogus")
	if got := astraAgentQueueAlertSeconds(); got != 120 {
		t.Fatalf("invalid env should fall back to 120, got %d", got)
	}
}
