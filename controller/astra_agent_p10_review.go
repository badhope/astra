package controller

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
	"github.com/bluekeyes/go-gitdiff/gitdiff"
	"github.com/gin-gonic/gin"
)

var astraAgentReviewBlockOns = []string{"never", "critical", "high", "medium", "any"}

const astraAgentReviewMaxDiffBytes = 280000

type astraAgentReviewFinding struct {
	Severity string `json:"severity"`
	Path     string `json:"path"`
	Line     int    `json:"line"`
	Title    string `json:"title"`
	Body     string `json:"body"`
	Rule     string `json:"rule,omitempty"`
	Inline   bool   `json:"inline"`
}

type astraAgentReviewRules struct {
	BlockOn      string   `json:"block_on"`
	Rules        []string `json:"rules"`
	Instructions string   `json:"instructions,omitempty"`
	MaxFindings  int      `json:"max_findings"`
}

type astraAgentReviewDiffFile struct {
	Path      string `json:"path"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}

type astraAgentReviewDiffStats struct {
	Files     []astraAgentReviewDiffFile `json:"files"`
	Additions int                        `json:"additions"`
	Deletions int                        `json:"deletions"`
	Truncated bool                       `json:"truncated"`
	DiffFile  string                     `json:"diff_file"`
	DiffBytes int                        `json:"diff_bytes"`
}

type astraAgentReviewDiffInfo struct {
	Stats      astraAgentReviewDiffStats
	AddedLines map[string]map[int]bool
}

func astraAgentNormalizeReviewBlockOn(v string) (string, bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		return "high", true
	}
	switch v {
	case "never", "critical", "high", "medium", "any":
		return v, true
	default:
		return "", false
	}
}

func astraAgentReviewSeverityRank(s string) int {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "critical":
		return 4
	case "high":
		return 3
	case "medium", "warning", "warn":
		return 2
	case "low", "info":
		return 1
	default:
		return 0
	}
}

func astraAgentReviewSeverityName(rank int) string {
	switch rank {
	case 4:
		return "critical"
	case 3:
		return "high"
	case 2:
		return "medium"
	case 1:
		return "low"
	default:
		return "low"
	}
}

func astraAgentReviewNormalizeSeverity(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "critical", "blocker", "p0":
		return "critical"
	case "high", "error", "major", "p1":
		return "high"
	case "medium", "warning", "warn", "p2":
		return "medium"
	case "low", "info", "minor", "suggestion", "p3":
		return "low"
	default:
		return "medium"
	}
}

// astraAgentReviewBlockThreshold 返回触发阻断的最低级别；99 表示永不阻断。
func astraAgentReviewBlockThreshold(blockOn string) int {
	switch strings.ToLower(strings.TrimSpace(blockOn)) {
	case "never":
		return 99
	case "critical":
		return 4
	case "high", "":
		return 3
	case "medium":
		return 2
	case "any":
		return 1
	default:
		return 3
	}
}

func astraAgentReviewVerdict(blockOn string, findings []astraAgentReviewFinding) string {
	if len(findings) == 0 {
		return "pass"
	}
	threshold := astraAgentReviewBlockThreshold(blockOn)
	maxRank := 0
	for _, f := range findings {
		if r := astraAgentReviewSeverityRank(f.Severity); r > maxRank {
			maxRank = r
		}
	}
	if threshold < 99 && maxRank >= threshold {
		return "block"
	}
	return "warn"
}

func astraAgentDefaultReviewRules(blockOn string) astraAgentReviewRules {
	return astraAgentReviewRules{
		BlockOn: blockOn,
		Rules: []string{
			"安全：检查密钥/令牌/密码硬编码、注入、越权访问、路径穿越、不安全反序列化",
			"正确性：检查空指针、越界、并发竞争、错误处理遗漏、资源泄漏、边界条件",
			"兼容性：检查是否破坏已有接口、数据结构迁移是否安全、默认行为是否被悄悄改变",
			"可测试性：关键路径是否给出验证方式；逻辑复杂处是否缺少必要测试",
			"性能：检查明显的 N+1 查询、无界循环、无界内存占用或重复计算",
		},
		MaxFindings: 12,
	}
}

func astraAgentReviewSafeFilePath(root string, rel string) (string, bool) {
	rel = strings.TrimSpace(filepath.Clean("/" + rel))
	rel = strings.TrimPrefix(rel, "/")
	if rel == "" || rel == "." || strings.Contains(rel, "\x00") {
		return "", false
	}
	clean := filepath.Clean(rel)
	if strings.HasPrefix(clean, "..") {
		return "", false
	}
	full := filepath.Join(root, clean)
	r, err := filepath.Rel(root, full)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(os.PathSeparator)) {
		return "", false
	}
	return full, true
}

// astraAgentReviewLoadRules 读取项目工作区内的 .astra/review.json；不存在或损坏时退回默认规则。
func astraAgentReviewLoadRules(project *model.AstraAgentProject, h *model.AstraAgentGitHook) (astraAgentReviewRules, string) {
	blockOn := "high"
	if h != nil {
		if v, ok := astraAgentNormalizeReviewBlockOn(h.ReviewBlockOn); ok {
			blockOn = v
		}
	}
	rules := astraAgentDefaultReviewRules(blockOn)
	if project == nil {
		return rules, "default"
	}
	root, ok := astraAgentProjectWorkspacePath(project.Id, project.Workspace)
	if !ok {
		return rules, "default"
	}
	path, ok := astraAgentReviewSafeFilePath(root, ".astra/review.json")
	if !ok {
		return rules, "default"
	}
	fi, err := os.Lstat(path)
	if err != nil || fi.Mode()&os.ModeSymlink != 0 || fi.IsDir() || fi.Size() > 64*1024 {
		return rules, "default"
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return rules, "default"
	}
	var fileRules struct {
		BlockOn      string          `json:"block_on"`
		Rules        json.RawMessage `json:"rules"`
		Instructions string          `json:"instructions"`
		MaxFindings  int             `json:"max_findings"`
	}
	if err := json.Unmarshal(raw, &fileRules); err != nil {
		return rules, "default_invalid"
	}
	source := "repo"
	if v, ok := astraAgentNormalizeReviewBlockOn(fileRules.BlockOn); ok && strings.TrimSpace(fileRules.BlockOn) != "" {
		rules.BlockOn = v
	}
	if fileRules.BlockOn == "" {
		// 保持仓库文件里 absence 的语义：沿用 hook 设置
	}
	if len(fileRules.Rules) > 0 {
		var list []string
		if err := json.Unmarshal(fileRules.Rules, &list); err == nil {
			var cleaned []string
			for _, item := range list {
				item = astraAgentTruncateRunes(strings.TrimSpace(item), 240)
				if item != "" {
					cleaned = append(cleaned, item)
				}
				if len(cleaned) >= 20 {
					break
				}
			}
			if len(cleaned) > 0 {
				rules.Rules = cleaned
			}
		}
	}
	if strings.TrimSpace(fileRules.Instructions) != "" {
		rules.Instructions = astraAgentTruncateRunes(strings.TrimSpace(fileRules.Instructions), 1000)
	}
	if fileRules.MaxFindings > 0 {
		if fileRules.MaxFindings > 30 {
			fileRules.MaxFindings = 30
		}
		rules.MaxFindings = fileRules.MaxFindings
	}
	return rules, source
}

func astraAgentReviewProviderBase(h *model.AstraAgentGitHook) string {
	base := strings.TrimRight(strings.TrimSpace(h.APIBase), "/")
	if base != "" {
		return base
	}
	switch h.Provider {
	case "github":
		return "https://api.github.com"
	case "gitlab":
		return "https://gitlab.com"
	default:
		return ""
	}
}

func astraAgentReviewFetchDiff(h *model.AstraAgentGitHook, number int) (string, error) {
	if h == nil || number <= 0 {
		return "", errors.New("缺少 PR/MR 编号")
	}
	base := astraAgentReviewProviderBase(h)
	repo := strings.Trim(strings.TrimSpace(h.Repo), "/")
	if base == "" || repo == "" {
		return "", errors.New("仓库或 API 地址为空")
	}
	client := &http.Client{Timeout: 30 * time.Second}
	switch h.Provider {
	case "github":
		endpoint := fmt.Sprintf("%s/repos/%s/pulls/%d", base, repo, number)
		req, err := http.NewRequest(http.MethodGet, endpoint, nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("Accept", "application/vnd.github.v3.diff")
		req.Header.Set("User-Agent", "astra-agent-review")
		if token := astraAgentGitHubOptionalBearer(h); token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, astraAgentReviewMaxDiffBytes+1))
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return "", fmt.Errorf("拉取 GitHub PR diff 失败：HTTP %d %s", resp.StatusCode, astraAgentTruncateRunes(strings.TrimSpace(string(raw)), 160))
		}
		if len(raw) == 0 {
			return "", errors.New("远端返回的 PR diff 为空")
		}
		return string(raw), nil
	case "gitlab":
		endpoint := fmt.Sprintf("%s/api/v4/projects/%s/merge_requests/%d/changes", base, url.PathEscape(repo), number)
		req, err := http.NewRequest(http.MethodGet, endpoint, nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("User-Agent", "astra-agent-review")
		if strings.TrimSpace(h.AccessToken) != "" {
			req.Header.Set("PRIVATE-TOKEN", h.AccessToken)
		}
		resp, err := client.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, astraAgentReviewMaxDiffBytes*2+1))
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return "", fmt.Errorf("拉取 GitLab MR diff 失败：HTTP %d %s", resp.StatusCode, astraAgentTruncateRunes(strings.TrimSpace(string(raw)), 160))
		}
		var payload struct {
			Changes []struct {
				OldPath string `json:"old_path"`
				NewPath string `json:"new_path"`
				Diff    string `json:"diff"`
			} `json:"changes"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			return "", fmt.Errorf("解析 GitLab MR changes 失败：%v", err)
		}
		var b strings.Builder
		for _, ch := range payload.Changes {
			oldPath := strings.TrimSpace(ch.OldPath)
			newPath := strings.TrimSpace(ch.NewPath)
			if newPath == "" {
				newPath = oldPath
			}
			if oldPath == "" {
				oldPath = newPath
			}
			fmt.Fprintf(&b, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n", oldPath, newPath, oldPath, newPath)
			b.WriteString(strings.TrimRight(ch.Diff, "\n"))
			b.WriteString("\n")
		}
		if b.Len() == 0 {
			return "", errors.New("远端返回的 MR changes 为空")
		}
		return b.String(), nil
	default:
		return "", fmt.Errorf("%s 暂不支持 PR/MR 自动审查（当前支持 GitHub、GitLab）", h.Provider)
	}
}

