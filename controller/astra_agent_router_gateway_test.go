package controller

import (
	"strings"
	"testing"

	"github.com/badhope/astra/model"
)

func TestAstraAgentGatewayAwareSmartRoute(t *testing.T) {
	ratios := map[string]float64{
		"gpt-6.3-astra-OLG01": 1.449,
		"gpt-6.3-astra-A6":    0.6235,
		"gpt-6.3-astra-A7":    0.65,
		"gpt-6.3-astra-Z1":    0.20,
		"gpt-6.3-astra-Z2":    0.22,
		"deepseek-v3":         0.30,
	}
	ratioOf := func(m string) (float64, bool) {
		r, ok := ratios[m]
		return r, ok
	}
	models := []string{"gpt-6.3-astra-OLG01", "gpt-6.3-astra-A6", "gpt-6.3-astra-A7", "gpt-6.3-astra-Z1", "gpt-6.3-astra-Z2", "deepseek-v3"}
	stats := map[string]model.AstraAgentGroupModelStat{
		"gpt-6.3-astra-OLG01": {Model: "gpt-6.3-astra-OLG01", ChannelCount: 3, MaxPriority: 10},
		"gpt-6.3-astra-A6":    {Model: "gpt-6.3-astra-A6", ChannelCount: 1, MaxPriority: 1},
		"gpt-6.3-astra-A7":    {Model: "gpt-6.3-astra-A7", ChannelCount: 4, MaxPriority: 5, TotalWeight: 12},
		"gpt-6.3-astra-Z1":    {Model: "gpt-6.3-astra-Z1", ChannelCount: 0},
		"gpt-6.3-astra-Z2":    {Model: "gpt-6.3-astra-Z2", ChannelCount: 0},
		"deepseek-v3":         {Model: "deepseek-v3", ChannelCount: 8},
	}

	route := astraAgentResolveRouteWithGateway("gpt-6.3-astra-OLG01", models, ratioOf, stats, true)
	if route == nil || route.Planner != "gpt-6.3-astra-OLG01" || route.Executor != "gpt-6.3-astra-A7" {
		t.Fatalf("route = %+v, want same-family A7 preferred by channel redundancy inside 5%% price band", route)
	}
	if route.PlannerChannels != 3 || route.ExecutorChannels != 4 {
		t.Fatalf("route channel counts = %d/%d", route.PlannerChannels, route.ExecutorChannels)
	}
	if !strings.Contains(route.Reason, "4 个可用渠道") {
		t.Fatalf("reason should mention channel redundancy: %q", route.Reason)
	}

	// 网关统计不可用时退回纯价格顺序，不因统计失败而阻断分流。
	legacy := astraAgentResolveRouteWithGateway("gpt-6.3-astra-OLG01", models[:3], ratioOf, nil, false)
	if legacy == nil || legacy.Executor != "gpt-6.3-astra-A6" {
		t.Fatalf("legacy route = %+v, want cheapest A6 when stats unavailable", legacy)
	}
	if legacy.ExecutorChannels != 0 || legacy.PlannerChannels != 0 {
		t.Fatalf("legacy route must not report fabricated channels: %+v", legacy)
	}

	// 所有同系列候选都没有健康渠道时，不应分流到残留能力上，退回单模型。
	onlyStale := map[string]model.AstraAgentGroupModelStat{
		"gpt-6.3-astra-OLG01": {ChannelCount: 2},
		"gpt-6.3-astra-A6":    {ChannelCount: 0},
		"gpt-6.3-astra-A7":    {ChannelCount: 0},
	}
	staleRoute := astraAgentResolveRouteWithGateway("gpt-6.3-astra-OLG01", []string{"gpt-6.3-astra-A6", "gpt-6.3-astra-A7"}, ratioOf, onlyStale, true)
	if staleRoute == nil || staleRoute.Executor != "gpt-6.3-astra-OLG01" || staleRoute.PlannerChannels != 2 {
		t.Fatalf("stale route = %+v, want fallback to planner with channel count", staleRoute)
	}
}

func TestAstraAgentGatewayAwareFallbackRanking(t *testing.T) {
	ratios := map[string]float64{
		"gpt-6.3-astra-OLG01": 1.449,
		"gpt-6.3-astra-A6":    0.6235,
		"gpt-6.3-astra-A7":    0.6235,
		"gpt-6.3-astra-Zero":  1.0,
		"claude-sonnet-4-5":   1.4,
	}
	ratioOf := func(m string) (float64, bool) {
		r, ok := ratios[m]
		return r, ok
	}
	stats := map[string]model.AstraAgentGroupModelStat{
		"gpt-6.3-astra-OLG01": {ChannelCount: 2},
		"gpt-6.3-astra-A6":    {ChannelCount: 1, MaxPriority: 3},
		"gpt-6.3-astra-A7":    {ChannelCount: 4, MaxPriority: 5},
		"gpt-6.3-astra-Zero":  {ChannelCount: 0},
		"claude-sonnet-4-5":   {ChannelCount: 6},
	}
	models := []string{"gpt-6.3-astra-OLG01", "gpt-6.3-astra-A6", "gpt-6.3-astra-A7", "gpt-6.3-astra-Zero", "claude-sonnet-4-5"}
	got := astraAgentRankFallbackCandidatesWithGateway("gpt-6.3-astra-OLG01", "gpt-default", models, ratioOf, stats, true)
	if len(got) != 3 || got[0] != "gpt-6.3-astra-A7" || got[1] != "gpt-6.3-astra-A6" {
		t.Fatalf("fallback ranking = %v, want same-price multi-channel A7 first then A6 then claude", got)
	}
	for _, m := range got {
		if m == "gpt-6.3-astra-Zero" {
			t.Fatalf("zero-channel model must be excluded: %v", got)
		}
	}

	// 无统计时保持原有排序，不破坏测试/旧环境行为（残留模型无法被识别，仍然按价格参与）。
	legacy := astraAgentRankFallbackCandidatesWithGateway("gpt-6.3-astra-OLG01", "gpt-default", models, ratioOf, nil, false)
	if len(legacy) != 4 || legacy[0] != "gpt-6.3-astra-A6" || legacy[len(legacy)-1] != "gpt-6.3-astra-Zero" {
		t.Fatalf("legacy fallback ranking = %v", legacy)
	}
}

func TestAstraAgentRouteChannelFieldsRoundTrip(t *testing.T) {
	raw := astraAgentRouteJSON(&astraAgentRoute{
		Planner: "p", Executor: "e", Reason: "同系列更便宜线路（4 个可用渠道）",
		PlannerChannels: 3, ExecutorChannels: 4,
	})
	got := astraAgentParseRoute(raw)
	if got == nil || got.PlannerChannels != 3 || got.ExecutorChannels != 4 || !strings.Contains(got.Reason, "4 个可用渠道") {
		t.Fatalf("route roundtrip = %+v (%s)", got, raw)
	}
}
