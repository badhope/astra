package controller

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
)

// ---------- 费用预估 ----------

type astraAgentEstimateData struct {
	Free          bool     `json:"free"`
	EstSteps      int      `json:"est_steps"`
	MaxSteps      int      `json:"max_steps"`
	EstCostCNY    float64  `json:"est_cost_cny"`
	MaxCostCNY    float64  `json:"max_cost_cny"`
	MaxCapCNY     float64  `json:"max_cap_cny"`
	Tools         []string `json:"tools"`
	BalanceCNY    float64  `json:"balance_cny"`
	EnoughBalance bool     `json:"enough_balance"`
	Note          string   `json:"note"`
	Byok          bool     `json:"byok"`
}

type astraAgentPricingItem struct {
	ModelName       string   `json:"model_name"`
	ModelRatio      float64  `json:"model_ratio"`
	ModelPrice      float64  `json:"model_price"`
	CompletionRatio float64  `json:"completion_ratio"`
	QuotaType       int      `json:"quota_type"`
	EnableGroups    []string `json:"enable_groups"`
}

type astraAgentPricingResp struct {
	Data       []astraAgentPricingItem `json:"data"`
	GroupRatio map[string]float64      `json:"group_ratio"`
}

var (
	astraAgentPricingMu     sync.Mutex
	astraAgentPricingCache  *astraAgentPricingResp
	astraAgentPricingCached time.Time
)

func astraAgentFetchPricing() (*astraAgentPricingResp, error) {
	astraAgentPricingMu.Lock()
	defer astraAgentPricingMu.Unlock()
	if astraAgentPricingCache != nil && time.Since(astraAgentPricingCached) < 5*time.Minute {
		return astraAgentPricingCache, nil
	}
	// 优先读取当前线上实例的实时定价，避免 3013 旧代理快照把可用分组误判为不可用
	urls := []string{}
	if astraAgentHTTPBaseOverride != "" {
		urls = []string{strings.TrimRight(astraAgentHTTPBaseOverride, "/") + "/api/pricing"}
	} else {
		urls = []string{astraAgentHTTPBase() + "/api/pricing", "http://127.0.0.1:3013/api/pricing"}
	}
	client := &http.Client{Timeout: 3 * time.Second}
	var lastErr error
	for _, u := range urls {
		resp, err := client.Get(u)
		if err != nil {
			lastErr = err
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if readErr != nil || resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("pricing http %d", resp.StatusCode)
			continue
		}
		var p astraAgentPricingResp
		if err := json.Unmarshal(raw, &p); err != nil {
			lastErr = err
			continue
		}
		astraAgentPricingCache = &p
		astraAgentPricingCached = time.Now()
		return &p, nil
	}
	if astraAgentPricingCache != nil {
		return astraAgentPricingCache, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("pricing unavailable")
	}
	return nil, lastErr
}

var (
	astraAgentComplexRe1 = regexp.MustCompile(`(?i)(调研|研究|分析|报告|PPT|演示文稿|表格|Excel|Word|文档|方案|计划|对比|总结|整理成|生成.*文件|多页|数据清洗|作图|图表)`)
	astraAgentComplexRe2 = regexp.MustCompile(`(?i)(深入调研|先.{0,30}再.{0,30}(写|整理|生成|总结|制作)|分步完成)`)
	// 明确要求在工作区创建/修改文件或运行脚本/测试的任务；普通问答、代码解释不命中。
	astraAgentFileWorkRe = regexp.MustCompile(`(?i)((创建|编写|写入|写到|保存|输出|导出|修改|修复|编辑|实现|生成).{0,40}(文件|脚本|报告|表格|文档|测试|\.(py|csv|json|md|txt|xlsx?|docx?|pptx?|html?|jsx?|tsx?|go|js|ts|yaml|yml|sh)\b)|(运行|执行|跑).{0,16}(测试|脚本|命令|代码|python3\b|pytest\b))`)
)

// ---------- 免费模型熔断 ----------
// 免费模型上游经常出现额度耗尽（403/点数不足）、限流（429）或 503。
// 这里按模型记录连续失败并短暂熔断，避免后续用户继续撞同一个坏上游；成功一次即恢复。
type astraAgentFreeHealthState struct {
	Consecutive  int
	BlockedUntil int64
	LastErr      string
	LastFail     int64
}