var astraAgentReviewFenceJSONRe = regexp.MustCompile("(?s)```(?:json)?\\s*(\\{.*?\\})\\s*\\s*```")

// astraAgentReviewParseDiff 使用 go-gitdiff 解析统一 diff，记录每个文件新增了哪些行号，
// 用来校验行级评论是否落在 diff 新增行上。
func astraAgentReviewParseDiff(diff string) astraAgentReviewDiffInfo {
	info := astraAgentReviewDiffInfo{AddedLines: map[string]map[int]bool{}}
	info.Stats.DiffBytes = len(diff)
	truncated := false
	if len(diff) > astraAgentReviewMaxDiffBytes {
		// 尽量按行截断，避免切坏 hunk 行
		cut := astraAgentReviewMaxDiffBytes
		if idx := strings.LastIndex(diff[:cut], "\n"); idx > cut/2 {
			cut = idx + 1
		}
		diff = diff[:cut]
		truncated = true
	}
	info.Stats.Truncated = truncated

	parsed, _, err := gitdiff.Parse(strings.NewReader(diff))
	if err != nil && len(parsed) == 0 {
		return info
	}
	files := map[string]*astraAgentReviewDiffFile{}
	order := []string{}
	for _, file := range parsed {
		if file == nil {
			continue
		}
		path := file.NewName
		if path == "" || path == "/dev/null" {
			path = file.OldName
		}
		path = strings.TrimPrefix(path, "b/")
		path = strings.Trim(path, `"`)
		if path == "" || path == "/dev/null" {
			continue
		}
		entry, ok := files[path]
		if !ok {
			entry = &astraAgentReviewDiffFile{Path: path}
			files[path] = entry
			order = append(order, path)
		}
		if info.AddedLines[path] == nil {
			info.AddedLines[path] = map[int]bool{}
		}
		for _, fragment := range file.TextFragments {
			info.Stats.Deletions += int(fragment.LinesDeleted)
			entry.Deletions += int(fragment.LinesDeleted)
			lineNo := int(fragment.NewPosition)
			for _, line := range fragment.Lines {
				switch line.Op {
				case gitdiff.OpAdd:
					if lineNo > 0 {
						info.AddedLines[path][lineNo] = true
						info.Stats.Additions++
						entry.Additions++
					}
					lineNo++
				case gitdiff.OpContext:
					lineNo++
				}
			}
		}
	}
	for _, path := range order {
		info.Stats.Files = append(info.Stats.Files, *files[path])
	}
	return info
}

