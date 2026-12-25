package main

import "testing"

func TestTaskDetailPathUsesCIMountForProjectTokens(t *testing.T) {
	cases := []struct {
		isCI bool
		id   int
		want string
	}{
		{true, 42, "/api/xj/agent/ci/tasks/42"},
		{false, 42, "/api/xj/agent/tasks/42"},
	}
	for _, tc := range cases {
		if got := taskDetailPath(tc.isCI, tc.id); got != tc.want {
			t.Fatalf("taskDetailPath(%v, %d) = %q, want %q", tc.isCI, tc.id, got, tc.want)
		}
	}
}
