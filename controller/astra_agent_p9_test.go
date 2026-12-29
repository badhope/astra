package controller

import (
	"math"
	"testing"
	"time"

	"github.com/badhope/astra/model"
)

func TestAstraAgentTeamRoleRankAndValid(t *testing.T) {
	cases := []struct {
		role string
		rank int
	}{
		{model.AstraTeamRoleOwner, 4},
		{model.AstraTeamRoleAdmin, 3},
		{model.AstraTeamRoleMember, 2},
		{model.AstraTeamRoleViewer, 1},
		{"", 0},
		{"unknown", 0},
		{" OWNER ", 4},
	}
	for _, c := range cases {
		if got := model.AstraAgentTeamRoleRank(c.role); got != c.rank {
			t.Fatalf("role %q rank = %d, want %d", c.role, got, c.rank)
		}
	}
	if model.AstraAgentTeamRoleValid("superadmin") {
		t.Fatal("unknown role must be invalid")
	}
	if !model.AstraAgentTeamRoleValid("member") {
		t.Fatal("member role must be valid")
	}
}

func TestAstraAgentQuotaCNYToQuota(t *testing.T) {
	q, err := astraAgentQuotaCNYToQuota(0)
	if err != nil || q != 0 {
		t.Fatalf("zero quota should mean unlimited, got %d, %v", q, err)
	}
	q, err = astraAgentQuotaCNYToQuota(1.5)
	if err != nil || q != int64(math.Ceil(1.5*astraAgentQuotaPerCNY)) {
		t.Fatalf("1.5 CNY => %d, err=%v", q, err)
	}
	if _, err := astraAgentQuotaCNYToQuota(0.001); err == nil {
		t.Fatal("quota below minimum must fail")
	}
	if _, err := astraAgentQuotaCNYToQuota(astraAgentMaxTeamQuotaCNY + 1); err == nil {
		t.Fatal("quota above maximum must fail")
	}
}

func TestAstraAgentTeamMonthRange(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	now := time.Date(2026, 12, 19, 15, 30, 0, 0, loc)
	start, end := astraAgentTeamMonthRange(now)
	if got := time.Unix(start, 0).In(loc); got.Year() != 2026 || got.Month() != 12 || got.Day() != 1 || got.Hour() != 0 {
		t.Fatalf("unexpected month start: %v", got)
	}
	if got := time.Unix(end, 0).In(loc); got.Year() != 2027 || got.Month() != 1 || got.Day() != 1 || got.Hour() != 0 {
		t.Fatalf("unexpected month end: %v", got)
	}
	if end <= start || end-start < 30*24*3600 {
		t.Fatalf("invalid month range %d..%d", start, end)
	}
}

func TestAstraAgentTaskWriteRoleNil(t *testing.T) {
	if got := astraAgentTaskWriteRole(nil, 1); got != "" {
		t.Fatalf("nil task role = %q", got)
	}
	if astraAgentCanWriteTask(nil, 1) {
		t.Fatal("nil task must not be writable")
	}
}
