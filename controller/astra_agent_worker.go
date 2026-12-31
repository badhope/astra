package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
)

const (
	astraAgentQuotaPerCNY        = 68493.0
	astraAgentDefaultMaxCostCNY  = 5.0
	astraAgentMaxCostCNY         = 20.0
	astraAgentFreeMaxSteps       = 20
	astraAgentPaidMaxSteps       = 60
	astraAgentFreeBlockSeconds   = int64(600)
	astraAgentLeaseSeconds       = int64(90)
	astraAgentHeartbeatSeconds   = 5
	astraAgentNoProgressSeconds  = int64(1800)
	astraAgentStepTimeoutSeconds = 45
	astraAgentModelTimeoutSecs   = 90
)

var astraAgentSandboxRoot = astraAgentDefaultSandboxRoot()

const (
	// 沙箱与产物回收的资源上限，避免用户代码通过输出/文件把宿主内存或磁盘打满。
	astraAgentMaxOutputBytes   = 64 << 10
	astraAgentMaxArtifactBytes = 30 << 20
	astraAgentMaxArtifactCount = 20
	astraAgentMaxArtifactTotal = 100 << 20
)

// astraLimitedBuffer 只保留前 limit 字节的输出，超出部分直接丢弃并记录截断标记；
// 防止 run_python 输出无限增长把 Astra 进程内存打满。
type astraLimitedBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (b *astraLimitedBuffer) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.limit <= 0 {
		b.limit = astraAgentMaxOutputBytes
	}
	remain := b.limit - b.buf.Len()
	if remain > 0 {
		if len(p) > remain {
			b.buf.Write(p[:remain])
			b.truncated = true
		} else {
			b.buf.Write(p)
		}
	} else {
		b.truncated = true
	}
	// 返回原始长度，让 os/exec 的复制 goroutine 继续排空管道，而不是因短写反复重试。
	return len(p), nil
}

func (b *astraLimitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.truncated {
		return b.buf.String() + "\n[输出过长，已截断]"
	}
	return b.buf.String()
}

type astraAgentCancel struct {
	cancel context.CancelFunc
}

var (
	astraAgentMu         sync.Mutex
	astraAgentCancels    = map[int]*astraAgentCancel{}
	astraAgentWorkerOnce sync.Once
	astraAgentWorkerID   string

	// P16：Worker 优雅下线状态（停止领取新任务 → 等待运行中任务 → 主动注销记录）。
	astraAgentDraining     atomic.Bool
	astraAgentLoopMu       sync.Mutex
	astraAgentLoopStop     chan struct{}
	astraAgentLoopDone     chan struct{}
	astraAgentStopOnce     sync.Once
	astraAgentActiveTaskMu sync.Mutex
	astraAgentActiveTasks  int
)

func astraAgentCancelLocal(id int) {
	astraAgentMu.Lock()
	if cc := astraAgentCancels[id]; cc != nil {
		cc.cancel()
	}
	astraAgentMu.Unlock()
}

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

// ---------- 调度器（独立 worker + DB 队列 + 并发限制） ----------

func StartAstraAgentWorker() {
	astraAgentWorkerOnce.Do(func() {
		_ = os.MkdirAll(astraAgentSandboxRoot, 0o711)
		_ = os.Chmod(astraAgentSandboxRoot, 0o711)
		astraAgentPrepareCacheRoot()
		host, _ := os.Hostname()
		if custom := strings.TrimSpace(common.AgentEnv("ASTRA_AGENT_WORKER_NAME")); custom != "" {
			host = custom
		}
		astraAgentWorkerID = fmt.Sprintf("%s-%d-%d", host, os.Getpid(), time.Now().UnixNano()%1000000)
		astraAgentInitExtensions()
		astraAgentHeartbeatWorker(time.Now().Unix())
		stopCh := make(chan struct{})
		doneCh := make(chan struct{})
		astraAgentLoopMu.Lock()
		astraAgentLoopStop = stopCh
		astraAgentLoopDone = doneCh
		astraAgentLoopMu.Unlock()
		go astraAgentDispatchLoop(stopCh, doneCh)
		go astraAgentResumeP7Work()
		go astraAgentStartP8Workers()
		common.SysLog("astra agent worker started: " + astraAgentWorkerID)
	})
}

// BeginAstraAgentWorkerDrain 进入 drain 状态：调度循环停止领取新任务，但继续心跳直到 Stop。
func BeginAstraAgentWorkerDrain() {
	astraAgentDraining.Store(true)
}

// astraAgentStartTrackedTask 跟踪运行中的任务 goroutine，供优雅下线等待。
func astraAgentStartTrackedTask(fn func()) {
	if fn == nil {
		return
	}
	astraAgentActiveTaskMu.Lock()
	astraAgentActiveTasks++
	astraAgentActiveTaskMu.Unlock()
	go func() {
		defer func() {
			astraAgentActiveTaskMu.Lock()
			if astraAgentActiveTasks > 0 {
				astraAgentActiveTasks--
			}
			astraAgentActiveTaskMu.Unlock()
		}()
		fn()
	}()
}

func astraAgentActiveTaskCount() int {
	astraAgentActiveTaskMu.Lock()
	defer astraAgentActiveTaskMu.Unlock()
	return astraAgentActiveTasks
}

// StopAstraAgentWorker 优雅下线：停止领取新任务，等待运行中任务直到 ctx 截止（期间继续心跳），
// 最后主动注销 Worker 记录，避免蓝绿发布/重启遗留 7 天失联 Worker 与持续告警。
func StopAstraAgentWorker(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	astraAgentDraining.Store(true)
	astraAgentLoopMu.Lock()
	stopCh, doneCh := astraAgentLoopStop, astraAgentLoopDone
	astraAgentLoopMu.Unlock()
	if stopCh == nil {
		return
	}
	astraAgentStopOnce.Do(func() {
		close(stopCh)
		if doneCh != nil {
			select {
			case <-doneCh:
			case <-ctx.Done():
				common.SysError("astra agent worker dispatch loop stop timeout")
			}
		}
		lastHB := int64(0)
		for {
			active := astraAgentActiveTaskCount()
			if active == 0 {
				common.SysLog("astra agent worker drain complete: " + astraAgentWorkerID)
				break
			}
			if ctx.Err() != nil {
				common.SysError(fmt.Sprintf("astra agent worker drain timeout with %d running task(s)", active))
				break
			}
			now := time.Now().Unix()
			if now-lastHB >= 5 {
				astraAgentHeartbeatWorker(now)
				lastHB = now
			}
			select {
			case <-ctx.Done():
			case <-time.After(200 * time.Millisecond):
			}
		}
		if astraAgentWorkerID != "" {
			if err := model.DeleteAstraAgentWorker(astraAgentWorkerID); err != nil {
				common.SysError("astra agent worker unregister failed: " + err.Error())
			} else {
				common.SysLog("astra agent worker unregistered: " + astraAgentWorkerID)
			}
		}
	})
}

func astraAgentDispatchLoop(stopCh <-chan struct{}, doneCh chan<- struct{}) {
	defer close(doneCh)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	lastHB := int64(0)
	lastPrune := int64(0)
	lastAlert := int64(0)
	lastCacheTrim := int64(0)
	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			now := time.Now().Unix()
			if now-lastHB >= 5 {
				astraAgentHeartbeatWorker(now)
				lastHB = now
			}
			if now-lastPrune >= 60 {
				_ = model.PruneAstraAgentWorkers(now - astraAgentWorkerRetentionSeconds())
				lastPrune = now
			}
			if now-lastCacheTrim >= 6*3600 {
				lastCacheTrim = now
				go func() {
					if removed, err := astraAgentTrimDependencyCaches(time.Now()); err == nil && removed > 0 {
						common.SysLog(fmt.Sprintf("astra agent dependency caches trimmed: %d bytes", removed))
					}
				}()
			}
			if astraAgentDraining.Load() {
				continue
			}
			if now-lastAlert >= astraAgentAlertEvalSeconds() && astraAgentAlertEvalRunning.CompareAndSwap(false, true) {
				lastAlert = now
				go func(t int64) {
					defer astraAgentAlertEvalRunning.Store(false)
					astraAgentEvaluateQueueAlerts(t)
				}(now)
			}
			astraAgentDispatchOnce()
		}
	}
}

