package common

import "testing"

func TestAgentEnvReadsEnv(t *testing.T) {
	t.Setenv("ASTRA_AGENT_UNIT_TEST_KEY", "value")
	if got := AgentEnv("ASTRA_AGENT_UNIT_TEST_KEY"); got != "value" {
		t.Fatalf("AgentEnv = %q, want value", got)
	}
	if got := AgentEnv("ASTRA_AGENT_MISSING_UNIT_TEST_KEY"); got != "" {
		t.Fatalf("AgentEnv missing = %q, want empty", got)
	}
}

func TestGetEnvOrDefaultReadsEnv(t *testing.T) {
	t.Setenv("ASTRA_AGENT_UNIT_TEST_NUM", "7")
	if got := GetEnvOrDefault("ASTRA_AGENT_UNIT_TEST_NUM", 3); got != 7 {
		t.Fatalf("GetEnvOrDefault = %d, want 7", got)
	}
	if got := GetEnvOrDefault("ASTRA_AGENT_MISSING_UNIT_TEST_NUM", 3); got != 3 {
		t.Fatalf("GetEnvOrDefault default = %d, want 3", got)
	}
}
