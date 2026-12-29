package controller

import (
	"testing"

	"github.com/badhope/astra/model"
)

func TestAstraAgentAccessByok(t *testing.T) {
	prov := &model.AstraAgentProvider{Model: "gpt-test"}
	cases := []struct {
		name     string
		mode     string
		provider *model.AstraAgentProvider
		wantByok bool
		wantErr  bool
	}{
		{name: "site with provider configured", mode: "site", provider: prov, wantByok: false},
		{name: "balance alias", mode: "balance", provider: prov, wantByok: false},
		{name: "provider with config", mode: "provider", provider: prov, wantByok: true},
		{name: "byok alias", mode: "BYOK", provider: prov, wantByok: true},
		{name: "provider without config", mode: "provider", provider: nil, wantErr: true},
		{name: "legacy with config", mode: "", provider: prov, wantByok: true},
		{name: "legacy without config", mode: "", provider: nil, wantByok: false},
		{name: "invalid mode", mode: "something", provider: prov, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, msg := astraAgentAccessByok(tc.mode, tc.provider)
			if tc.wantErr {
				if msg == "" {
					t.Fatalf("expected error message, got empty")
				}
				return
			}
			if msg != "" {
				t.Fatalf("unexpected error: %s", msg)
			}
			if got != tc.wantByok {
				t.Fatalf("got byok=%v want %v", got, tc.wantByok)
			}
		})
	}
}