func astraAgentDispatchOnce() {
	now := time.Now().Unix()
	if last := astraAgentLastWorkspaceSweep.Load(); now-last >= 600 && astraAgentLastWorkspaceSweep.CompareAndSwap(last, now) {
		astraAgentSweepTerminalWorkspaces(now)
	}
	_, failed, err := model.RecoverExpiredAstraAgentTasks(now)
	if err == nil {
		for _, t := range failed {
			// 保留终态工作区 1 小时：超时/中断导致 failed 的任务仍可由用户手动断点续跑，
			// 之后由 astraAgentSweepTerminalWorkspaces 统一回收。
			astraAgentDeleteToken(t.TokenId)
		}
	}
	// 每个 Worker 每个调度 tick 最多领取 1 个任务：多实例并行时避免单个 Worker 在同一 tick
	// 抢空全局并发槽，让各在线 Worker 都能分担任务；单实例下 3 个并发槽会在约 3 秒内依次填满。
	if maxTasks := astraAgentWorkerMaxTasks(); maxTasks > 0 {
		if own, ownErr := model.CountRunningAstraAgentTasksByWorker(astraAgentWorkerID); ownErr == nil && own >= int64(maxTasks) {
			return
		}
	}
	now = time.Now().Unix()
	leaseUntil := now + astraAgentLeaseSeconds
	paidRunning, _ := model.CountRunningAstraAgentTasksByPriority(1)
	freeRunning, _ := model.CountRunningAstraAgentTasksByPriority(0)
	totalRunning := paidRunning + freeRunning
	totalLimit := int64(astraAgentTotalConcurrencyLimit())
	paidLimit := int64(astraAgentPaidConcurrencyLimit())
	freeLimit := int64(astraAgentFreeConcurrencyLimit())
	if totalRunning < totalLimit && paidRunning < paidLimit {
		if task, e := model.ClaimNextAstraAgentTask(1, astraAgentWorkerID, now, leaseUntil); e == nil && task != nil {
			taskId, userId := task.Id, task.UserId
			astraAgentStartTrackedTask(func() { astraRunAgentTask(taskId, userId, astraAgentWorkerID) })
			return
		}
	}
	paidQueued, _ := model.CountQueuedAstraAgentTasksByPriority(1)
	if paidQueued == 0 && totalRunning < totalLimit && freeRunning < freeLimit {
		if task, e := model.ClaimNextAstraAgentTask(0, astraAgentWorkerID, now, leaseUntil); e == nil && task != nil {
			taskId, userId := task.Id, task.UserId
			astraAgentStartTrackedTask(func() { astraRunAgentTask(taskId, userId, astraAgentWorkerID) })
		}
	}
}

var astraAgentLastWorkspaceSweep atomic.Int64

// astraAgentSweepTerminalWorkspaces 定时清理已结束/已删除任务遗留的工作区，避免长期占磁盘。
func astraAgentSweepTerminalWorkspaces(now int64) {
	entries, err := os.ReadDir(astraAgentSandboxRoot)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if strings.HasPrefix(e.Name(), "astra-sub-") {
			// 子 Agent 隔离工作区：正常情况下子任务结束即删除，异常退出遗留的目录 6 小时后回收。
			if info, err := e.Info(); err == nil && now-info.ModTime().Unix() >= 6*3600 {
				_ = os.RemoveAll(filepath.Join(astraAgentSandboxRoot, e.Name()))
			}
			continue
		}
		if !astraAgentWorkspaceNameRe.MatchString(e.Name()) {
			continue
		}
		var taskId int
		if _, err := fmt.Sscanf(e.Name(), "task-%d-", &taskId); err != nil || taskId <= 0 {
			continue
		}
		t, err := model.GetAstraAgentTaskById(taskId)
		if err != nil {
			continue
		}
		info, _ := e.Info()
		mod := now
		if info != nil {
			mod = info.ModTime().Unix()
		}
		shouldRemove := false
		if t == nil {
			shouldRemove = now-mod >= 3600
		} else {
			terminal := t.Status == "done" || t.Status == "failed" || t.Status == "stopped"
			if terminal && ((t.FinishedAt > 0 && now-t.FinishedAt >= 3600) || (t.FinishedAt == 0 && now-mod >= 3600)) {
				shouldRemove = true
			}
		}
		if shouldRemove {
			astraAgentRemoveWorkspace(taskId, e.Name())
		}
	}
}

// ---------- worker 执行 ----------