var astraAgentJSONMessageRe = regexp.MustCompile(`"message"\s*:\s*"([^"]{1,160})`)

// 从上游错误 JSON/长文案里提炼一句可读原因，避免把整段 JSON 直接展示给用户。
func astraAgentShortModelError(errText string) string {
	s := strings.TrimSpace(errText)
	if m := astraAgentJSONMessageRe.FindStringSubmatch(s); len(m) == 2 && strings.TrimSpace(m[1]) != "" {
		s = strings.TrimSpace(m[1])
	} else if strings.HasPrefix(s, "模型调用失败") {
		if i := strings.Index(s, "）："); i >= 0 {
			s = strings.TrimSpace(s[i+len("）："):])
		}
	}
	if strings.Contains(s, "点数不足") || strings.Contains(strings.ToLower(s), "insufficient") && strings.Contains(strings.ToLower(s), "quota") {
		return "上游免费点数或额度不足"
	}
	if s == "" {
		return "上游调用失败"
	}
	return astraTruncate(s, 60)
}

var (
	astraAgentFreeHealthMu sync.Mutex
	astraAgentFreeHealth   = map[string]*astraAgentFreeHealthState{}
)

func astraAgentFreeModelBlocked(modelName string) (string, bool) {
	modelName = strings.TrimSpace(modelName)
	astraAgentFreeHealthMu.Lock()
	defer astraAgentFreeHealthMu.Unlock()
	h := astraAgentFreeHealth[modelName]
	now := time.Now().Unix()
	if h == nil || h.BlockedUntil <= now {
		return "", false
	}
	wait := (h.BlockedUntil - now + 59) / 60
	if wait < 1 {
		wait = 1
	}
	reason := strings.TrimSpace(h.LastErr)
	if reason == "" {
		reason = "上游调用失败"
	}
	return fmt.Sprintf("该免费模型上游暂时不可用（%s），已熔断约 %d 分钟，请先换一个免费模型", reason, wait), true
}

func astraAgentNoteFreeModelFailure(modelName, group, errText string) {
	if group != "free" {
		return
	}
	modelName = strings.TrimSpace(modelName)
	if modelName == "" {
		return
	}
	lower := strings.ToLower(errText)
	quotaExhausted := strings.Contains(lower, "点数不足") || strings.Contains(lower, "额度不足") ||
		strings.Contains(lower, "余额不足") || strings.Contains(lower, "quota exceeded") ||
		strings.Contains(lower, "insufficient_quota") ||
		(strings.Contains(lower, "403") && (strings.Contains(lower, "quota") || strings.Contains(lower, "forbidden") || strings.Contains(lower, "点数")))
	transient := strings.Contains(lower, "429") || strings.Contains(lower, "503") || strings.Contains(lower, "502") ||
		strings.Contains(lower, "504") || strings.Contains(lower, "no response") || strings.Contains(lower, "timeout") ||
		strings.Contains(lower, "超时") || strings.Contains(lower, "gateway_unavailable") ||
		strings.Contains(lower, "bad gateway") || strings.Contains(lower, "service unavailable") ||
		strings.Contains(lower, "connection reset") || strings.Contains(lower, "eof")
	if !quotaExhausted && !transient {
		return
	}
	now := time.Now().Unix()
	astraAgentFreeHealthMu.Lock()
	defer astraAgentFreeHealthMu.Unlock()
	h := astraAgentFreeHealth[modelName]
	if h == nil {
		h = &astraAgentFreeHealthState{}
		astraAgentFreeHealth[modelName] = h
	}
	h.LastErr = astraAgentShortModelError(errText)
	h.LastFail = now
	if quotaExhausted {
		h.BlockedUntil = now + astraAgentFreeBlockSeconds
		h.Consecutive = 0
		return
	}
	h.Consecutive++
	if h.Consecutive >= 2 {
		h.BlockedUntil = now + astraAgentFreeBlockSeconds
		h.Consecutive = 0
	}
}

func astraAgentNoteFreeModelSuccess(modelName, group string) {
	if group != "free" {
		return
	}
	astraAgentFreeHealthMu.Lock()
	defer astraAgentFreeHealthMu.Unlock()
	delete(astraAgentFreeHealth, strings.TrimSpace(modelName))
}