func astraAgentReviewWriteDiff(project *model.AstraAgentProject, number int, diff string) (string, error) {
	if project == nil {
		return "", errors.New("项目为空")
	}
	root, ok := astraAgentProjectWorkspacePath(project.Id, project.Workspace)
	if !ok {
		return "", errors.New("项目工作区不可用")
	}
	dir := filepath.Join(root, ".astra")
	if fi, err := os.Lstat(dir); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			return "", errors.New(".astra 目录状态异常")
		}
	} else if os.IsNotExist(err) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
	} else {
		return "", err
	}
	rel := fmt.Sprintf(".astra/review-pr-%d.diff", number)
	full, ok := astraAgentReviewSafeFilePath(root, rel)
	if !ok {
		return "", errors.New("diff 文件路径不安全")
	}
	if fi, err := os.Lstat(full); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("diff 文件路径不能是符号链接")
	}
	if err := os.WriteFile(full, []byte(diff), 0o644); err != nil {
		return "", err
	}
	return rel, nil
}

func astraAgentReviewShouldTriggerAction(action string) bool {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "opened", "open", "reopened", "reopen", "synchronize", "sync", "update":
		return true
	default:
		return false
	}
}

func astraAgentReviewBuildPrompt(h *model.AstraAgentGitHook, review *model.AstraAgentReview, rules astraAgentReviewRules, diffRel string, stats astraAgentReviewDiffStats) string {
	var b strings.Builder
	b.WriteString("你正在做 PR/MR 自动代码审查（只读，不要修改任何文件，不要执行写操作）。\n")
	fmt.Fprintf(&b, "仓库：%s\n平台：%s\n编号：#%d\n", h.Repo, h.Provider, review.Number)
	if review.Title != "" {
		fmt.Fprintf(&b, "标题：%s\n", astraAgentTruncateRunes(review.Title, 160))
	}
	fmt.Fprintf(&b, "diff 文件：%s（已在项目工作区；请用 read_file 读取，必要时分段读取）。\n", diffRel)
	fmt.Fprintf(&b, "diff 统计：%d 个文件，新增 %d 行，删除 %d 行%s。\n", len(stats.Files), stats.Additions, stats.Deletions, map[bool]string{true: "（diff 过大已截断，仅审查保留部分）", false: ""}[stats.Truncated])
	b.WriteString("只审查 diff 中新增或修改的行，不要泛泛而谈，不要报告与本次改动无关的历史问题。\n")
	b.WriteString("审查规则（按优先级）：\n")
	for i, rule := range rules.Rules {
		fmt.Fprintf(&b, "%d. %s\n", i+1, astraAgentTruncateRunes(rule, 180))
	}
	if strings.TrimSpace(h.Instructions) != "" {
		fmt.Fprintf(&b, "项目附加要求：%s\n", astraAgentTruncateRunes(strings.TrimSpace(h.Instructions), 500))
	}
	if strings.TrimSpace(rules.Instructions) != "" {
		fmt.Fprintf(&b, "仓库审查规则文件补充：%s\n", astraAgentTruncateRunes(strings.TrimSpace(rules.Instructions), 500))
	}
	fmt.Fprintf(&b, "最多输出 %d 条发现，按严重程度从高到低排序。\n", rules.MaxFindings)
	b.WriteString("最终只输出一个 JSON 对象，不要 markdown 代码块、不要其它说明文字。格式：\n")
	b.WriteString(`{"summary":"不超过300字的中文审查总结","findings":[{"severity":"critical|high|medium|low","path":"仓库相对路径（不带 a/ 或 b/ 前缀）","line":新增行号（整数）, "title":"问题标题","body":"问题说明与修复建议","rule":"命中的规则"}]}` + "\n")
	b.WriteString("必须给出 diff 中真实存在的文件路径和新增行号；没有问题返回空数组。")
	out := b.String()
	if utf8.RuneCountInString(out) > 3950 {
		out = string([]rune(out)[:3950]) + "…"
	}
	return out
}