func astraRunAgentTask(taskId, userId int, workerId string) {
	ctx, cancel := context.WithCancel(context.Background())
	astraAgentMu.Lock()
	astraAgentCancels[taskId] = &astraAgentCancel{cancel: cancel}
	astraAgentMu.Unlock()
	defer func() {
		cancel()
		astraAgentMu.Lock()
		delete(astraAgentCancels, taskId)
		astraAgentMu.Unlock()
	}()

	task, err := model.GetAstraAgentTaskById(taskId)
	if err != nil || task == nil {
		return
	}
	if task.Status != "running" || task.WorkerId != workerId {
		return
	}

	steps := []astraAgentStep{}
	if task.StepsJson != "" {
		_ = json.Unmarshal([]byte(task.StepsJson), &steps)
	}
	allArtifacts := []astraAgentArtifact{}
	if task.ArtifactsJson != "" {
		_ = json.Unmarshal([]byte(task.ArtifactsJson), &allArtifacts)
	}
	plan := astraAgentParsePlanItems(task.PlanJson)
	onPlan := func(items []astraAgentPlanItem) {
		plan = items
		now := common.GetTimestamp()
		ok, err := model.UpdateAstraAgentTaskOwned(taskId, workerId, map[string]any{
			"plan_json":        astraAgentPlanJSON(items),
			"updated_at":       now,
			"last_progress_at": now,
		})
		if err == nil && ok {
			astraAgentEventPublish(taskId)
			astraTraceEvent(taskId, "plan_updated", map[string]any{"plan": items}, 0)
		}
	}

	workspaceDir, wsErr := astraAgentEnsureWorkspace(task)
	if wsErr != nil {
		astraAgentFinishOwned(taskId, workerId, "failed", "", "初始化任务工作区失败："+wsErr.Error(), steps, allArtifacts, task.CostQuota, 0)
		return
	}
	defer astraAgentStopAllBgForTask(taskId, workspaceDir)
	if atts := astraAgentTaskAttachments(task); len(atts) > 0 {
		savedAtts, attErr := astraAgentMaterializeAttachments(workspaceDir, atts)
		if len(savedAtts) > 0 {
			astraTraceEvent(taskId, "attachments_saved", map[string]any{"files": savedAtts}, 0)
		}
		if attErr != nil {
			common.SysError("astra agent materialize attachments failed: " + attErr.Error())
			astraTraceEvent(taskId, "attachments_error", map[string]any{"error": astraTruncate(attErr.Error(), 500)}, 0)
		}
	}
	initialLabel := "任务开始"
	if len(steps) > 0 {
		initialLabel = "继续执行前"
	}
	if cp, e := astraAgentCreateCheckpoint(taskId, workspaceDir, len(steps), "start", initialLabel, true); e == nil && cp != nil {
		astraTraceEvent(taskId, "checkpoint_created", map[string]any{
			"checkpoint_id": cp.Id, "step": len(steps), "action": "start", "files": len(cp.Files),
		}, 0)
	} else if e != nil {
		common.SysError("astra agent initial checkpoint failed: " + e.Error())
	}
	defer func() {
		latest, e := model.GetAstraAgentTaskById(taskId)
		if e == nil && latest != nil && (latest.Status == "done" || latest.Status == "failed" || latest.Status == "stopped") {
			stopCtx, stopCancel := context.WithTimeout(context.Background(), 3*time.Second)
			_, _ = astraAgentRunHooksForTask(stopCtx, taskId, workspaceDir, latest.TrustedHooksDigest, "Stop", map[string]any{
				"task_id": taskId, "status": latest.Status, "result": astraTruncate(latest.Result, 500),
			})
			stopCancel()
			// 模块 11：保留终态工作区，交给 astraAgentSweepTerminalWorkspaces 在 1 小时后回收；
			// 这样用户可以对失败/已停止任务执行「断点续跑」，接着使用原工作区里的文件。
		}
	}()

	mode := astraAgentTaskPermissionMode(task)
	systemPrompt := astraAgentBuildSystemPrompt(userId, workspaceDir, mode, task.ProjectId, task.Prompt)
	if task.GoalMode {
		systemPrompt += astraAgentGoalPrompt(task)
	}
	messages := astraAgentBuildStepMessages(task, steps, systemPrompt)
	astraTraceEvent(taskId, "task_started", map[string]any{
		"model": task.Model, "mode": mode, "resume_count": task.ResumeCount, "steps_existing": len(steps),
	}, 0)

	providerMode := task.Group == "provider"
	localBilling := !providerMode && task.Group != "free"
	provBase, provKey := "", ""
	var tok *model.Token
	baseCost := task.CostQuota
	if providerMode {
		b, k, pc, perr := astraProviderLoadConfig(userId)
		if perr != nil || pc == nil {
			msg := "未配置模型接入或 API Key 无法读取，请在模型接入中重新填写"
			if perr != nil {
				msg = perr.Error()
			}
			astraAgentFinishOwned(taskId, workerId, "failed", "", msg, steps, allArtifacts, task.CostQuota, 0)
			return
		}
		provBase, provKey = b, k
		if strings.TrimSpace(task.Model) == "" {
			task.Model = pc.Model
		}
		tok = &model.Token{}
		baseCost = 0
	} else {
		var terr error
		tok, baseCost, terr = astraAgentEnsureTaskToken(task)
		if terr != nil {
			astraAgentFinishOwned(taskId, workerId, "failed", "", "创建任务令牌失败", steps, allArtifacts, task.CostQuota, 0)
			return
		}
	}

	var lastProgress atomic.Int64
	if task.LastProgressAt > 0 {
		lastProgress.Store(task.LastProgressAt)
	} else {
		lastProgress.Store(time.Now().Unix())
	}
	var noProgress atomic.Bool
	hbStop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(astraAgentHeartbeatSeconds * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-hbStop:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				now := time.Now().Unix()
				ok, err := model.HeartbeatAstraAgentTask(taskId, workerId, now, now+astraAgentLeaseSeconds)
				if err == nil && !ok {
					cancel()
					return
				}
				if lp := lastProgress.Load(); lp > 0 && now-lp >= astraAgentNoProgressSeconds {
					noProgress.Store(true)
					cancel()
					return
				}
			}
		}
	}()
	defer close(hbStop)

	lastCost := task.CostQuota
	tokenCost := func() int64 {
		if providerMode {
			return 0
		}
		used := int64(0)
		if fresh, e := model.GetTokenById(tok.Id); e == nil && fresh != nil {
			used = int64(fresh.UsedQuota)
		}
		if logged := model.SumConsumeQuotaByTokenId(tok.Id); logged > used {
			used = logged
		}
		cost := baseCost + used
		if cost < lastCost {
			cost = lastCost
		}
		lastCost = cost
		return cost
	}

	persist := func(cost int64) bool {
		now := common.GetTimestamp()
		sb, _ := json.Marshal(steps)
		ab, _ := json.Marshal(allArtifacts)
		q, _ := model.GetUserQuota(userId, true)
		fields := map[string]any{
			"steps_json":       string(sb),
			"artifacts_json":   string(ab),
			"plan_json":        astraAgentPlanJSON(plan),
			"step_count":       len(steps),
			"quota_after":      int64(q),
			"cost_quota":       cost,
			"updated_at":       now,
			"last_progress_at": now,
			"lease_until":      now + astraAgentLeaseSeconds,
			"heartbeat_at":     now,
		}
		ok, err := model.UpdateAstraAgentTaskOwned(taskId, workerId, fields)
		if err != nil {
			common.SysError("astra agent persist error: " + err.Error())
		}
		return ok && err == nil
	}

	requeueNoProgress := func() {
		latest, _ := model.GetAstraAgentTaskById(taskId)
		if latest == nil || latest.Status != "running" || latest.WorkerId != workerId {
			return
		}
		now := common.GetTimestamp()
		if latest.ResumeCount < 1 {
			ok, _ := model.UpdateAstraAgentTaskOwned(taskId, workerId, map[string]any{
				"status":           "queued",
				"resume_count":     latest.ResumeCount + 1,
				"worker_id":        "",
				"lease_until":      0,
				"error":            "长时间没有新进展，系统正在从断点续跑",
				"updated_at":       now,
				"last_progress_at": now,
			})
			if ok {
				return
			}
		}
		astraAgentFinishOwned(taskId, workerId, "failed", "", "长时间没有新进展，且自动续跑次数已用完，请重新发起", steps, allArtifacts, tokenCost(), 0)
		astraAgentDeleteToken(tok.Id)
	}

	// SessionStart / UserPromptSubmit hooks：只在首次进入任务时触发，审批续跑不重复触发。
	if len(steps) == 0 && strings.TrimSpace(task.PendingApprovalJson) == "" {
		if blocked, msg := astraAgentRunHooksForTask(ctx, taskId, workspaceDir, task.TrustedHooksDigest, "SessionStart", map[string]any{"task_id": taskId, "prompt": task.Prompt}); blocked {
			if astraAgentFinishOwned(taskId, workerId, "failed", "", msg, steps, allArtifacts, tokenCost(), 0) {
				astraAgentDeleteToken(tok.Id)
			}
			return
		}
		if blocked, msg := astraAgentRunHooksForTask(ctx, taskId, workspaceDir, task.TrustedHooksDigest, "UserPromptSubmit", map[string]any{"task_id": taskId, "prompt": task.Prompt}); blocked {
			if astraAgentFinishOwned(taskId, workerId, "failed", "", msg, steps, allArtifacts, tokenCost(), 0) {
				astraAgentDeleteToken(tok.Id)
			}
			return
		}
	}

	// 审批或提问后的断点续跑：审批决定执行/拒绝工具；问题回答则把回答作为工具结果写回步骤并继续。
	if pa := astraAgentPendingApprovalFromTask(task); pa != nil && (pa.Decision == "approved" || pa.Decision == "denied" || pa.Decision == "answered") {
		stepNo := len(steps) + 1
		if pa.Step > 0 {
			stepNo = pa.Step
		}
		action := strings.ToLower(strings.TrimSpace(pa.Action))
		st := astraAgentStep{
			Index:            stepNo,
			Model:            task.Model,
			Thought:          pa.Thought,
			Action:           action,
			Input:            astraTruncate(pa.Input, 4000),
			DurationMs:       pa.DurationMs,
			PromptTokens:     pa.PromptTokens,
			CompletionTokens: pa.CompletionTokens,
			CachedTokens:     pa.CachedTokens,
			At:               common.GetTimestamp(),
		}
		if pa.Kind == "question" || action == "ask_user_question" {
			answer := strings.TrimSpace(pa.Answer)
			if answer == "" {
				answer = "（用户未填写文字回答）"
			}
			st.Output = astraTruncate("用户回答：\n"+answer, 3000)
			steps = append(steps, st)
			lastProgress.Store(time.Now().Unix())
			astraTraceEvent(taskId, "question_answered", map[string]any{"step": stepNo, "answer": astraTruncate(answer, 500)}, st.DurationMs)
			astraTraceEvent(taskId, "step", map[string]any{"index": stepNo, "action": action, "output_chars": len(st.Output), "error": false, "thought": st.Thought}, st.DurationMs)
			cost := tokenCost()
			q, _ := model.GetUserQuota(userId, true)
			sb, _ := json.Marshal(steps)
			ab, _ := json.Marshal(allArtifacts)
			now := common.GetTimestamp()
			ok, err := model.UpdateAstraAgentTaskOwned(taskId, workerId, map[string]any{
				"steps_json":            string(sb),
				"artifacts_json":        string(ab),
				"plan_json":             astraAgentPlanJSON(plan),
				"step_count":            len(steps),
				"pending_approval_json": "",
				"quota_after":           int64(q),
				"cost_quota":            cost,
				"updated_at":            now,
				"last_progress_at":      now,
				"lease_until":           now + astraAgentLeaseSeconds,
				"heartbeat_at":          now,
			})
			if err != nil || !ok {
				return
			}
			astraAgentEventPublish(taskId)
			messages = astraAgentBuildStepMessages(task, steps, systemPrompt)
		} else {
			var out string
			var newArts []astraAgentArtifact
			var execErr error
			if pa.Decision == "approved" {
				if !astraAgentModeAllowsTool(mode, action) {
					execErr = fmt.Errorf("当前权限模式 %s 不允许使用工具 %s", mode, action)
				} else {
					tc := &astraAgentToolCall{Action: action, Input: pa.Input, Thought: pa.Thought, Name: pa.Name, Content: pa.Content}
					out, newArts, execErr = astraAgentExecuteTool(astraAgentToolEnv{
						Ctx: ctx, TaskID: taskId, UserID: userId, WorkspaceDir: workspaceDir, Step: stepNo,
						TokenKey: tok.Key, ModelName: task.Model, Group: task.Group, ProviderBaseURL: provBase, ProviderAPIKey: provKey,
						PermissionMode: mode, TrustedHooksDigest: task.TrustedHooksDigest, OnPlan: onPlan,
					}, action, pa.Input, tc)
					allArtifacts = astraAgentMergeArtifacts(allArtifacts, newArts)
				}
			} else {
				execErr = fmt.Errorf("用户拒绝执行该工具调用（%s）。请换一种不需要该操作的方式完成任务，或直接说明无法完成。", action)
			}
			if execErr != nil {
				out = "工具执行出错：" + execErr.Error()
			}
			st.Output = astraTruncate(strings.TrimSpace(out), 3000)
			if action == "read_image" && execErr == nil {
				st.Images = astraAgentReadImageRefs(taskId, workspaceDir, pa.Input)
			}
			steps = append(steps, st)
			lastProgress.Store(time.Now().Unix())
			astraTraceEvent(taskId, "approval_resumed", map[string]any{"action": action, "decision": pa.Decision, "step": stepNo}, st.DurationMs)
			astraTraceEvent(taskId, "step", map[string]any{"index": stepNo, "action": action, "output_chars": len(st.Output), "error": execErr != nil, "thought": st.Thought}, st.DurationMs)
			cost := tokenCost()
			q, _ := model.GetUserQuota(userId, true)
			sb, _ := json.Marshal(steps)
			ab, _ := json.Marshal(allArtifacts)
			now := common.GetTimestamp()
			ok, err := model.UpdateAstraAgentTaskOwned(taskId, workerId, map[string]any{
				"steps_json":            string(sb),
				"artifacts_json":        string(ab),
				"plan_json":             astraAgentPlanJSON(plan),
				"step_count":            len(steps),
				"pending_approval_json": "",
				"quota_after":           int64(q),
				"cost_quota":            cost,
				"updated_at":            now,
				"last_progress_at":      now,
				"lease_until":           now + astraAgentLeaseSeconds,
				"heartbeat_at":          now,
			})
			if err != nil || !ok {
				return
			}
			astraAgentEventPublish(taskId)
			messages = astraAgentBuildStepMessages(task, steps, systemPrompt)
		}
	}

	maxSteps := task.MaxSteps
	if maxSteps <= 0 {
		if task.Group == "free" {
			maxSteps = astraAgentFreeMaxSteps
		} else {
			maxSteps = astraAgentPaidMaxSteps
		}
	}
	route := astraAgentParseRoute(task.RouteJson)
	if route == nil || route.Planner == "" {
		route = &astraAgentRoute{Planner: task.Model, Executor: task.Model}
	}
	if route.Executor == "" {
		route.Executor = route.Planner
	}
	useSmartRoute := !providerMode && task.Group != "free" && route.Executor != "" && route.Executor != route.Planner && route.Planner != ""
	forcePlanner := useSmartRoute
	executorBroken := false
	activeSingleModel := task.Model
	modelFallbackCandidates := []string{}
	if !providerMode {
		modelFallbackCandidates = astraAgentFallbackCandidates(task, task.Model, route.Planner, route.Executor)
	}
	loopGuard := &astraAgentLoopGuard{}
	loopNudge := ""
	loopStopReason := ""
	failLoop := func(reason string) {
		fc := tokenCost()
		if astraAgentFinishOwned(taskId, workerId, "failed", "", reason, steps, allArtifacts, fc, 0) {
			astraAgentDeleteToken(tok.Id)
		}
	}
	verificationPassed := task.GoalMode && strings.EqualFold(task.GoalStatus, "passed")
	for step := len(steps); step < maxSteps; step++ {
		if ctx.Err() != nil {
			if noProgress.Load() {
				requeueNoProgress()
			}
			return
		}
		if localBilling {
			q, _ := model.GetUserQuota(userId, true)
			if q <= 0 {
				finishCost := tokenCost()
				if astraAgentFinishOwned(taskId, workerId, "failed", "", "余额不足，Agent 已停止", steps, allArtifacts, finishCost, int64(q)) {
					astraAgentDeleteToken(tok.Id)
				}
				return
			}
			if task.MaxCostQuota > 0 && tokenCost() >= task.MaxCostQuota {
				finishCost := tokenCost()
				msg := fmt.Sprintf("已达到单任务金额上限 ¥%.2f，任务已停止", float64(task.MaxCostQuota)/astraAgentQuotaPerCNY)
				if astraAgentFinishOwned(taskId, workerId, "failed", "", msg, steps, allArtifacts, finishCost, int64(q)) {
					astraAgentDeleteToken(tok.Id)
				}
				return
			}
		}
		// 运行中追加要求（steering）：API 会把新要求追加进 prompt 的【用户追加要求】段，
		// 这里每一步开始前轻量检查一次，有变化就重建上下文，让模型下一步立刻看到并纠偏。
		if latestTask, e := model.GetAstraAgentTaskById(taskId); e == nil && latestTask != nil && latestTask.Prompt != task.Prompt {
			oldPrompt := task.Prompt
			task.Prompt = latestTask.Prompt
			messages = astraAgentBuildStepMessages(task, steps, systemPrompt)
			if strings.HasPrefix(latestTask.Prompt, oldPrompt) {
				added := strings.TrimSpace(strings.TrimPrefix(latestTask.Prompt, oldPrompt))
				astraTraceEvent(taskId, "steer_applied", map[string]any{"step": step + 1, "prompt": astraTruncate(added, 500)}, 0)
			}
		}
		if astraAgentMessagesChars(messages) > astraAgentMaxContextChars {
			messages = astraAgentBuildStepMessages(task, steps, systemPrompt)
		}
		started := time.Now()
		costBeforeCall := tokenCost()
		// 规划/执行模型分流：首步和每 6 步由强模型规划复盘，其余步骤用便宜执行模型；
		// 执行模型失败时自动回退到规划模型，并在后续步骤固定使用规划模型。
		usePlannerCall := providerMode || !useSmartRoute || forcePlanner || executorBroken
		if useSmartRoute && !usePlannerCall && step > 0 && step%6 == 0 {
			usePlannerCall = true
			forcePlanner = true
		}
		callModel := activeSingleModel
		if useSmartRoute {
			if usePlannerCall {
				callModel = route.Planner
			} else {
				callModel = route.Executor
			}
		}
		streamCtx := astraAgentWithModelStream(ctx, taskId, step+1)
		var resp *astraAgentModelResponse
		var err error
		if providerMode {
			resp, err = astraAgentCallProviderModel(streamCtx, provBase, provKey, task.Model, mode, messages)
		} else {
			resp, err = astraAgentCallModel(streamCtx, tok.Key, callModel, task.Group, mode, messages)
		}
		// 模型自动兜底：执行模型失败先回退规划模型；规划模型/单模型仍失败时，
		// 从同分组候选池按同系列优先、能力接近原则自动切换，并把切换结果用于后续步骤。
		if err != nil && !providerMode && ctx.Err() == nil && astraAgentModelFallbackAllowed(err) {
			origErr := err
			origModel := callModel
			tried := map[string]bool{callModel: true}
			if useSmartRoute && callModel != route.Planner {
				tried[route.Planner] = true
				if resp2, err2 := astraAgentCallModel(streamCtx, tok.Key, route.Planner, task.Group, mode, messages); err2 == nil {
					astraTraceEvent(taskId, "model_fallback", map[string]any{
						"step": step + 1, "from": origModel, "to": route.Planner, "scope": "executor", "error": astraTruncate(origErr.Error(), 300),
					}, time.Since(started).Milliseconds())
					resp = resp2
					err = nil
					callModel = route.Planner
					executorBroken = true
					activeSingleModel = route.Planner
				}
			}
			if err != nil {
				for _, cand := range modelFallbackCandidates {
					if cand == "" || tried[cand] {
						continue
					}
					tried[cand] = true
					if resp3, err3 := astraAgentCallModel(streamCtx, tok.Key, cand, task.Group, mode, messages); err3 == nil {
						astraTraceEvent(taskId, "model_fallback", map[string]any{
							"step": step + 1, "from": origModel, "to": cand, "error": astraTruncate(origErr.Error(), 300),
						}, time.Since(started).Milliseconds())
						resp = resp3
						err = nil
						if useSmartRoute {
							if usePlannerCall {
								route.Planner = cand
							} else {
								route.Executor = cand
								executorBroken = false
							}
							if rj := astraAgentRouteJSON(route); rj != "" {
								task.RouteJson = rj
								_ = model.UpdateAstraAgentTask(taskId, map[string]any{"route_json": rj})
							}
						} else {
							activeSingleModel = cand
						}
						callModel = cand
						break
					}
				}
			}
		}
		callDur := time.Since(started).Milliseconds()
		if err != nil {
			astraTraceEvent(taskId, "model_error", map[string]any{"error": astraTruncate(err.Error(), 500), "step": step + 1, "model": callModel}, callDur)
			if noProgress.Load() {
				requeueNoProgress()
				return
			}
			if ctx.Err() != nil {
				return
			}
			msg := err.Error()
			if task.Group == "free" {
				msg = "免费模型上游调用失败：" + astraAgentShortModelError(msg)
			}
			if strings.Contains(strings.ToLower(msg), "token quota is not enough") || strings.Contains(strings.ToLower(msg), "insufficient") {
				if localBilling {
					msg = fmt.Sprintf("已达到单任务金额上限或余额不足（上限 ¥%.2f），任务已停止", float64(task.MaxCostQuota)/astraAgentQuotaPerCNY)
				}
			}
			fc := tokenCost()
			if astraAgentFinishOwned(taskId, workerId, "failed", "", msg, steps, allArtifacts, fc, 0) {
				astraAgentDeleteToken(tok.Id)
			}
			return
		}
		if useSmartRoute && callModel == route.Planner {
			forcePlanner = false
		}
		astraTraceEvent(taskId, "model_call", map[string]any{
			"step": step + 1, "model": callModel, "prompt_tokens": resp.Usage.PromptTokens,
			"completion_tokens": resp.Usage.CompletionTokens, "cached_tokens": resp.Usage.CachedTokens,
			"tool_calls": len(resp.ToolCalls), "content_chars": len(resp.Content),
		}, callDur)
		// 单次回复多个原生工具调用：全部合法、无需审批且不超步数时批量执行；
		// 彼此独立的只读工具并发跑，写入/执行类按顺序跑，结果一次性回填。
		if len(resp.ToolCalls) > 1 && step+len(resp.ToolCalls) <= maxSteps {
			type astraBatchCall struct {
				nc     astraAgentNativeToolCall
				tc     *astraAgentToolCall
				action string
				input  string
			}
			batch := make([]astraBatchCall, 0, len(resp.ToolCalls))
			allParallelSafe := true
			okBatch := true
			for _, nc := range resp.ToolCalls {
				bcConv, bcErr := astraAgentNativeToolToCall(nc)
				if bcErr != nil {
					okBatch = false
					break
				}
				a := strings.ToLower(strings.TrimSpace(bcConv.Action))
				if a == "finish" || a == "ask_user_question" || !astraAgentModeAllowsTool(mode, a) || astraAgentCallNeedsApproval(mode, workspaceDir, task, a, astraAgentInputString(bcConv.Input)) {
					okBatch = false
					break
				}
				spec, ok := astraAgentToolSpecByName(a)
				if !ok {
					okBatch = false
					break
				}
				if spec.Permission != "read" && a != "spawn_subagent" {
					allParallelSafe = false
				}
				batch = append(batch, astraBatchCall{nc: nc, tc: bcConv, action: a, input: astraAgentInputString(bcConv.Input)})
			}
			if okBatch && len(batch) > 1 {
				type astraBatchResult struct {
					out  string
					arts []astraAgentArtifact
					err  error
				}
				results := make([]astraBatchResult, len(batch))
				runOne := func(i int) {
					bc := batch[i]
					bc.tc.Thought = astraTruncate(resp.Reasoning, 600)
					if bc.tc.Thought == "" {
						bc.tc.Thought = "调用工具 " + bc.nc.Name
					}
					results[i].out, results[i].arts, results[i].err = astraAgentExecuteTool(astraAgentToolEnv{
						Ctx: ctx, TaskID: taskId, UserID: userId, WorkspaceDir: workspaceDir, Step: step + 1 + i,
						TokenKey: tok.Key, ModelName: task.Model, Group: task.Group, ProviderBaseURL: provBase, ProviderAPIKey: provKey,
						PermissionMode: mode, TrustedHooksDigest: task.TrustedHooksDigest, OnPlan: onPlan,
					}, bc.action, bc.input, bc.tc)
				}
				if allParallelSafe {
					var wg sync.WaitGroup
					for i := range batch {
						wg.Add(1)
						go func(idx int) {
							defer wg.Done()
							runOne(idx)
						}(i)
					}
					wg.Wait()
				} else {
					for i := range batch {
						runOne(i)
					}
				}
				tcs := make([]map[string]any, 0, len(batch))
				toolMsgs := make([]map[string]any, 0, len(batch))
				batchStartIdx := len(steps)
				for i, bc := range batch {
					tcs = append(tcs, map[string]any{
						"id": bc.nc.Id, "type": "function",
						"function": map[string]any{"name": bc.nc.Name, "arguments": bc.nc.Arguments},
					})
					out := results[i].out
					if results[i].err != nil {
						out = "工具执行出错：" + results[i].err.Error()
					}
					allArtifacts = astraAgentMergeArtifacts(allArtifacts, results[i].arts)
					thought := astraTruncate(resp.Reasoning, 600)
					if thought == "" {
						thought = "调用工具 " + bc.nc.Name
					}
					st := astraAgentStep{
						Index: step + 1 + i, Model: callModel, Thought: thought, Action: bc.action,
						Input: astraTruncate(bc.input, 4000), Output: astraTruncate(strings.TrimSpace(out), 3000),
						DurationMs: time.Since(started).Milliseconds(), At: common.GetTimestamp(),
					}
					if bc.action == "read_image" && results[i].err == nil {
						st.Images = astraAgentReadImageRefs(taskId, workspaceDir, bc.input)
					}
					if i == 0 {
						st.PromptTokens = resp.Usage.PromptTokens
						st.CompletionTokens = resp.Usage.CompletionTokens
						st.CachedTokens = resp.Usage.CachedTokens
					}
					steps = append(steps, st)
					nudge, stop, reason := loopGuard.Observe(st.Action, st.Input, st.Output, results[i].err != nil)
					if nudge != "" {
						loopNudge = nudge
					}
					if stop {
						loopStopReason = reason
					}
					toolMsgs = append(toolMsgs, map[string]any{
						"role": "tool", "tool_call_id": bc.nc.Id, "name": bc.nc.Name, "content": st.Output,
					})
					if imgMsg := astraAgentStepImageMessage(task, st); imgMsg != nil {
						toolMsgs = append(toolMsgs, imgMsg)
					}
				}
				if loopStopReason != "" {
					failLoop(loopStopReason)
					return
				}
				for i := batchStartIdx; i < len(steps); i++ {
					astraTraceEvent(taskId, "step", map[string]any{
						"index": steps[i].Index, "action": steps[i].Action, "output_chars": len(steps[i].Output),
						"error": results[i-batchStartIdx].err != nil, "thought": steps[i].Thought,
					}, steps[i].DurationMs)
				}
				assistantMsg := map[string]any{"role": "assistant", "content": resp.Content, "tool_calls": tcs}
				if strings.TrimSpace(resp.Content) == "" {
					assistantMsg["content"] = nil
				}
				messages = append(messages, assistantMsg)
				messages = append(messages, toolMsgs...)
				if loopNudge != "" {
					messages = append(messages, map[string]any{"role": "user", "content": loopNudge})
					astraTraceEvent(taskId, "loop_guard_nudge", map[string]any{"step": step + 1, "nudge": loopNudge}, 0)
					if useSmartRoute {
						forcePlanner = true
					}
					loopNudge = ""
				}
				lastProgress.Store(time.Now().Unix())
				cost := tokenCost()
				if !persist(cost) {
					return
				}
				if len(steps) > 0 {
					lastStep := steps[len(steps)-1]
					astraAgentCheckpointAfterStep(taskId, workspaceDir, lastStep.Index, lastStep.Action)
				}
				astraAgentEventPublish(taskId)
				step += len(batch) - 1
				continue
			}
		}
		var tc *astraAgentToolCall
		var nativeCall *astraAgentNativeToolCall
		var legacyRaw string
		var convErr error
		if len(resp.ToolCalls) > 0 {
			nc := resp.ToolCalls[0]
			nativeCall = &nc
			tc, convErr = astraAgentNativeToolToCall(nc)
			if tc == nil {
				tc = &astraAgentToolCall{Action: strings.ToLower(strings.TrimSpace(nc.Name))}
			}
			if strings.TrimSpace(tc.Thought) == "" {
				if thought := strings.TrimSpace(resp.Reasoning); thought != "" {
					tc.Thought = astraTruncate(thought, 600)
				} else {
					tc.Thought = "调用工具 " + nc.Name
				}
			}
		} else if strings.TrimSpace(resp.Content) != "" {
			calls, isBatch := astraExtractJSONBatch(resp.Content)
			if isBatch && len(calls) > 1 {
				// 旧协议模型（或中转上游）偶尔一次输出多个 JSON 动作：全部合法、无需审批且不超出步数时按顺序执行，
				// 避免把 {"action":...}{"action":...} 误判成最终答复。
				okBatch := step+len(calls) <= maxSteps
				if okBatch {
					for i := range calls {
						a := strings.ToLower(strings.TrimSpace(calls[i].Action))
						if a == "finish" || a == "ask_user_question" || !astraAgentModeAllowsTool(mode, a) || astraAgentCallNeedsApproval(mode, workspaceDir, task, a, astraAgentInputString(calls[i].Input)) {
							okBatch = false
							break
						}
						if _, ok := astraAgentToolSpecByName(a); !ok {
							okBatch = false
							break
						}
					}
				}
				if okBatch {
					outLines := make([]string, 0, len(calls))
					var batchImageMsgs []map[string]any
					for i, c := range calls {
						a := strings.ToLower(strings.TrimSpace(c.Action))
						in := astraAgentInputString(c.Input)
						thought := astraTruncate(c.Thought, 600)
						if thought == "" {
							thought = astraTruncate(resp.Reasoning, 600)
						}
						if thought == "" {
							thought = "调用工具 " + a
						}
						out, newArts, execErr := astraAgentExecuteTool(astraAgentToolEnv{
							Ctx: ctx, TaskID: taskId, UserID: userId, WorkspaceDir: workspaceDir, Step: step + 1 + i,
							TokenKey: tok.Key, ModelName: task.Model, Group: task.Group, ProviderBaseURL: provBase, ProviderAPIKey: provKey,
							PermissionMode: mode, TrustedHooksDigest: task.TrustedHooksDigest, OnPlan: onPlan,
						}, a, in, &c)
						if execErr != nil {
							out = "工具执行出错：" + execErr.Error()
						}
						allArtifacts = astraAgentMergeArtifacts(allArtifacts, newArts)
						st := astraAgentStep{
							Index: step + 1 + i, Model: callModel, Thought: thought, Action: a,
							Input: astraTruncate(in, 4000), Output: astraTruncate(strings.TrimSpace(out), 3000),
							DurationMs: time.Since(started).Milliseconds(), At: common.GetTimestamp(),
						}
						if a == "read_image" && execErr == nil {
							st.Images = astraAgentReadImageRefs(taskId, workspaceDir, in)
						}
						if i == 0 {
							st.PromptTokens = resp.Usage.PromptTokens
							st.CompletionTokens = resp.Usage.CompletionTokens
							st.CachedTokens = resp.Usage.CachedTokens
						}
						steps = append(steps, st)
						nudge, stop, reason := loopGuard.Observe(a, in, st.Output, execErr != nil)
						if nudge != "" {
							loopNudge = nudge
						}
						if stop {
							loopStopReason = reason
						}
						outLines = append(outLines, fmt.Sprintf("工具结果（第 %d 步 %s）：\n%s", st.Index, a, astraTruncate(strings.TrimSpace(out), 3000)))
						if imgMsg := astraAgentStepImageMessage(task, st); imgMsg != nil {
							outLines = append(outLines, "[本步骤附带图片，请结合上下文最后的图片分析]")
							batchImageMsgs = append(batchImageMsgs, imgMsg)
						}
						astraTraceEvent(taskId, "step", map[string]any{
							"index": st.Index, "action": a, "output_chars": len(st.Output),
							"error": execErr != nil, "thought": st.Thought,
						}, st.DurationMs)
					}
					if loopStopReason != "" {
						failLoop(loopStopReason)
						return
					}
					lastProgress.Store(time.Now().Unix())
					cost := tokenCost()
					if !persist(cost) {
						return
					}
					lastStep := steps[len(steps)-1]
					astraAgentCheckpointAfterStep(taskId, workspaceDir, lastStep.Index, lastStep.Action)
					astraAgentEventPublish(taskId)
					messages = append(messages, map[string]any{"role": "assistant", "content": astraTruncate(resp.Content, 8000)})
					legacyNote := ""
					if loopNudge != "" {
						legacyNote = "\n\n" + loopNudge
						astraTraceEvent(taskId, "loop_guard_nudge", map[string]any{"step": step + 1, "nudge": loopNudge}, 0)
						if useSmartRoute {
							forcePlanner = true
						}
						loopNudge = ""
					}
					messages = append(messages, map[string]any{
						"role":    "user",
						"content": strings.Join(outLines, "\n\n") + "\n\n请继续下一步：其余动作已完成。需要最终答复时只输出一个 finish JSON。" + legacyNote,
					})
					messages = append(messages, batchImageMsgs...)
					step += len(calls) - 1
					continue
				}
				// 需要审批或超出步数时不批量执行：只处理第一个动作，其余动作请模型在下一步重新给出。
				tc = &calls[0]
				if b, e := json.Marshal(calls[0]); e == nil {
					legacyRaw = string(b)
				}
				if strings.TrimSpace(tc.Thought) == "" && strings.TrimSpace(resp.Reasoning) != "" {
					tc.Thought = astraTruncate(resp.Reasoning, 600)
				}
			} else if isBatch && len(calls) == 1 {
				tc = &calls[0]
				legacyRaw = resp.Content
				if strings.TrimSpace(tc.Thought) == "" && strings.TrimSpace(resp.Reasoning) != "" {
					tc.Thought = astraTruncate(resp.Reasoning, 600)
				}
			} else if parsed, ok := astraExtractJSON(resp.Content); ok {
				tc = parsed
				legacyRaw = resp.Content
				if strings.TrimSpace(tc.Thought) == "" && strings.TrimSpace(resp.Reasoning) != "" {
					tc.Thought = astraTruncate(resp.Reasoning, 600)
				}
			} else if astraAgentLooksLikeMalformedToolJSON(resp.Content) {
				// 模型想输出旧协议 JSON 工具调用但格式损坏：绝不能把原始 JSON 当成最终答复展示给用户，
				// 返回格式错误让模型重试。
				thought := "工具调用格式有误，准备重试"
				if strings.TrimSpace(resp.Reasoning) != "" {
					thought = astraTruncate(resp.Reasoning, 600)
				}
				tc = &astraAgentToolCall{Thought: thought, Action: "finish", Input: ""}
				convErr = fmt.Errorf("你上一条输出的工具调用 JSON 格式不完整，无法解析。请只输出一个合法的 JSON 对象，例如 {\"thought\":\"简短思路\",\"action\":\"apply_patch\",\"input\":{...}}；不要输出多余括号或把 thought 放进 input")
			} else {
				thought := "直接给出答复"
				if strings.TrimSpace(resp.Reasoning) != "" {
					thought = astraTruncate(resp.Reasoning, 600)
				}
				tc = &astraAgentToolCall{Thought: thought, Action: "finish", Input: resp.Content}
			}
		} else {
			tc = &astraAgentToolCall{Action: "finish", Input: ""}
			convErr = fmt.Errorf("模型返回为空")
		}
		inputStr := astraAgentInputString(tc.Input)
		action := strings.ToLower(strings.TrimSpace(tc.Action))
		st := astraAgentStep{
			Index:            step + 1,
			Model:            callModel,
			Thought:          astraTruncate(tc.Thought, 600),
			Action:           action,
			Input:            astraTruncate(inputStr, 4000),
			DurationMs:       time.Since(started).Milliseconds(),
			PromptTokens:     resp.Usage.PromptTokens,
			CompletionTokens: resp.Usage.CompletionTokens,
			CachedTokens:     resp.Usage.CachedTokens,
			At:               common.GetTimestamp(),
		}
		if action == "finish" && convErr == nil {
			if strings.TrimSpace(inputStr) == "" {
				convErr = fmt.Errorf("finish 答复为空，请重新给出最终答复")
			} else if blocked := astraAgentBackgroundSubtasksBlocking(taskId); blocked != "" {
				convErr = fmt.Errorf("%s", blocked)
			} else if astraAgentFinishBlockedForMissingWork(task.Prompt, mode, steps, allArtifacts) {
				convErr = fmt.Errorf("任务要求在工作区创建、修改或运行文件，但当前还没有成功调用任何写文件或执行类工具，也没有生成产物。工具可用，请先实际调用 write_file / apply_patch / run_python / run_command（以当前权限模式允许的为准）完成任务，再调用 finish；不要只口头说明")
			} else if task.GoalMode && !verificationPassed {
				convErr = fmt.Errorf("当前是 Goal 目标模式，任务尚未通过验收。请按验收标准实际运行测试/构建/命令或检查文件，收集证据并调用 verify_goal 提交验收结果；verify_goal 返回通过后才能调用 finish")
			} else {
				steps = append(steps, st)
				// 按 consume 日志/令牌口径等待本轮费用落库稳定，避免固定 sleep 造成超时或漏记；
				// 免费任务不产生费用，直接取当前值。
				var cost int64
				if localBilling {
					cost = astraAgentWaitCostStable(tokenCost, costBeforeCall, 1500*time.Millisecond)
				} else {
					cost = tokenCost()
				}
				q, _ := model.GetUserQuota(userId, true)
				sb, _ := json.Marshal(steps)
				ab, _ := json.Marshal(allArtifacts)
				now := common.GetTimestamp()
				okDone, _ := model.UpdateAstraAgentTaskOwned(taskId, workerId, map[string]any{
					"status":                "done",
					"result":                inputStr,
					"error":                 "",
					"steps_json":            string(sb),
					"artifacts_json":        string(ab),
					"plan_json":             astraAgentPlanJSON(plan),
					"step_count":            len(steps),
					"quota_after":           int64(q),
					"cost_quota":            cost,
					"finished_at":           now,
					"updated_at":            now,
					"worker_id":             "",
					"lease_until":           0,
					"pending_approval_json": "",
				})
				if okDone {
					if strings.TrimSpace(task.Worktree) != "" {
						astraAgentFinalizeTaskWorktree(task)
					}
					astraAgentDeleteToken(tok.Id)
					astraAgentEventPublish(taskId)
					astraTraceEvent(taskId, "task_done", map[string]any{"step_count": len(steps), "cost_quota": cost, "result_chars": len(inputStr)}, 0)
					go astraAgentDispatchUserWebhooks(userId, taskId, "task.done", nil)
				}
				return
			}
		}
		var out string
		toolErr := convErr
		if toolErr == nil {
			if _, ok := astraAgentToolSpecByName(action); !ok {
				toolErr = fmt.Errorf("未知工具：%s，允许的工具：%s", action, strings.Join(astraAgentModeAllowedToolNames(mode), " / "))
			} else if !astraAgentModeAllowsTool(mode, action) {
				toolErr = fmt.Errorf("当前权限模式 %s 不允许使用工具 %s；允许的工具：%s。请改用允许的工具继续任务。", mode, action, strings.Join(astraAgentModeAllowedToolNames(mode), " / "))
			}
		}
		// ask_user_question：暂停任务等待用户回答；回答由 /tasks/:id/answer 写入，worker 续跑时把回答作为工具结果继续。
		if toolErr == nil && action == "ask_user_question" && ctx.Err() == nil {
			q, qerr := astraAgentParseUserQuestion(inputStr)
			if qerr != nil {
				toolErr = qerr
			} else {
				now := common.GetTimestamp()
				pa := astraAgentPendingApproval{
					Kind:             "question",
					Question:         q.Question,
					Options:          q.Options,
					Step:             step + 1,
					Thought:          st.Thought,
					Action:           action,
					Input:            inputStr,
					Name:             tc.Name,
					Content:          tc.Content,
					PromptTokens:     resp.Usage.PromptTokens,
					CompletionTokens: resp.Usage.CompletionTokens,
					CachedTokens:     resp.Usage.CachedTokens,
					DurationMs:       st.DurationMs,
					RequestedAt:      now,
				}
				raw, _ := json.Marshal(pa)
				var cost int64
				if localBilling {
					cost = astraAgentWaitCostStable(tokenCost, costBeforeCall, 800*time.Millisecond)
				} else {
					cost = tokenCost()
				}
				qta, _ := model.GetUserQuota(userId, true)
				sb, _ := json.Marshal(steps)
				ab, _ := json.Marshal(allArtifacts)
				ok, err := model.UpdateAstraAgentTaskOwned(taskId, workerId, map[string]any{
					"status":                "waiting_approval",
					"pending_approval_json": string(raw),
					"steps_json":            string(sb),
					"artifacts_json":        string(ab),
					"plan_json":             astraAgentPlanJSON(plan),
					"step_count":            len(steps),
					"quota_after":           int64(qta),
					"cost_quota":            cost,
					"updated_at":            now,
					"last_progress_at":      now,
					"heartbeat_at":          now,
					"worker_id":             "",
					"lease_until":           0,
				})
				if err != nil {
					common.SysError("astra agent question pause error: " + err.Error())
				}
				if ok {
					astraAgentEventPublish(taskId)
					astraTraceEvent(taskId, "question_required", map[string]any{"step": step + 1, "question": q.Question, "options": q.Options, "thought": tc.Thought}, 0)
					go astraAgentNotifyApprovalWebhook(taskId, userId, task, &pa)
					go astraAgentDispatchUserWebhooks(userId, taskId, "task.waiting_approval", map[string]any{"kind": "question", "question": q.Question, "options": q.Options})
				}
				return
			}
		}
		// guarded 模式：写文件与执行类工具先挂起，等用户在任务面板批准/拒绝后从断点续跑。
		if toolErr == nil && astraAgentCallNeedsApproval(mode, workspaceDir, task, action, inputStr) && ctx.Err() == nil {
			now := common.GetTimestamp()
			pa := astraAgentPendingApproval{
				Step:             step + 1,
				Thought:          st.Thought,
				Action:           action,
				Input:            inputStr,
				Name:             tc.Name,
				Content:          tc.Content,
				PromptTokens:     resp.Usage.PromptTokens,
				CompletionTokens: resp.Usage.CompletionTokens,
				CachedTokens:     resp.Usage.CachedTokens,
				DurationMs:       st.DurationMs,
				RequestedAt:      now,
			}
			raw, _ := json.Marshal(pa)
			var cost int64
			if localBilling {
				cost = astraAgentWaitCostStable(tokenCost, costBeforeCall, 800*time.Millisecond)
			} else {
				cost = tokenCost()
			}
			q, _ := model.GetUserQuota(userId, true)
			sb, _ := json.Marshal(steps)
			ab, _ := json.Marshal(allArtifacts)
			ok, err := model.UpdateAstraAgentTaskOwned(taskId, workerId, map[string]any{
				"status":                "waiting_approval",
				"pending_approval_json": string(raw),
				"steps_json":            string(sb),
				"artifacts_json":        string(ab),
				"plan_json":             astraAgentPlanJSON(plan),
				"step_count":            len(steps),
				"quota_after":           int64(q),
				"cost_quota":            cost,
				"updated_at":            now,
				"last_progress_at":      now,
				"heartbeat_at":          now,
				"worker_id":             "",
				"lease_until":           0,
			})
			if err != nil {
				common.SysError("astra agent approval pause error: " + err.Error())
			}
			if ok {
				astraAgentEventPublish(taskId)
				astraTraceEvent(taskId, "approval_required", map[string]any{"action": action, "step": step + 1, "thought": tc.Thought}, 0)
				go astraAgentNotifyApprovalWebhook(taskId, userId, task, &pa)
				go astraAgentDispatchUserWebhooks(userId, taskId, "task.waiting_approval", map[string]any{"kind": "approval", "action": action, "thought": tc.Thought})
			}
			return
		}
		if toolErr == nil {
			if action == "verify_goal" {
				var passed bool
				out, passed, toolErr = astraAgentVerifyGoalSubmission(taskId, workerId, inputStr)
				if toolErr == nil {
					verificationPassed = passed
				}
			} else {
				var newArts []astraAgentArtifact
				out, newArts, toolErr = astraAgentExecuteTool(astraAgentToolEnv{
					Ctx: ctx, TaskID: taskId, UserID: userId, WorkspaceDir: workspaceDir, Step: step + 1,
					TokenKey: tok.Key, ModelName: task.Model, Group: task.Group, ProviderBaseURL: provBase, ProviderAPIKey: provKey,
					PermissionMode: mode, TrustedHooksDigest: task.TrustedHooksDigest, OnPlan: onPlan,
				}, action, inputStr, tc)
				allArtifacts = astraAgentMergeArtifacts(allArtifacts, newArts)
				// 验收通过后又改动文件或执行命令，旧证据失效，必须重新验证。
				if toolErr == nil && verificationPassed && astraAgentGoalInvalidatesVerification(action) {
					verificationPassed = false
					if err := model.UpdateAstraAgentTaskGoal(taskId, workerId, "pending", ""); err == nil {
						astraTraceEvent(taskId, "goal_verification_invalidated", map[string]any{"action": action, "step": step + 1}, 0)
					}
				}
			}
		}
		if toolErr != nil {
			if noProgress.Load() {
				requeueNoProgress()
				return
			}
			if ctx.Err() != nil {
				return
			}
			out = "工具执行出错：" + toolErr.Error()
		}
		st.Output = astraTruncate(strings.TrimSpace(out), 3000)
		if action == "read_image" && toolErr == nil {
			st.Images = astraAgentReadImageRefs(taskId, workspaceDir, inputStr)
		}
		steps = append(steps, st)
		nudge, stop, reason := loopGuard.Observe(action, inputStr, st.Output, toolErr != nil)
		if stop {
			failLoop(reason)
			return
		}
		lastProgress.Store(time.Now().Unix())
		cost := tokenCost()
		if !persist(cost) {
			return
		}
		astraTraceEvent(taskId, "step", map[string]any{
			"index": st.Index, "action": action, "output_chars": len(st.Output),
			"error": toolErr != nil, "thought": st.Thought,
		}, st.DurationMs)
		astraAgentCheckpointAfterStep(taskId, workspaceDir, st.Index, action)
		astraAgentEventPublish(taskId)
		if nativeCall != nil {
			assistantMsg := map[string]any{
				"role":    "assistant",
				"content": resp.Content,
				"tool_calls": []map[string]any{{
					"id":   nativeCall.Id,
					"type": "function",
					"function": map[string]any{
						"name":      nativeCall.Name,
						"arguments": nativeCall.Arguments,
					},
				}},
			}
			if strings.TrimSpace(resp.Content) == "" {
				assistantMsg["content"] = nil
			}
			messages = append(messages, assistantMsg)
			messages = append(messages, map[string]any{
				"role":         "tool",
				"tool_call_id": nativeCall.Id,
				"name":         nativeCall.Name,
				"content":      st.Output,
			})
			if imgMsg := astraAgentStepImageMessage(task, st); imgMsg != nil {
				messages = append(messages, imgMsg)
			}
		} else if legacyRaw != "" {
			messages = append(messages, map[string]any{"role": "assistant", "content": astraTruncate(legacyRaw, 8000)})
			messages = append(messages, map[string]any{
				"role":    "user",
				"content": fmt.Sprintf("工具结果（第 %d 步 %s）：\n%s\n\n请继续下一步。", step+1, action, st.Output),
			})
			if imgMsg := astraAgentStepImageMessage(task, st); imgMsg != nil {
				messages = append(messages, imgMsg)
			}
		} else {
			// 模型只返回 reasoning 或空内容时没有可回填的 assistant 消息；补一条用户提示，
			// 避免下一轮携带完全相同的上下文反复重试直到耗尽步数。
			messages = append(messages, map[string]any{
				"role":    "user",
				"content": fmt.Sprintf("上一步没有返回有效的工具调用或答复（%s）。请重新给出下一步：调用工具，或直接给出最终答复。", convErr),
			})
		}
		if nudge != "" {
			messages = append(messages, map[string]any{"role": "user", "content": nudge})
			astraTraceEvent(taskId, "loop_guard_nudge", map[string]any{"step": step + 1, "nudge": nudge}, 0)
			if useSmartRoute {
				forcePlanner = true
			}
		}
	}
	fc := tokenCost()
	msg := fmt.Sprintf("已达到最大步数 %d，任务未完成，请拆分任务或换更强的模型重试", maxSteps)
	if astraAgentFinishOwned(taskId, workerId, "failed", "", msg, steps, allArtifacts, fc, 0) {
		astraAgentDeleteToken(tok.Id)
	}
}

