package controller

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

// xjAgentRoute 描述一次任务的两阶段模型分工：强模型负责规划/纠偏，便宜模型负责按计划执行日常工具步骤。
// 路由结果持久化在任务 RouteJson 中，断点续跑/审批恢复后仍沿用同一套分工。
type xjAgentRoute struct {
	Planner  string `json:"planner"`
	Executor string `json:"executor"`
	Reason   string `json:"reason,omitempty"`
}

func xjAgentParseRoute(raw string) *xjAgentRoute {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var r xjAgentRoute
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

func xjAgentRouteJSON(r *xjAgentRoute) string {
	if r == nil {
		return ""
	}
	b, err := json.Marshal(r)
	if err != nil {
		return ""
	}
	return string(b)
}

// xjAgentModelToolCapable 是规划分流的能力门槛：只把已知支持工具调用/复杂指令的文本模型
// 放进执行候选池，图像、视频、嵌入、语音、重排等非对话模型不参与分流。
func xjAgentModelToolCapable(name string) bool {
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

// xjAgentModelFamily 去掉渠道后缀（例如 OLG01、A6、BM），用于优先在同一个模型系列里选便宜线路。
func xjAgentModelFamily(name string) string {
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

// xjAgentModelExecutorQualityOK 过滤明显不适合承担复杂工具执行的小模型/超低价模型，
// 避免分流后把任务交给不会调工具或响应极慢的模型，反而拖垮成功率。
func xjAgentModelExecutorQualityOK(name string, ratio, plannerRatio float64) bool {
	low := strings.ToLower(xjAgentModelFamily(name))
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

// xjAgentResolveRoute 计算任务默认模型分流：
//  1. 仅对付费、站内模型、较复杂任务（预估 >= 12 步）启用，免费与 BYOK 不跨模型；
//  2. 优先选同一模型系列的更便宜线路（能力一致、风险最小）；
//  3. 同系列没有更便宜线路时，才退而选组内便宜且具备工具调用门槛的模型；
//  4. 任何信息不足/无候选都退回单模型，不阻断任务。
func xjAgentResolveRoute(planner, group, prompt string, estSteps int, isFree, byok bool) *xjAgentRoute {
	planner = strings.TrimSpace(planner)
	group = strings.TrimSpace(group)
	fallback := &xjAgentRoute{Planner: planner, Executor: planner}
	if planner == "" {
		return nil
	}
	if isFree || byok || group == "" || group == "free" || group == "provider" {
		return fallback
	}
	if strings.TrimSpace(os.Getenv("XJ_AGENT_SMART_ROUTE")) == "0" {
		return fallback
	}
	if estSteps < 12 {
		return fallback
	}
	pRatio, ok, _ := ratio_setting.GetModelRatio(planner)
	if !ok || pRatio < 0.5 {
		return fallback
	}
	models := model.GetGroupEnabledModels(group)
	if len(models) == 0 {
		return fallback
	}
	plannerFamily := xjAgentModelFamily(planner)
	type cand struct {
		name  string
		ratio float64
		score float64
	}
	sameFamily := make([]cand, 0, 4)
	otherFamily := make([]cand, 0, 8)
	for _, m := range models {
		m = strings.TrimSpace(m)
		if m == "" || m == planner || !xjAgentModelToolCapable(m) {
			continue
		}
		r, ok, _ := ratio_setting.GetModelRatio(m)
		if !ok || r <= 0 {
			continue
		}
		if xjAgentModelFamily(m) == plannerFamily {
			if r <= pRatio*0.85 && xjAgentModelExecutorQualityOK(m, r, pRatio) {
				sameFamily = append(sameFamily, cand{name: m, ratio: r, score: r})
			}
			continue
		}
		// 跨系列只考虑明显更便宜、且仍具备执行质量的模型，避免为了省一点钱换来能力下降。
		if r <= pRatio*0.35 && r <= 0.9 && xjAgentModelExecutorQualityOK(m, r, pRatio) {
			otherFamily = append(otherFamily, cand{name: m, ratio: r, score: r})
		}
	}
	pick := func(list []cand) *cand {
		var best *cand
		for i := range list {
			if best == nil || list[i].score < best.score {
				best = &list[i]
			}
		}
		return best
	}
	if c := pick(sameFamily); c != nil && c.name != planner {
		return &xjAgentRoute{Planner: planner, Executor: c.name, Reason: "同系列更便宜线路"}
	}
	if c := pick(otherFamily); c != nil && c.name != planner {
		return &xjAgentRoute{Planner: planner, Executor: c.name, Reason: fmt.Sprintf("组内低成本执行模型（价格约为主模型 %.0f%%）", c.ratio/pRatio*100)}
	}
	return fallback
}

// xjAgentModelWeakTier 判断模型名是否属于明显偏弱的小模型档位，不适合作为复杂任务失败后的兜底模型。
func xjAgentModelWeakTier(name string) bool {
	low := strings.ToLower(xjAgentModelFamily(name))
	for _, bad := range []string{"luna", "mini", "nano", "tiny", "small", "lite", "haiku", "air", "free"} {
		if strings.Contains(low, bad) {
			return true
		}
	}
	return false
}

// xjAgentRankFallbackCandidates 对候选兜底模型排序：优先同系列更可靠的线路，其次其他系列中能力接近的模型；
// 价格最多比当前模型贵 50%，避免失败后自动切到远贵于用户选择的模型。免费组不按价格限制。
func xjAgentRankFallbackCandidates(baseModel, group string, models []string, ratioOf func(string) (float64, bool)) []string {
	baseModel = strings.TrimSpace(baseModel)
	if baseModel == "" || len(models) == 0 {
		return nil
	}
	baseRatio, _ := ratioOf(baseModel)
	baseFamily := xjAgentModelFamily(baseModel)
	type cand struct {
		name  string
		ratio float64
		same  bool
	}
	list := make([]cand, 0, 8)
	for _, m := range models {
		m = strings.TrimSpace(m)
		if m == "" || m == baseModel || !xjAgentModelToolCapable(m) {
			continue
		}
		r, ok := ratioOf(m)
		if !ok || r <= 0 {
			continue
		}
		if xjAgentModelWeakTier(m) {
			continue
		}
		same := xjAgentModelFamily(m) == baseFamily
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
		list = append(list, cand{name: m, ratio: r, same: same})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].same != list[j].same {
			return list[i].same
		}
		if list[i].ratio != list[j].ratio {
			return list[i].ratio > list[j].ratio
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

// xjAgentFallbackCandidates 返回当前分组内可用于模型调用失败自动切换的兜底模型列表。
func xjAgentFallbackCandidates(task *model.XjAgentTask, exclude ...string) []string {
	if task == nil || task.Group == "" || task.Group == "provider" {
		return nil
	}
	models := model.GetGroupEnabledModels(task.Group)
	if len(models) == 0 {
		return nil
	}
	ranked := xjAgentRankFallbackCandidates(task.Model, task.Group, models, func(m string) (float64, bool) {
		r, ok, _ := ratio_setting.GetModelRatio(m)
		return r, ok
	})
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