func astraAgentReviewCreateFailed(project *model.AstraAgentProject, h *model.AstraAgentGitHook, actorId, gitEventId, number int, title, action, errMsg string) *model.AstraAgentReview {
	now := common.GetTimestamp()
	r := &model.AstraAgentReview{
		UserId: actorId, ProjectId: h.ProjectId, HookId: h.Id, GitEventId: gitEventId,
		TeamId: 0, Provider: h.Provider, Repo: h.Repo, Number: number,
		Title: astraAgentTruncateRunes(title, 250), Action: action, Status: "failed",
		Summary: astraAgentTruncateRunes(errMsg, 3000), BlockOn: "high",
		RuleSource: "default", CreatedAt: now, UpdatedAt: now, FinishedAt: now,
	}
	if project != nil {
		r.TeamId = project.TeamId
	}
	if h != nil {
		if v, ok := astraAgentNormalizeReviewBlockOn(h.ReviewBlockOn); ok {
			r.BlockOn = v
		}
	}
	if err := model.CreateAstraAgentReview(r); err == nil {
		astraAgentTeamAudit(nil, r.TeamId, actorId, "review.failed", "review", r.Id, fmt.Sprintf("PR #%d 自动审查未能发起：%s", number, astraAgentTruncateRunes(errMsg, 300)))
	}
	return r
}

// astraAgentReviewLaunch 拉取 diff、落盘、创建只读审查任务并启动后台等待。同步返回审查记录与任务。
func astraAgentReviewLaunch(actorId int, hook *model.AstraAgentGitHook, number int, title, action string, gitEventId int, modelName, group string, maxCostQuotaCap int64) (*model.AstraAgentReview, *model.AstraAgentTask, error) {
	if hook == nil || hook.Id <= 0 || number <= 0 {
		return nil, nil, errors.New("缺少仓库自动化配置或 PR 编号")
	}
	project, role := model.GetAstraAgentProjectAccess(hook.ProjectId, actorId)
	if project == nil || role == "" {
		return nil, nil, &astraAgentGitTaskSkipError{Reason: "绑定项目不存在或无权访问"}
	}
	if model.AstraAgentTeamRoleRank(role) < 2 {
		return nil, nil, &astraAgentGitTaskSkipError{Reason: "只读成员不能触发审查任务"}
	}
	if active, _ := model.FindActiveAstraAgentReview(hook.Id, number); active != nil {
		return active, nil, &astraAgentReviewActiveError{ReviewId: active.Id}
	}
	// 先拉取 diff，失败也留下可排查的失败记录。
	diff, derr := astraAgentReviewFetchDiff(hook, number)
	if derr != nil {
		r := astraAgentReviewCreateFailed(project, hook, actorId, gitEventId, number, title, action, "拉取 PR diff 失败："+derr.Error())
		return r, nil, derr
	}
	rules, ruleSource := astraAgentReviewLoadRules(project, hook)
	diffRel, werr := astraAgentReviewWriteDiff(project, number, diff)
	if werr != nil {
		r := astraAgentReviewCreateFailed(project, hook, actorId, gitEventId, number, title, action, "写入 diff 文件失败："+werr.Error())
		return r, nil, werr
	}
	diffInfo := astraAgentReviewParseDiff(diff)
	diffInfo.Stats.DiffFile = diffRel
	statsJson, _ := json.Marshal(diffInfo.Stats)
	rulesJson, _ := json.Marshal(rules)
	now := common.GetTimestamp()
	review := &model.AstraAgentReview{
		UserId: actorId, TeamId: project.TeamId, ProjectId: project.Id, HookId: hook.Id,
		GitEventId: gitEventId, Provider: hook.Provider, Repo: hook.Repo, Number: number,
		Title: astraAgentTruncateRunes(title, 250), Action: action, Status: "queued",
		BlockOn: rules.BlockOn, RulesJson: string(rulesJson), RuleSource: ruleSource,
		DiffJson: string(statsJson), CreatedAt: now, UpdatedAt: now,
	}
	if err := model.CreateAstraAgentReview(review); err != nil {
		return nil, nil, fmt.Errorf("创建审查记录失败：%v", err)
	}
	mn, grp := strings.TrimSpace(modelName), strings.TrimSpace(group)
	if mn == "" {
		mn = hook.Model
	}
	if grp == "" {
		grp = hook.Group
	}
	prompt := astraAgentReviewBuildPrompt(hook, review, rules, diffRel, diffInfo.Stats)
	task, terr := astraAgentCreateAutomationTask(astraAgentAutoTaskSpec{
		UserId: actorId, ProjectId: project.Id,
		Title:  fmt.Sprintf("[PR审查] %s #%d", hook.Repo, number),
		Prompt: prompt, Model: mn, Group: grp, PermissionMode: "plan", MaxCostQuotaCap: maxCostQuotaCap,
		QueueWeight: astraAgentQueueWeightReview,
	})
	if terr != nil {
		_ = model.UpdateAstraAgentReviewFields(review.Id, map[string]any{
			"status": "failed", "summary": astraAgentTruncateRunes("创建审查任务失败："+terr.Error(), 3000),
			"updated_at": common.GetTimestamp(), "finished_at": common.GetTimestamp(),
		})
		review.Status = "failed"
		review.Summary = "创建审查任务失败：" + terr.Error()
		review.FinishedAt = common.GetTimestamp()
		astraAgentTeamAudit(nil, review.TeamId, actorId, "review.failed", "review", review.Id, fmt.Sprintf("PR #%d 创建审查任务失败：%s", number, astraAgentTruncateRunes(terr.Error(), 300)))
		return review, nil, terr
	}
	_ = model.UpdateAstraAgentReviewFields(review.Id, map[string]any{"task_id": task.Id, "status": "queued", "updated_at": common.GetTimestamp()})
	review.TaskId = task.Id
	astraAgentTeamAudit(nil, review.TeamId, actorId, "review.create", "review", review.Id, fmt.Sprintf("PR #%d 启动自动审查（任务 #%d，阻断阈值 %s，规则来源 %s）", number, task.Id, rules.BlockOn, ruleSource))
	go astraAgentReviewWatchTask(review.Id, task.Id)
	return review, task, nil
}