// 任务要求产出文件，但模型没有成功调用任何写文件或执行类工具就直接 finish 时拦截。
// 这样可以避免模型只输出一句“已完成”就被标记为 done，实际工作区没有任何产物。
func astraAgentPromptNeedsWorkspaceWork(prompt string) bool {
	return astraAgentFileWorkRe.MatchString(prompt)
}

func astraAgentHasProductiveToolStep(steps []astraAgentStep) bool {
	for _, st := range steps {
		switch strings.ToLower(strings.TrimSpace(st.Action)) {
		case "write_file", "apply_patch", "run_python", "run_command", "spawn_subagent", "run_workflow":
			out := strings.TrimSpace(st.Output)
			if out != "" && !strings.HasPrefix(out, "工具执行出错：") {
				return true
			}
		}
	}
	return false
}

func astraAgentFinishBlockedForMissingWork(prompt, mode string, steps []astraAgentStep, artifacts []astraAgentArtifact) bool {
	if len(artifacts) > 0 || !astraAgentPromptNeedsWorkspaceWork(prompt) {
		return false
	}
	if !astraAgentModeAllowsTool(mode, "write_file") && !astraAgentModeAllowsTool(mode, "apply_patch") &&
		!astraAgentModeAllowsTool(mode, "run_python") && !astraAgentModeAllowsTool(mode, "run_command") {
		return false
	}
	return !astraAgentHasProductiveToolStep(steps)
}

func astraAgentEstimateInfo(prompt, modelName, group string) (*astraAgentEstimateData, error) {
	group = strings.TrimSpace(group)
	isFree := group == "free"
	maxSteps := astraAgentPaidMaxSteps
	if isFree {
		maxSteps = astraAgentFreeMaxSteps
	}
	estSteps := 8
	if utf8.RuneCountInString(prompt) >= 100 || astraAgentComplexRe1.MatchString(prompt) {
		estSteps = 12
	}
	if utf8.RuneCountInString(prompt) >= 600 || astraAgentComplexRe2.MatchString(prompt) {
		estSteps = 16
	}
	if estSteps > maxSteps {
		estSteps = maxSteps
	}
	est := &astraAgentEstimateData{
		Free:       isFree,
		EstSteps:   estSteps,
		MaxSteps:   maxSteps,
		MaxCostCNY: astraAgentDefaultMaxCostCNY,
		MaxCapCNY:  astraAgentMaxCostCNY,
		Tools:      astraAgentModeAllowedToolNames(astraAgentModeBuild),
		Note:       "预估基于常见输入输出长度，实际按 tokens 结算；单任务金额上限会强制拦截超额消耗。",
	}
	// 定价服务必须可达，且模型必须真实存在于所选分组（免费组必须显式包含该模型），
	// 不能信任客户端自报 group="free" 来跳过校验。
	pricing, err := astraAgentFetchPricing()
	if err != nil || pricing == nil {
		return nil, fmt.Errorf("定价服务暂时不可用，请稍后重试")
	}
	var item *astraAgentPricingItem
	foundModel := false
	for i := range pricing.Data {
		it := &pricing.Data[i]
		if it.ModelName != modelName {
			continue
		}
		foundModel = true
		allowed := false
		if len(it.EnableGroups) == 0 {
			// 未声明分组限制的模型可用于付费组；免费组必须显式配置，避免误放付费模型。
			allowed = !isFree
		} else {
			for _, g := range it.EnableGroups {
				if g == group {
					allowed = true
					break
				}
			}
		}
		if allowed {
			item = it
			break
		}
	}
	if item == nil {
		if foundModel {
			return nil, fmt.Errorf("当前分组不可用该模型，请重新选择模型或分组")
		}
		return nil, fmt.Errorf("模型不存在或未上架，请重新选择")
	}
	if isFree {
		if gr, ok := pricing.GroupRatio[group]; !ok || gr != 0 {
			return nil, fmt.Errorf("免费分组定价配置异常，请稍后重试或切换付费分组")
		}
		est.EstCostCNY = 0
		return est, nil
	}
	estPerStep := 0.05
	gr := pricing.GroupRatio[group]
	if gr == 0 {
		gr = 1
	}
	if item.QuotaType == 1 || item.ModelPrice > 0 {
		estPerStep = item.ModelPrice * gr * 7.3
	} else {
		inputCNY := item.ModelRatio * 2 * gr * 7.3
		comp := item.CompletionRatio
		if comp <= 0 {
			comp = 1
		}
		// 平均每步按 3800 输入 tokens + 900 输出 tokens 粗估
		estPerStep = (3800.0/1e6)*inputCNY + (900.0/1e6)*inputCNY*comp
	}
	if estPerStep <= 0 {
		estPerStep = 0.05
	}
	estCost := estPerStep * float64(estSteps)
	if estCost < 0.01 {
		estCost = 0.01
	}
	estCost = math.Ceil(estCost*100) / 100
	est.EstCostCNY = estCost
	return est, nil
}

