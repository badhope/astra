package common

import "testing"

func TestAgentEnvName(t *testing.T) {
	cases := map[string]string{
		"XJ_AGENT_WORKER_ONLY":   "ASTRA_AGENT_WORKER_ONLY",
		"XJ_EGRESS_LISTEN":       "ASTRA_EGRESS_LISTEN",
		"ASTRA_AGENT_CLI_PATH":   "ASTRA_AGENT_CLI_PATH",
		"PORT":                   "PORT",
		"XJ_SOMETHING_ELSE":      "ASTRA_SOMETHING_ELSE",
		"XJ_AGENT_":              "ASTRA_AGENT_",
		"ATTACHED_XJ_AGENT_TEST": "ATTACHED_XJ_AGENT_TEST",
	}
	for in, want := range cases {
		if got := AgentEnvName(in); got != want {
			t.Fatalf("AgentEnvName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAgentEnvPrefersNewAndFallsBackToLegacy(t *testing.T) {
	t.Setenv("XJ_AGENT_UNIT_TEST_KEY", "old")
	t.Setenv("ASTRA_AGENT_UNIT_TEST_KEY", "")
	if got := AgentEnv("XJ_AGENT_UNIT_TEST_KEY"); got != "old" {
		t.Fatalf("legacy fallback failed: %q", got)
	}
	t.Setenv("ASTRA_AGENT_UNIT_TEST_KEY", "new")
	if got := AgentEnv("XJ_AGENT_UNIT_TEST_KEY"); got != "new" {
		t.Fatalf("new name should win: %q", got)
	}
	t.Setenv("PLAIN_UNIT_TEST_KEY", "plain")
	if got := AgentEnv("PLAIN_UNIT_TEST_KEY"); got != "plain" {
		t.Fatalf("plain key broken: %q", got)
	}
}

func TestGetEnvOrDefaultUsesAgentEnvFallback(t *testing.T) {
	t.Setenv("XJ_AGENT_UNIT_TEST_NUM", "")
	t.Setenv("ASTRA_AGENT_UNIT_TEST_NUM", "7")
	if got := GetEnvOrDefault("XJ_AGENT_UNIT_TEST_NUM", 3); got != 7 {
		t.Fatalf("GetEnvOrDefault new name = %d, want 7", got)
	}
	t.Setenv("ASTRA_AGENT_UNIT_TEST_NUM", "")
	t.Setenv("XJ_AGENT_UNIT_TEST_NUM", "4")
	if got := GetEnvOrDefault("XJ_AGENT_UNIT_TEST_NUM", 3); got != 4 {
		t.Fatalf("GetEnvOrDefault legacy fallback = %d, want 4", got)
	}
}