type astraAgentReviewActiveError struct{ ReviewId int }

func (e *astraAgentReviewActiveError) Error() string {
	return "该 PR 已有自动审查正在进行中"
}

func astraAgentReviewWatchTask(reviewId, taskId int) {
	deadline := time.Now().Add(2 * time.Hour)
	interval := 2 * time.Second
	for time.Now().Before(deadline) {
		task, err := model.GetAstraAgentTaskById(taskId)
		if err == nil && task != nil {
			switch task.Status {
			case "done", "failed", "stopped":
				astraAgentReviewFinish(reviewId, task)
				return
			}
		}
		time.Sleep(interval)
		if interval < 10*time.Second {
			interval += time.Second
		}
	}
	now := common.GetTimestamp()
	r, _ := model.GetAstraAgentReviewById(reviewId)
	if r == nil || r.Status == "done" || r.Status == "failed" {
		return
	}
	_ = model.UpdateAstraAgentReviewFields(reviewId, map[string]any{
		"status": "failed", "summary": "等待审查任务结束超时，未完成回评", "updated_at": now, "finished_at": now,
	})
}

func astraAgentReviewExtractJSON(raw string) (summary string, findings []astraAgentReviewFinding, ok bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil, false
	}
	candidates := []string{}
	if i := strings.Index(raw, "{"); i >= 0 {
		if j := strings.LastIndex(raw, "}"); j > i {
			candidates = append(candidates, raw[i:j+1])
		}
	}
	// 处理 markdown 代码块中的 JSON
	for _, m := range astraAgentReviewFenceJSONRe.FindAllStringSubmatch(raw, -1) {
		if len(m) == 2 {
			candidates = append(candidates, m[1])
		}
	}
	type payload struct {
		Summary  string                    `json:"summary"`
		Findings []astraAgentReviewFinding `json:"findings"`
	}
	for _, c := range candidates {
		var p payload
		dec := json.NewDecoder(strings.NewReader(c))
		if err := dec.Decode(&p); err != nil {
			continue
		}
		return strings.TrimSpace(p.Summary), p.Findings, true
	}
	return "", nil, false
}

func astraAgentReviewNormalizeFindingPath(p string) string {
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	for strings.HasPrefix(p, "./") {
		p = strings.TrimPrefix(p, "./")
	}
	if strings.HasPrefix(p, "a/") || strings.HasPrefix(p, "b/") {
		p = p[2:]
	}
	p = strings.TrimLeft(p, "/")
	return p
}

func astraAgentReviewFinalizeFindings(diffInfo astraAgentReviewDiffInfo, raw []astraAgentReviewFinding, max int) []astraAgentReviewFinding {
	if max <= 0 {
		max = 12
	}
	if max > 30 {
		max = 30
	}
	out := make([]astraAgentReviewFinding, 0, len(raw))
	for _, f := range raw {
		f.Severity = astraAgentReviewNormalizeSeverity(f.Severity)
		f.Path = astraAgentReviewNormalizeFindingPath(f.Path)
		f.Title = astraAgentTruncateRunes(strings.TrimSpace(f.Title), 160)
		f.Body = astraAgentTruncateRunes(strings.TrimSpace(f.Body), 1200)
		f.Rule = astraAgentTruncateRunes(strings.TrimSpace(f.Rule), 120)
		if f.Title == "" && f.Body == "" {
			continue
		}
		if f.Title == "" {
			f.Title = "代码审查发现"
		}
		f.Inline = false
		if f.Path != "" && f.Line > 0 {
			if lines, ok := diffInfo.AddedLines[f.Path]; ok && lines[f.Line] {
				f.Inline = true
			}
		}
		out = append(out, f)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return astraAgentReviewSeverityRank(out[i].Severity) > astraAgentReviewSeverityRank(out[j].Severity)
	})
	if len(out) > max {
		out = out[:max]
	}
	return out
}

