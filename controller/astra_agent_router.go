package controller

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/badhope/astra/setting/ratio_setting"
)

// astraAgentRoute 描述一次任务的两阶段模型分工：强模型负责规划/纠偏，便宜模型负责按计划执行日常工具步骤。
// 路由结果持久化在任务 RouteJson 中，断点续跑/审批恢复后仍沿用同一套分工。
type astraAgentRoute struct {
	Planner          string `json:"planner"`
	Executor         string `json:"executor"`
	Reason           string `json:"reason,omitempty"`
	PlannerChannels  int64  `json:"planner_channels,omitempty"`
	ExecutorChannels int64  `json:"executor_channels,omitempty"`
}

func astraAgentParseRoute(raw string) *astraAgentRoute {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var r astraAgentRoute
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		return nil
	}
	r.Planner = strings.TrimSpace(r.Planner)
	r.Executor = strings.TrimSpace(r.Executor)
	if r.Planner == "" || r.Executor == "" {
		return nil
	}
	return &r
}

func astraAgentRouteJSON(r *astraAgentRoute) string {
	if r == nil {
		return ""
	}
	b, err := json.Marshal(r)
	if err != nil {
		return ""
	}
	return string(b)
}

// astraAgentModelToolCapable 是规划分流的能力门槛：只把已知支持工具调用/复杂指令的文本模型
// 放进执行候选池，图像、视频、嵌入、语音、重排等非对话模型不参与分流。
func astraAgentModelToolCapable(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		return false
	}
	for _, bad := range []string{"image", "video", "embed", "embedding", "tts", "whisper", "audio", "speech", "rerank", "moderation", "sora", "dall", "flux", "stable-diff", "veo", "seedance", "seedream"} {
		if strings.Contains(n, bad) {
			return false
		}
	}
	for _, good := range []string{"gpt-", "claude", "gemini", "deepseek", "grok", "kimi", "qwen", "glm", "doubao", "moonshot", "o1", "o3", "o4"} {
		if strings.HasPrefix(n, good) || strings.Contains(n, "-"+good) {
			return true
		}
	}
	return false
}

// astraAgentModelFamily 去掉渠道后缀（例如 OLG01、A6、BM），用于优先在同一个模型系列里选便宜线路。
func astraAgentModelFamily(name string) string {
	n := strings.TrimSpace(name)
	idx := strings.LastIndex(n, "-")
	if idx <= 0 || idx == len(n)-1 {
		return n
	}
	tail := n[idx+1:]
	if len(tail) > 12 {
		return n
	}
	hasUpper := false
	for _, r := range tail {
		if r >= 'A' && r <= 'Z' {
			hasUpper = true
			continue
		}
		if r >= '0' && r <= '9' {
			continue
		}
		return n
	}
	if !hasUpper {
		return n
	}
	return n[:idx]
}

// astraAgentModelExecutorQualityOK 过滤明显不适合承担复杂工具执行的小模型/超低价模型，
// 避免分流后把任务交给不会调工具或响应极慢的模型，反而拖垮成功率。
func astraAgentModelExecutorQualityOK(name string, ratio, plannerRatio float64) bool {
	low := strings.ToLower(astraAgentModelFamily(name))
	for _, bad := range []string{"luna", "mini", "nano", "tiny", "small", "lite", "haiku", "air", "free"} {
		if strings.Contains(low, bad) {
			return false
		}
	}
	if ratio < 0.05 {
		return false
	}
	// 跨系列时执行模型价格不能低于规划模型的 12%，避免能力断崖式下降。
	if plannerRatio > 0 && ratio < plannerRatio*0.12 {
		return false
	}
	return true
}

// astraAgentResolveRoute 计算任务默认模型分流：
//  1. 仅对付费、站内模型、较复杂任务（预估 >= 12 步）启用，免费与 BYOK 不跨模型；
//  2. 优先选同一模型系列的更便宜线路（能力一致、风险最小）；
//  3. 同系列没有更便宜线路时，才退而选组内便宜且具备工具调用门槛的模型；
//  4. 任何信息不足/无候选都退回单模型，不阻断任务。
func astraAgentResolveRoute(planner, group, prompt string, estSteps int, isFree, byok bool) *astraAgentRoute {
	planner = strings.TrimSpace(planner)
	group = strings.TrimSpace(group)
	fallback := &astraAgentRoute{Planner: planner, Executor: planner}
	if planner == "" {
		return nil
	}
	if isFree || byok || group == "" || group == "free" || group == "provider" {
		return fallback
	}
	if strings.TrimSpace(common.AgentEnv("ASTRA_AGENT_SMART_ROUTE")) == "0" {
		return fallback
	}
	if estSteps < 12 {
		return fallback
	}
	models := model.GetGroupEnabledModels(group)
	if len(models) == 0 {
		return fallback
	}
	stats, statsErr := model.GetGroupModelGatewayStats(group, models)
	ratioOf := func(m string) (float64, bool) {
		r, ok, _ := ratio_setting.GetModelRatio(m)
		return r, ok
	}
	return astraAgentResolveRouteWithGateway(planner, models, ratioOf, stats, statsErr == nil)
}