// ---------- 任务令牌 ----------

// astraAgentRouteModelLimits 返回任务令牌允许访问的模型列表（主模型 + 规划/执行分流模型）。
func astraAgentRouteModelLimits(task *model.AstraAgentTask) string {
	if task == nil {
		return ""
	}
	seen := map[string]bool{}
	parts := make([]string, 0, 3)
	add := func(m string) {
		m = strings.TrimSpace(m)
		if m != "" && !seen[m] {
			seen[m] = true
			parts = append(parts, m)
		}
	}
	add(task.Model)
	if r := astraAgentParseRoute(task.RouteJson); r != nil {
		add(r.Planner)
		add(r.Executor)
	}
	// 任务令牌也放行自动兜底候选模型，避免主模型上游故障时切换被令牌模型限制拦截。
	for _, m := range astraAgentFallbackCandidates(task) {
		add(m)
	}
	return strings.Join(parts, ",")
}

func astraAgentCreateTaskTokenWithRemain(task *model.AstraAgentTask, remainQuota int) (*model.Token, error) {
	key, err := common.GenerateKey()
	if err != nil {
		return nil, err
	}
	if remainQuota < 0 {
		remainQuota = 0
	}
	unlimited := false
	if task.Group == "free" {
		// 免费组倍率为 0，正常消耗为 0；保留 1 个配额单位并关闭无限额度，
		// 万一分组/计费配置异常，令牌会 fail-closed 而不是无限白嫖。
		remainQuota = 1
	}
	tok := &model.Token{
		UserId:              task.UserId,
		Key:                 key,
		Status:              1,
		Name:                fmt.Sprintf("astra-agent-%d", task.Id),
		CreatedTime:         common.GetTimestamp(),
		ExpiredTime:         -1,
		UnlimitedQuota:      unlimited,
		RemainQuota:         remainQuota,
		Group:               task.Group,
		ModelLimitsEnabled:  true,
		ModelLimits:         astraAgentRouteModelLimits(task),
		AllowUserQuotaQuery: true,
	}
	if err := tok.Insert(); err != nil {
		return nil, err
	}
	return tok, nil
}

func astraAgentCreateTaskToken(task *model.AstraAgentTask) (*model.Token, error) {
	return astraAgentCreateTaskTokenWithRemain(task, int(task.MaxCostQuota))
}

func astraAgentEnsureTaskToken(task *model.AstraAgentTask) (*model.Token, int64, error) {
	if task.TokenId > 0 {
		if tok, err := model.GetTokenById(task.TokenId); err == nil && tok != nil {
			if want := astraAgentRouteModelLimits(task); want != "" && tok.ModelLimits != want && tok.ModelLimitsEnabled {
				tok.ModelLimits = want
				_ = tok.Update()
			}
			return tok, 0, nil
		}
	}
	remaining := task.MaxCostQuota - task.CostQuota
	if remaining < 0 {
		remaining = 0
	}
	tok, err := astraAgentCreateTaskTokenWithRemain(task, int(remaining))
	if err != nil {
		return nil, task.CostQuota, err
	}
	_ = model.UpdateAstraAgentTask(task.Id, map[string]any{"token_id": tok.Id})
	return tok, task.CostQuota, nil
}

func astraAgentDeleteToken(tokenId int) {
	if tokenId <= 0 {
		return
	}
	if tok, err := model.GetTokenById(tokenId); err == nil && tok != nil {
		_ = tok.Delete()
	}
}