func astraAgentReviewMarkdown(review *model.AstraAgentReview, findings []astraAgentReviewFinding) string {
	label := map[string]string{"pass": "PASS（通过）", "warn": "WARN（有建议）", "block": "BLOCK（阻断合并）"}[review.Verdict]
	if label == "" {
		label = review.Verdict
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## 🤖 Astra Agent PR 审查结果\n\n")
	fmt.Fprintf(&b, "**质量门禁：%s** ｜ 阻断阈值：`%s`\n\n", label, review.BlockOn)
	if strings.TrimSpace(review.Summary) != "" {
		b.WriteString(strings.TrimSpace(review.Summary))
		b.WriteString("\n\n")
	}
	if len(findings) == 0 {
		b.WriteString("本次 diff 未发现需要报告的问题。\n")
	} else {
		fmt.Fprintf(&b, "### 发现的问题（%d）\n\n", len(findings))
		for i, f := range findings {
			loc := ""
			if f.Path != "" {
				loc = f.Path
				if f.Line > 0 {
					loc = fmt.Sprintf("%s:%d", f.Path, f.Line)
				}
				loc = " `" + loc + "`"
			}
			fmt.Fprintf(&b, "%d. **[%s] %s**%s\n   %s\n", i+1, strings.ToUpper(f.Severity), f.Title, loc, strings.ReplaceAll(f.Body, "\n", "\n   "))
		}
	}
	fmt.Fprintf(&b, "\n<!-- astra-review:%d:%s -->\n", review.Id, review.Verdict)
	return b.String()
}

func astraAgentReviewPostJSON(method, endpoint string, headers map[string]string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(method, endpoint, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "astra-agent-review")
	for k, v := range headers {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("远端返回 HTTP %d：%s", resp.StatusCode, astraAgentTruncateRunes(strings.TrimSpace(string(body)), 200))
	}
	return nil
}

func astraAgentReviewPost(h *model.AstraAgentGitHook, review *model.AstraAgentReview, findings []astraAgentReviewFinding) error {
	base := astraAgentReviewProviderBase(h)
	repo := strings.Trim(strings.TrimSpace(h.Repo), "/")
	if base == "" || repo == "" {
		return errors.New("仓库或 API 地址为空")
	}
	body := astraAgentReviewMarkdown(review, findings)
	switch h.Provider {
	case "github":
		comments := make([]map[string]any, 0, len(findings))
		for _, f := range findings {
			if !f.Inline || f.Path == "" || f.Line <= 0 {
				continue
			}
			text := fmt.Sprintf("**[%s] %s**\n\n%s", strings.ToUpper(f.Severity), f.Title, f.Body)
			if f.Rule != "" {
				text += "\n\n规则：" + f.Rule
			}
			comments = append(comments, map[string]any{
				"path": f.Path, "line": f.Line, "side": "RIGHT", "body": astraAgentTruncateRunes(text, 2500),
			})
		}
		event := "COMMENT"
		if review.Verdict == "block" {
			event = "REQUEST_CHANGES"
		}
		payload := map[string]any{"body": astraAgentTruncateRunes(body, 60000), "event": event}
		if len(comments) > 0 {
			payload["comments"] = comments
		}
		token, err := astraAgentGitHubAuthToken(h)
		if err != nil {
			return err
		}
		endpoint := fmt.Sprintf("%s/repos/%s/pulls/%d/reviews", base, repo, review.Number)
		headers := map[string]string{
			"Authorization":        "Bearer " + token,
			"Accept":               "application/vnd.github+json",
			"X-GitHub-Api-Version": "2022-11-28",
		}
		return astraAgentReviewPostJSON(http.MethodPost, endpoint, headers, payload)
	case "gitlab":
		return astraAgentReviewPostGitLab(h, review, findings, body)
	default:
		return fmt.Errorf("%s 暂不支持自动发布审查结果", h.Provider)
	}
}

func astraAgentReviewFinish(reviewId int, task *model.AstraAgentTask) {
	review, _ := model.GetAstraAgentReviewById(reviewId)
	if review == nil {
		return
	}
	if task == nil {
		task = &model.AstraAgentTask{}
	}
	now := common.GetTimestamp()
	h, _ := model.GetAstraAgentGitHook(review.HookId)
	project, _ := model.GetAstraAgentProjectById(review.ProjectId)
	diffInfo := astraAgentReviewDiffInfo{AddedLines: map[string]map[int]bool{}}
	var storedStats astraAgentReviewDiffStats
	if strings.TrimSpace(review.DiffJson) != "" && json.Unmarshal([]byte(review.DiffJson), &storedStats) == nil {
		// 重新读 diff 文件以校验行号；文件被清理时退回空校验，发现仍会出现在汇总评论里。
		if project != nil {
			root, ok := astraAgentProjectWorkspacePath(project.Id, project.Workspace)
			if ok && storedStats.DiffFile != "" {
				if full, ok2 := astraAgentReviewSafeFilePath(root, storedStats.DiffFile); ok2 {
					if raw, err := os.ReadFile(full); err == nil {
						diffInfo = astraAgentReviewParseDiff(string(raw))
					}
				}
			}
		}
	}
	rules := astraAgentDefaultReviewRules(review.BlockOn)
	if strings.TrimSpace(review.RulesJson) != "" {
		_ = json.Unmarshal([]byte(review.RulesJson), &rules)
	}
	status := "done"
	verdict := "warn"
	summary := ""
	findings := []astraAgentReviewFinding{}
	parseOK := false
	if task.Status == "done" {
		s, rawFindings, ok := astraAgentReviewExtractJSON(task.Result)
		parseOK = ok
		if ok {
			summary = astraAgentTruncateRunes(s, 2400)
			findings = astraAgentReviewFinalizeFindings(diffInfo, rawFindings, rules.MaxFindings)
			if summary == "" {
				if len(findings) == 0 {
					summary = "本次 diff 未发现需要报告的问题。"
				} else {
					summary = fmt.Sprintf("共发现 %d 个问题，请查看下方明细。", len(findings))
				}
			}
			verdict = astraAgentReviewVerdict(review.BlockOn, findings)
		} else {
			summary = "审查任务已完成，但结果未能解析为结构化 JSON，以下为模型原始输出摘要：\n\n" + astraAgentTruncateRunes(strings.TrimSpace(task.Result), 1800)
			verdict = "warn"
			status = "done"
		}
	} else {
		status = "failed"
		verdict = ""
		msg := strings.TrimSpace(task.Error)
		if msg == "" {
			msg = "任务状态：" + task.Status
		}
		summary = "审查任务未成功完成：" + astraAgentTruncateRunes(msg, 1800)
	}
	if !parseOK && status == "done" && len(findings) == 0 {
		// 保持 verdict 为 warn，避免把解析失败误报成通过
		verdict = "warn"
	}
	// 先把解析结论写入但保持 queued，待回评与门禁状态回写全部完成后，再一次性落 status=done，
	// 避免轮询方（前端/CI/E2E）看到 done 时 posted/gate 字段尚未写入。
	findingsJson, _ := json.Marshal(findings)
	fields := map[string]any{
		"verdict": verdict, "summary": summary,
		"findings_json": string(findingsJson), "cost_quota": task.CostQuota,
		"updated_at": now,
	}
	_ = model.UpdateAstraAgentReviewFields(review.Id, fields)
	review.Status, review.Verdict, review.Summary = status, verdict, summary
	review.FindingsJson = string(findingsJson)
	review.CostQuota = task.CostQuota
	posted := false
	postErr := ""
	if status != "done" {
		postErr = "审查任务未完成，未回评"
	} else if h == nil || !h.Enabled {
		postErr = "仓库自动化配置不可用，仅保存审查记录"
	} else if !h.AutoComment {
		postErr = "已关闭自动回评，仅保存审查记录"
	} else if !astraAgentGitHubWriteReady(h) {
		postErr = "未配置访问令牌或 GitHub App 凭据，无法回评；审查结果已保存"
	} else if perr := astraAgentReviewPost(h, review, findings); perr != nil {
		postErr = "回评失败：" + astraAgentTruncateRunes(perr.Error(), 400)
	} else {
		posted = true
	}
	gateState := ""
	gatePosted := false
	gateErr := ""
	gateSha := ""
	if status == "done" {
		gateState = astraAgentReviewGateStateForVerdict(verdict)
		if h == nil || !h.Enabled {
			gateErr = "仓库自动化配置不可用，未回写提交状态"
		} else if !astraAgentGitHubWriteReady(h) {
			gateErr = "未配置访问令牌或 GitHub App 凭据，未回写提交状态"
		} else {
			if pr, gerr := astraAgentReviewPostGateStatus(h, review); gerr != nil {
				gateErr = "提交状态回写失败：" + astraAgentTruncateRunes(gerr.Error(), 400)
			} else {
				gatePosted = true
				if pr != nil {
					gateSha = pr.HeadSHA
				}
			}
		}
	} else {
		gateErr = "审查任务未完成，未回写提交状态"
	}
	finalNow := common.GetTimestamp()
	updateDone := map[string]any{
		"status": status, "finished_at": finalNow,
		"posted": posted, "post_error": postErr,
		"gate_context": astraAgentGateContext, "gate_state": gateState, "gate_sha": gateSha,
		"gate_posted": gatePosted, "gate_error": gateErr,
		"updated_at": finalNow,
	}
	_ = model.UpdateAstraAgentReviewFields(review.Id, updateDone)
	review.Posted, review.PostError = posted, postErr
	review.GateContext, review.GateState, review.GateSha, review.GatePosted, review.GateError = astraAgentGateContext, gateState, gateSha, gatePosted, gateErr
	if review.GitEventId > 0 {
		evStatus := "review_done"
		message := "自动审查完成：" + verdict + fmt.Sprintf("，共 %d 条发现", len(findings))
		if verdict == "block" {
			evStatus = "review_blocked"
		}
		if status != "done" {
			evStatus = "review_failed"
			message = "自动审查未成功完成"
		}
		if posted {
			message += "；已回评到 PR/MR"
		} else if postErr != "" {
			message += "；" + postErr
		}
		_ = model.UpdateAstraAgentGitEvent(review.GitEventId, map[string]any{
			"status": evStatus, "message": astraAgentTruncateRunes(message, 800),
			"comment_posted": posted, "comment_checked": true, "updated_at": common.GetTimestamp(),
		})
	}
	detail := fmt.Sprintf("PR #%d 审查完成：%s，共 %d 条发现", review.Number, verdict, len(findings))
	if status != "done" {
		detail = fmt.Sprintf("PR #%d 审查任务未完成：%s", review.Number, astraAgentTruncateRunes(summary, 240))
	}
	astraAgentTeamAudit(nil, review.TeamId, review.UserId, "review.complete", "review", review.Id, detail)
}

func astraAgentReviewDTO(r *model.AstraAgentReview) gin.H {
	findings := []astraAgentReviewFinding{}
	if strings.TrimSpace(r.FindingsJson) != "" {
		_ = json.Unmarshal([]byte(r.FindingsJson), &findings)
	}
	counts := map[string]int{"critical": 0, "high": 0, "medium": 0, "low": 0}
	for _, f := range findings {
		sev := astraAgentReviewNormalizeSeverity(f.Severity)
		counts[sev]++
	}
	var stats astraAgentReviewDiffStats
	if strings.TrimSpace(r.DiffJson) != "" {
		_ = json.Unmarshal([]byte(r.DiffJson), &stats)
	}
	h := gin.H{
		"id": r.Id, "user_id": r.UserId, "team_id": r.TeamId, "project_id": r.ProjectId,
		"hook_id": r.HookId, "git_event_id": r.GitEventId, "task_id": r.TaskId, "fix_task_id": r.FixTaskId,
		"fix_branch": r.FixBranch, "fix_remote_ref": r.FixRemoteRef, "fix_remote_sha": r.FixRemoteSha,
		"fix_commit": r.FixCommit, "fix_pushed": r.FixPushed, "fix_push_error": r.FixPushError,
		"provider": r.Provider, "repo": r.Repo, "number": r.Number, "title": r.Title,
		"action": r.Action, "status": r.Status, "verdict": r.Verdict, "block_on": r.BlockOn,
		"summary": r.Summary, "findings": findings, "counts": counts,
		"rule_source": r.RuleSource, "diff_stats": stats, "posted": r.Posted,
		"post_error": r.PostError, "gate_context": r.GateContext, "gate_state": r.GateState,
		"gate_sha": r.GateSha, "gate_posted": r.GatePosted, "gate_error": r.GateError,
		"cost_quota": r.CostQuota,
		"created_at": r.CreatedAt, "updated_at": r.UpdatedAt, "finished_at": r.FinishedAt,
	}
	if r.FixTaskId > 0 {
		if ft, _ := model.GetAstraAgentTaskById(r.FixTaskId); ft != nil {
			h["fix_task_status"] = ft.Status
			if h["fix_branch"] == "" {
				h["fix_branch"] = ft.Branch
			}
		}
	}
	return h
}

func AstraAgentListReviews(c *gin.Context) {
	userId := c.GetInt("id")
	projectId, _ := strconv.Atoi(c.Query("project_id"))
	hookId, _ := strconv.Atoi(c.Query("hook_id"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	list, err := model.ListAstraAgentReviewsAccessible(userId, projectId, hookId, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "读取审查记录失败"})
		return
	}
	items := make([]gin.H, 0, len(list))
	for _, r := range list {
		items = append(items, astraAgentReviewDTO(r))
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items})
}