// astraAgentWaitCostStable 在付费任务收尾时等待 consume 日志落库：
// 观察到费用超过本轮调用前水平，并且连续 150ms 不再变化就提前返回；最多等 maxWait。
func astraAgentWaitCostStable(getCost func() int64, before int64, maxWait time.Duration) int64 {
	if maxWait <= 0 {
		maxWait = 1500 * time.Millisecond
	}
	deadline := time.Now().Add(maxWait)
	last := getCost()
	stableSince := time.Now()
	observed := last > before
	for time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		cur := getCost()
		if cur > last {
			last = cur
			stableSince = time.Now()
			observed = true
			continue
		}
		if observed && cur > before && time.Since(stableSince) >= 150*time.Millisecond {
			return cur
		}
	}
	return getCost()
}

// astraAgentFinishOwned 仅在任务仍归当前 worker 所有且运行中时收尾，成功后才删除任务令牌。
func userIdFromTask(taskId int) int {
	if t, _ := model.GetAstraAgentTaskById(taskId); t != nil {
		return t.UserId
	}
	return 0
}

func astraAgentFinishOwned(taskId int, workerId, status, result, errMsg string, steps []astraAgentStep, artifacts []astraAgentArtifact, cost, q int64) bool {
	now := common.GetTimestamp()
	sb, _ := json.Marshal(steps)
	ab, _ := json.Marshal(artifacts)
	fields := map[string]any{
		"status":                status,
		"result":                result,
		"error":                 errMsg,
		"cost_quota":            cost,
		"steps_json":            string(sb),
		"artifacts_json":        string(ab),
		"step_count":            len(steps),
		"quota_after":           q,
		"finished_at":           now,
		"updated_at":            now,
		"worker_id":             "",
		"lease_until":           0,
		"pending_approval_json": "",
	}
	ok, err := model.UpdateAstraAgentTaskOwned(taskId, workerId, fields)
	if err != nil {
		common.SysError("astra agent finish error: " + err.Error())
	}
	if ok && err == nil {
		astraAgentEventPublish(taskId)
		astraTraceEvent(taskId, "task_finished", map[string]any{"status": status, "error": astraTruncate(errMsg, 500), "step_count": len(steps), "cost_quota": cost}, 0)
		if status == "failed" {
			go astraAgentDispatchUserWebhooks(userIdFromTask(taskId), taskId, "task.failed", map[string]any{"error": errMsg})
		} else if status == "stopped" {
			go astraAgentDispatchUserWebhooks(userIdFromTask(taskId), taskId, "task.stopped", nil)
		}
	}
	return ok && err == nil
}