// astraAgentResolveRouteWithGateway 是路由决策的纯函数核心，便于单测注入模型比例与网关渠道统计。
// statsOK=false 表示网关统计不可用（例如测试/旧库），此时退回只看模型比例的旧行为，不阻断任务。
func astraAgentResolveRouteWithGateway(planner string, models []string, ratioOf func(string) (float64, bool), stats map[string]model.AstraAgentGroupModelStat, statsOK bool) *astraAgentRoute {
	planner = strings.TrimSpace(planner)
	fallback := &astraAgentRoute{Planner: planner, Executor: planner}
	if planner == "" {
		return nil
	}
	if statsOK {
		if st, ok := stats[planner]; ok {
			fallback.PlannerChannels = st.ChannelCount
			fallback.ExecutorChannels = st.ChannelCount
		}
	}
	pRatio, ok := ratioOf(planner)
	if !ok || pRatio < 0.5 {
		return fallback
	}
	plannerFamily := astraAgentModelFamily(planner)
	type cand struct {
		name        string
		ratio       float64
		channels    int64
		maxPriority int64
		totalWeight int64
	}
	sameFamily := make([]cand, 0, 4)
	otherFamily := make([]cand, 0, 8)
	for _, m := range models {
		m = strings.TrimSpace(m)
		if m == "" || m == planner || !astraAgentModelToolCapable(m) {
			continue
		}
		var st model.AstraAgentGroupModelStat
		if statsOK {
			var exists bool
			st, exists = stats[m]
			// 网关感知：abilities 里残留但没有任何启用渠道的模型不参与分流。
			if !exists || st.ChannelCount <= 0 {
				continue
			}
		}
		r, ok := ratioOf(m)
		if !ok || r <= 0 {
			continue
		}
		c := cand{name: m, ratio: r, channels: st.ChannelCount, maxPriority: st.MaxPriority, totalWeight: st.TotalWeight}
		if astraAgentModelFamily(m) == plannerFamily {
			if r <= pRatio*0.85 && astraAgentModelExecutorQualityOK(m, r, pRatio) {
				sameFamily = append(sameFamily, c)
			}
			continue
		}
		// 跨系列只考虑明显更便宜、且仍具备执行质量的模型，避免为了省一点钱换来能力下降。
		if r <= pRatio*0.35 && r <= 0.9 && astraAgentModelExecutorQualityOK(m, r, pRatio) {
			otherFamily = append(otherFamily, c)
		}
	}
	astraAgentRouteCandBetter := func(a, b cand) bool {
		// 价格在 5% 以内视为同一价位：优先渠道冗余更多、优先级更高、权重更大的线路，降低单渠道抖动风险。
		if astraAgentWithinPriceTie(a.ratio, b.ratio) {
			if a.channels != b.channels {
				return a.channels > b.channels
			}
			if a.maxPriority != b.maxPriority {
				return a.maxPriority > b.maxPriority
			}
			if a.totalWeight != b.totalWeight {
				return a.totalWeight > b.totalWeight
			}
		}
		if a.ratio != b.ratio {
			return a.ratio < b.ratio
		}
		if a.channels != b.channels {
			return a.channels > b.channels
		}
		if a.maxPriority != b.maxPriority {
			return a.maxPriority > b.maxPriority
		}
		if a.totalWeight != b.totalWeight {
			return a.totalWeight > b.totalWeight
		}
		return a.name < b.name
	}
	pick := func(list []cand) *cand {
		var best *cand
		for i := range list {
			if best == nil || astraAgentRouteCandBetter(list[i], *best) {
				best = &list[i]
			}
		}
		return best
	}
	// 候选选好后按网关渠道数补充原因，方便前端/排查时确认分流不是落到空渠道模型。
	routeWith := func(c *cand, reason string) *astraAgentRoute {
		ch := c.channels
		if !statsOK {
			ch = 0
		} else if c.channels > 1 {
			reason = fmt.Sprintf("%s（%d 个可用渠道）", reason, c.channels)
		}
		return &astraAgentRoute{
			Planner:          planner,
			Executor:         c.name,
			Reason:           reason,
			PlannerChannels:  fallback.PlannerChannels,
			ExecutorChannels: ch,
		}
	}
	if c := pick(sameFamily); c != nil && c.name != planner {
		return routeWith(c, "同系列更便宜线路")
	}
	if c := pick(otherFamily); c != nil && c.name != planner {
		return routeWith(c, fmt.Sprintf("组内低成本执行模型（价格约为主模型 %.0f%%）", c.ratio/pRatio*100))
	}
	return fallback
}