func AstraAgentGetReview(c *gin.Context) {
	userId := c.GetInt("id")
	id, _ := strconv.Atoi(c.Param("id"))
	r, _ := model.GetAstraAgentReviewById(id)
	if r == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "审查记录不存在"})
		return
	}
	if r.UserId != userId {
		if p, role := model.GetAstraAgentProjectAccess(r.ProjectId, userId); p == nil || role == "" {
			c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "审查记录不存在"})
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraAgentReviewDTO(r)})
}

func AstraAgentReviewManualTrigger(c *gin.Context) {
	userId := c.GetInt("id")
	var req struct {
		HookId int `json:"hook_id"`
		Number int `json:"number"`
		Pull   int `json:"pull_number"`
	}
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	if req.Number <= 0 {
		req.Number = req.Pull
	}
	if req.HookId <= 0 || req.Number <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请填写 hook_id 和 PR/MR 编号"})
		return
	}
	h, _ := model.GetAstraAgentGitHook(req.HookId)
	if h == nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "仓库自动化配置不存在"})
		return
	}
	project, role := model.GetAstraAgentProjectAccess(h.ProjectId, userId)
	if project == nil || role == "" {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "仓库自动化配置不存在"})
		return
	}
	if model.AstraAgentTeamRoleRank(role) < 2 {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "只读成员不能触发审查任务"})
		return
	}
	if !h.Enabled {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "仓库自动化配置已停用"})
		return
	}
	review, task, err := astraAgentReviewLaunch(userId, h, req.Number, "", "manual", 0, "", "", 0)
	if err != nil {
		var active *astraAgentReviewActiveError
		if errors.As(err, &active) {
			c.JSON(http.StatusConflict, gin.H{"success": false, "message": err.Error(), "data": gin.H{"review_id": active.ReviewId}})
			return
		}
		status := http.StatusBadRequest
		var skip *astraAgentGitTaskSkipError
		if !errors.As(err, &skip) {
			status = http.StatusBadGateway
		}
		payload := gin.H{"success": false, "message": err.Error()}
		if review != nil {
			payload["data"] = astraAgentReviewDTO(review)
		}
		c.JSON(status, payload)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"review": astraAgentReviewDTO(review), "task_id": task.Id}, "message": "已启动 PR/MR 自动审查"})
}

