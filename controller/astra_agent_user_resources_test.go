package controller

import (
	"testing"

	"github.com/badhope/astra/model"
)

func TestAstraAgentValidateResourcePolicy(t *testing.T) {
	valid := model.AstraAgentResourcePolicy{
		TotalConcurrency: 4, PaidConcurrency: 3, FreeConcurrency: 1,
		MaxActivePerUser: 3, FreeUserConcurrency: 1, PaidUserConcurrency: 2,
		FreeDailyTasks: 10, PaidDailyTasks: 30, ByokDailyTasks: 30, MaxProjectsPerUser: 20,
	}
	if msg := astraAgentValidateResourcePolicy(&valid); msg != "" {
		t.Fatalf("valid policy rejected: %s", msg)
	}
	bad := valid
	bad.PaidConcurrency = 5
	if msg := astraAgentValidateResourcePolicy(&bad); msg == "" {
		t.Fatal("paid > total should be rejected")
	}
	bad = valid
	bad.FreeDailyTasks = -2
	if msg := astraAgentValidateResourcePolicy(&bad); msg == "" {
		t.Fatal("free daily < -1 should be rejected")
	}
	bad = valid
	bad.PaidUserConcurrency = 4
	if msg := astraAgentValidateResourcePolicy(&bad); msg == "" {
		t.Fatal("per-user paid concurrency > active should be rejected")
	}
}

func TestAstraAgentValidateUserLimits(t *testing.T) {
	valid := astraAgentUserLimitsRequest{
		Plan: "pro", MaxActiveTasks: 4, FreeRunning: 1, PaidRunning: 2,
		FreeDailyTasks: -1, PaidDailyTasks: 30, ByokDailyTasks: 30, MaxProjects: 20,
	}
	if msg := astraAgentValidateUserLimits(&valid); msg != "" {
		t.Fatalf("valid user limits rejected: %s", msg)
	}
	bad := valid
	bad.FreeDailyTasks = -2
	if msg := astraAgentValidateUserLimits(&bad); msg == "" {
		t.Fatal("daily < -1 should be rejected")
	}
	bad = valid
	bad.PaidRunning = 5
	if msg := astraAgentValidateUserLimits(&bad); msg == "" {
		t.Fatal("running > active should be rejected")
	}
	bad = valid
	bad.MaxProjects = 1001
	if msg := astraAgentValidateUserLimits(&bad); msg == "" {
		t.Fatal("projects > 1000 should be rejected")
	}
}