func astraAgentWithinPriceTie(a, b float64) bool {
	if a <= 0 || b <= 0 {
		return false
	}
	m := a
	if b < m {
		m = b
	}
	diff := a - b
	if diff < 0 {
		diff = -diff
	}
	return diff <= m*0.05
}

// astraAgentModelWeakTier 判断模型名是否属于明显偏弱的小模型档位，不适合作为复杂任务失败后的兜底模型。
func astraAgentModelWeakTier(name string) bool {
	low := strings.ToLower(astraAgentModelFamily(name))
	for _, bad := range []string{"luna", "mini", "nano", "tiny", "small", "lite", "haiku", "air", "free"} {
		if strings.Contains(low, bad) {
			return true
		}
	}
	return false
}

// astraAgentRankFallbackCandidates 对候选兜底模型排序：优先同系列更可靠的线路，其次其他系列中能力接近的模型；
// 价格最多比当前模型贵 50%，避免失败后自动切到远贵于用户选择的模型。免费组不按价格限制。
func astraAgentRankFallbackCandidates(baseModel, group string, models []string, ratioOf func(string) (float64, bool)) []string {
	return astraAgentRankFallbackCandidatesWithGateway(baseModel, group, models, ratioOf, nil, false)
}

// astraAgentRankFallbackCandidatesWithGateway 与 astraAgentRankFallbackCandidates 相同，
// 但会参考网关中每个模型真实启用的渠道数量：无健康渠道的模型被跳过，同价位优先多渠道路线。
func astraAgentRankFallbackCandidatesWithGateway(baseModel, group string, models []string, ratioOf func(string) (float64, bool), stats map[string]model.AstraAgentGroupModelStat, statsOK bool) []string {
	baseModel = strings.TrimSpace(baseModel)
	if baseModel == "" || len(models) == 0 {
		return nil
	}
	baseRatio, _ := ratioOf(baseModel)
	baseFamily := astraAgentModelFamily(baseModel)
	type cand struct {
		name        string
		ratio       float64
		same        bool
		channels    int64
		maxPriority int64
		totalWeight int64
	}
	list := make([]cand, 0, 8)
	for _, m := range models {
		m = strings.TrimSpace(m)
		if m == "" || m == baseModel || !astraAgentModelToolCapable(m) {
			continue
		}
		var st model.AstraAgentGroupModelStat
		if statsOK {
			var exists bool
			st, exists = stats[m]
			if !exists || st.ChannelCount <= 0 {
				continue
			}
		}
		r, ok := ratioOf(m)
		if !ok || r <= 0 {
			continue
		}
		if astraAgentModelWeakTier(m) {
			continue
		}
		same := astraAgentModelFamily(m) == baseFamily
		if group != "free" && baseRatio > 0 {
			if r < 0.05 {
				continue
			}
			if r > baseRatio*1.5 {
				continue
			}
			if !same && r < baseRatio*0.12 {
				continue
			}
		}
		list = append(list, cand{
			name: m, ratio: r, same: same,
			channels: st.ChannelCount, maxPriority: st.MaxPriority, totalWeight: st.TotalWeight,
		})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].same != list[j].same {
			return list[i].same
		}
		if list[i].ratio != list[j].ratio {
			// 同系列优先选能力接近（价格更高）的兜底模型；价格完全一致时再看渠道健康度。
			return list[i].ratio > list[j].ratio
		}
		if list[i].channels != list[j].channels {
			return list[i].channels > list[j].channels
		}
		if list[i].maxPriority != list[j].maxPriority {
			return list[i].maxPriority > list[j].maxPriority
		}
		if list[i].totalWeight != list[j].totalWeight {
			return list[i].totalWeight > list[j].totalWeight
		}
		return list[i].name < list[j].name
	})
	out := make([]string, 0, len(list))
	for i := range list {
		if i >= 8 {
			break
		}
		out = append(out, list[i].name)
	}
	return out
}

// astraAgentFallbackCandidates 返回当前分组内可用于模型调用失败自动切换的兜底模型列表。
func astraAgentFallbackCandidates(task *model.AstraAgentTask, exclude ...string) []string {
	if task == nil || task.Group == "" || task.Group == "provider" {
		return nil
	}
	models := model.GetGroupEnabledModels(task.Group)
	if len(models) == 0 {
		return nil
	}
	stats, statsErr := model.GetGroupModelGatewayStats(task.Group, models)
	ranked := astraAgentRankFallbackCandidatesWithGateway(task.Model, task.Group, models, func(m string) (float64, bool) {
		r, ok, _ := ratio_setting.GetModelRatio(m)
		return r, ok
	}, stats, statsErr == nil)
	if len(exclude) == 0 {
		return ranked
	}
	ex := map[string]bool{}
	for _, e := range exclude {
		ex[strings.TrimSpace(e)] = true
	}
	out := make([]string, 0, len(ranked))
	for _, m := range ranked {
		if !ex[m] {
			out = append(out, m)
		}
	}
	return out
}