func AstraAgentCICreateReview(c *gin.Context) {
	userId := c.GetInt("id")
	tokenId := c.GetInt("ci_token_id")
	ciProject := c.GetInt("ci_project_id")
	if userId == 0 || tokenId == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请使用 CI 令牌访问"})
		return
	}
	var req struct {
		HookId int `json:"hook_id"`
		Number int `json:"number"`
		Pull   int `json:"pull_number"`
	}
	if err := astraAgentBindJSONLimited(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": astraAgentBindErrorMessage(err)})
		return
	}
	if req.Number <= 0 {
		req.Number = req.Pull
	}
	if req.HookId <= 0 || req.Number <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请填写 hook_id 和 PR/MR 编号"})
		return
	}
	h, _ := model.GetAstraAgentGitHook(req.HookId)
	if h == nil || h.ProjectId != ciProject {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "该 CI 令牌仅能触发其绑定项目的审查配置"})
		return
	}
	if !h.Enabled {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "仓库自动化配置已停用"})
		return
	}
	capQuota := int64(c.GetInt64("ci_max_cost_quota"))
	if capQuota <= 0 {
		capQuota = int64(math.Ceil(astraAgentDefaultMaxCostCNY * astraAgentQuotaPerCNY))
	}
	review, task, err := astraAgentReviewLaunch(userId, h, req.Number, "", "ci", 0, c.GetString("ci_token_model"), c.GetString("ci_token_group"), capQuota)
	if err != nil {
		var active *astraAgentReviewActiveError
		if errors.As(err, &active) {
			c.JSON(http.StatusConflict, gin.H{"success": false, "message": err.Error(), "data": gin.H{"review_id": active.ReviewId}})
			return
		}
		status := http.StatusBadRequest
		var skip *astraAgentGitTaskSkipError
		if !errors.As(err, &skip) {
			status = http.StatusBadGateway
		}
		payload := gin.H{"success": false, "message": err.Error()}
		if review != nil {
			payload["data"] = astraAgentReviewDTO(review)
		}
		c.JSON(status, payload)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"review": astraAgentReviewDTO(review), "task_id": task.Id}, "message": "已启动 PR/MR 自动审查"})
}

func AstraAgentCIGetReview(c *gin.Context) {
	ciProject := c.GetInt("ci_project_id")
	id, _ := strconv.Atoi(c.Param("id"))
	r, _ := model.GetAstraAgentReviewById(id)
	if r == nil || r.ProjectId != ciProject {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "审查记录不存在"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": astraAgentReviewDTO(r)})
}

// astraAgentReviewResumePending 服务启动后恢复等待中的审查回评（避免进程重启丢失回评）。
func astraAgentReviewResumePending() {
	list, err := model.ListAstraAgentReviewsByStatus([]string{"queued", "running"}, 50)
	if err != nil {
		return
	}
	for _, r := range list {
		if r.TaskId > 0 {
			go astraAgentReviewWatchTask(r.Id, r.TaskId)
		}
	}
}
