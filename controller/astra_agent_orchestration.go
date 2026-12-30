package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
)

// ---------- P5：异步后台子 Agent 注册表与查询/等待/停止工具 ----------

var (
	astraAgentBgSubMu  sync.Mutex
	astraAgentBgRuns   = map[int]astraAgentBgRun{}
	astraAgentBgByTask = map[int]map[int]struct{}{}
)

type astraAgentBgRun struct {
	taskId int
	cancel context.CancelFunc
}

func astraAgentRegisterBackgroundSubtask(taskId, subId int, cancel context.CancelFunc) {
	if taskId <= 0 || subId <= 0 {
		return
	}
	astraAgentBgSubMu.Lock()
	defer astraAgentBgSubMu.Unlock()
	astraAgentBgRuns[subId] = astraAgentBgRun{taskId: taskId, cancel: cancel}
	m := astraAgentBgByTask[taskId]
	if m == nil {
		m = map[int]struct{}{}
		astraAgentBgByTask[taskId] = m
	}
	m[subId] = struct{}{}
}

func astraAgentUnregisterBackgroundSubtask(taskId, subId int) {
	astraAgentBgSubMu.Lock()
	defer astraAgentBgSubMu.Unlock()
	delete(astraAgentBgRuns, subId)
	if m := astraAgentBgByTask[taskId]; m != nil {
		delete(m, subId)
		if len(m) == 0 {
			delete(astraAgentBgByTask, taskId)
		}
	}
}

func astraAgentCancelBackgroundSubtask(subId int) bool {
	astraAgentBgSubMu.Lock()
	run, ok := astraAgentBgRuns[subId]
	astraAgentBgSubMu.Unlock()
	if !ok {
		return false
	}
	run.cancel()
	return true
}

// astraAgentCancelBackgroundSubtasks 在用户停止主任务时一并取消该任务的后台子 Agent。
func astraAgentCancelBackgroundSubtasks(taskId int) {
	astraAgentBgSubMu.Lock()
	m := astraAgentBgByTask[taskId]
	cancels := make([]context.CancelFunc, 0, len(m))
	for subId := range m {
		if run, ok := astraAgentBgRuns[subId]; ok {
			cancels = append(cancels, run.cancel)
		}
	}
	astraAgentBgSubMu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

func astraAgentBackgroundSubtasksBlocking(taskId int) string {
	subs := model.ListAstraAgentSubtasks(taskId)
	active := make([]string, 0, len(subs))
	for _, sub := range subs {
		if sub == nil || !sub.Background {
			continue
		}
		if sub.Status == "queued" || sub.Status == "running" {
			active = append(active, fmt.Sprintf("#%d %s（%s）", sub.Id, sub.Role, sub.Status))
		}
	}
	if len(active) == 0 {
		return ""
	}
	return "仍有 " + strconv.Itoa(len(active)) + " 个后台子 Agent 正在运行：" + strings.Join(active, "、") + "。请先调用 subagent_wait（可指定 subtask_id 或留空等待全部，timeout_sec 最大 300）获取结果并汇总；不再需要时用 subagent_stop 停止，然后再调用 finish。"
}

func astraAgentSubtaskStatusLabel(status string) string {
	switch status {
	case "done":
		return "已完成"
	case "failed":
		return "失败"
	case "stopped":
		return "已停止"
	case "queued":
		return "排队中"
	default:
		return "进行中"
	}
}

func astraAgentFormatSubtask(sub *model.AstraAgentSubtask, maxChars int) string {
	if sub == nil {
		return ""
	}
	if maxChars <= 0 {
		maxChars = 6000
	}
	role := sub.Role
	if role == "" {
		role = "general"
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("subtask_id=%d role=%s(%s) status=%s(%s) steps=%d duration_ms=%d", sub.Id, role, astraAgentSubagentRoleLabel(role), sub.Status, astraAgentSubtaskStatusLabel(sub.Status), sub.StepCount, sub.DurationMs))
	if sub.Background {
		b.WriteString(" background=true")
	}
	if sub.Workflow != "" {
		b.WriteString(" workflow=" + sub.Workflow)
	}
	if sub.Phase != "" {
		b.WriteString(" phase=" + sub.Phase)
	}
	b.WriteString("\n任务：" + sub.Prompt)
	if sub.FilesJson != "" {
		files := []string{}
		if json.Unmarshal([]byte(sub.FilesJson), &files) == nil && len(files) > 0 {
			b.WriteString("\n已合并文件：" + strings.Join(files, "、"))
		}
	}
	if sub.ConflictsJson != "" {
		conflicts := []string{}
		if json.Unmarshal([]byte(sub.ConflictsJson), &conflicts) == nil && len(conflicts) > 0 {
			b.WriteString("\n冲突文件：" + strings.Join(conflicts, "、"))
		}
	}
	if strings.TrimSpace(sub.Error) != "" {
		b.WriteString("\n错误：" + sub.Error)
	}
	if strings.TrimSpace(sub.Result) != "" {
		b.WriteString("\n结果：\n" + astraTruncate(strings.TrimSpace(sub.Result), maxChars))
	} else if sub.Status == "queued" || sub.Status == "running" {
		b.WriteString("\n结果：仍在执行中，稍后再次查询或使用 subagent_wait 等待。")
	}
	return b.String()
}

func astraAgentSubtaskOwned(env astraAgentToolEnv, id int) (*model.AstraAgentSubtask, error) {
	sub := model.GetAstraAgentSubtask(id)
	if sub == nil || sub.ParentTaskId != env.TaskID || (sub.UserId != 0 && env.UserID != 0 && sub.UserId != env.UserID) {
		return nil, fmt.Errorf("子任务 #%d 不存在或不属于当前任务", id)
	}
	return sub, nil
}

func astraAgentSubtaskOutput(env astraAgentToolEnv, inputStr string) (string, error) {
	var a struct {
		SubtaskId int `json:"subtask_id"`
		MaxChars  int `json:"max_chars"`
	}
	_ = json.Unmarshal([]byte(strings.TrimSpace(inputStr)), &a)
	if a.SubtaskId <= 0 {
		if n, err := strconv.Atoi(strings.TrimSpace(inputStr)); err == nil {
			a.SubtaskId = n
		}
	}
	if a.SubtaskId > 0 {
		sub, err := astraAgentSubtaskOwned(env, a.SubtaskId)
		if err != nil {
			return "", err
		}
		return astraAgentFormatSubtask(sub, a.MaxChars), nil
	}
	subs := model.ListAstraAgentSubtasks(env.TaskID)
	if len(subs) == 0 {
		return "当前任务还没有子 Agent 子任务。", nil
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("当前任务共有 %d 个子 Agent 子任务：\n", len(subs)))
	for _, sub := range subs {
		if sub == nil {
			continue
		}
		tags := ""
		if sub.Background {
			tags += " [后台]"
		}
		if sub.Workflow != "" {
			tags += " [工作流:" + sub.Workflow + "]"
		}
		resultPreview := astraTruncate(strings.TrimSpace(sub.Result), 240)
		if resultPreview == "" && strings.TrimSpace(sub.Error) != "" {
			resultPreview = "错误：" + astraTruncate(sub.Error, 200)
		}
		b.WriteString(fmt.Sprintf("- #%d %s/%s status=%s(%s) steps=%d%s", sub.Id, sub.Role, astraAgentSubagentRoleLabel(sub.Role), sub.Status, astraAgentSubtaskStatusLabel(sub.Status), sub.StepCount, tags))
		if resultPreview != "" {
			b.WriteString(" | " + strings.ReplaceAll(resultPreview, "\n", " "))
		}
		b.WriteString("\n")
	}
	b.WriteString("\n用 subagent_output {\"subtask_id\":ID} 查看某个子任务的完整结果。")
	return b.String(), nil
}

func astraAgentSubtaskWait(env astraAgentToolEnv, inputStr string) (string, error) {
	var a struct {
		SubtaskId  int `json:"subtask_id"`
		TimeoutSec int `json:"timeout_sec"`
	}
	_ = json.Unmarshal([]byte(strings.TrimSpace(inputStr)), &a)
	if a.TimeoutSec <= 0 {
		a.TimeoutSec = 120
	}
	if a.TimeoutSec > 300 {
		a.TimeoutSec = 300
	}
	if a.SubtaskId > 0 {
		if _, err := astraAgentSubtaskOwned(env, a.SubtaskId); err != nil {
			return "", err
		}
	}
	deadline := time.NewTimer(time.Duration(a.TimeoutSec) * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	started := time.Now()
	for {
		if a.SubtaskId > 0 {
			sub := model.GetAstraAgentSubtask(a.SubtaskId)
			if sub != nil && sub.Status != "queued" && sub.Status != "running" {
				return fmt.Sprintf("已等待 %.1fs。\n%s", time.Since(started).Seconds(), astraAgentFormatSubtask(sub, 8000)), nil
			}
		} else {
			subs := model.ListAstraAgentSubtasks(env.TaskID)
			active := 0
			bg := 0
			for _, sub := range subs {
				if sub != nil && sub.Background {
					bg++
					if sub.Status == "queued" || sub.Status == "running" {
						active++
					}
				}
			}
			if active == 0 {
				if bg == 0 {
					return "当前任务没有后台子 Agent；可调用 subagent_output 查看已完成的子任务。", nil
				}
				var b strings.Builder
				b.WriteString(fmt.Sprintf("已等待 %.1fs，全部 %d 个后台子 Agent 已结束：\n\n", time.Since(started).Seconds(), bg))
				for _, sub := range subs {
					if sub != nil && sub.Background {
						b.WriteString(astraAgentFormatSubtask(sub, 4500) + "\n\n")
					}
				}
				return strings.TrimSpace(b.String()), nil
			}
		}
		select {
		case <-env.Ctx.Done():
			return "", env.Ctx.Err()
		case <-deadline.C:
			if a.SubtaskId > 0 {
				sub := model.GetAstraAgentSubtask(a.SubtaskId)
				return fmt.Sprintf("等待超时（%d 秒），子任务仍在执行：\n%s", a.TimeoutSec, astraAgentFormatSubtask(sub, 3000)), nil
			}
			var b strings.Builder
			b.WriteString(fmt.Sprintf("等待超时（%d 秒），仍有后台子 Agent 运行中，可再次调用 subagent_wait 继续等待：\n", a.TimeoutSec))
			for _, sub := range model.ListAstraAgentSubtasks(env.TaskID) {
				if sub != nil && sub.Background && (sub.Status == "queued" || sub.Status == "running") {
					b.WriteString(astraAgentFormatSubtask(sub, 800) + "\n\n")
				}
			}
			return strings.TrimSpace(b.String()), nil
		case <-ticker.C:
		}
	}
}

func astraAgentSubtaskStop(env astraAgentToolEnv, inputStr string) (string, error) {
	var a struct {
		SubtaskId int `json:"subtask_id"`
	}
	_ = json.Unmarshal([]byte(strings.TrimSpace(inputStr)), &a)
	if a.SubtaskId <= 0 {
		if n, err := strconv.Atoi(strings.TrimSpace(inputStr)); err == nil {
			a.SubtaskId = n
		}
	}
	if a.SubtaskId <= 0 {
		return "", fmt.Errorf("subagent_stop 需要 subtask_id")
	}
	sub, err := astraAgentSubtaskOwned(env, a.SubtaskId)
	if err != nil {
		return "", err
	}
	if sub.Status != "queued" && sub.Status != "running" {
		return fmt.Sprintf("子任务 #%d 已经结束（%s），无需停止。", sub.Id, astraAgentSubtaskStatusLabel(sub.Status)), nil
	}
	if !sub.Background {
		return "", fmt.Errorf("只能停止后台子 Agent；同步子 Agent 会随当前工具调用一起结束")
	}
	if !astraAgentCancelBackgroundSubtask(sub.Id) {
		return "", fmt.Errorf("子任务 #%d 当前没有可停止的运行实例（可能已结束或服务已重启）", sub.Id)
	}
	now := common.GetTimestamp()
	if model.DB != nil {
		_ = model.UpdateAstraAgentSubtask(sub.Id, map[string]any{"status": "stopped", "error": "已手动停止", "finished_at": now})
	}
	astraAgentEventPublish(env.TaskID)
	astraTraceEvent(env.TaskID, "subagent_stopped", map[string]any{"subtask_id": sub.Id, "role": sub.Role}, 0)
	return fmt.Sprintf("已停止后台子 Agent #%d（%s）。", sub.Id, sub.Role), nil
}

// ---------- P5：多 Agent 工作流模板与自定义 DAG 编排 ----------

type astraAgentWorkflowStep struct {
	ID        string   `json:"id"`
	Role      string   `json:"role"`
	Task      string   `json:"task"`
	Context   string   `json:"context"`
	DependsOn []string `json:"depends_on"`
	MaxSteps  int      `json:"max_steps"`
}

type astraAgentWorkflowArgs struct {
	Template string                   `json:"template"`
	Task     string                   `json:"task"`
	Context  string                   `json:"context"`
	Steps    []astraAgentWorkflowStep `json:"steps"`
	MaxSteps int                      `json:"max_steps"`
	Params   map[string]string        `json:"params,omitempty"`
}

// astraAgentRecipe 是可持久化、可参数复用的工作流配方（对标 Goose recipes，存放在工作区 .astra/recipes/<name>.json）。
type astraAgentRecipe struct {
	Title       string                   `json:"title,omitempty"`
	Description string                   `json:"description,omitempty"`
	Parameters  []string                 `json:"parameters,omitempty"`
	MaxSteps    int                      `json:"max_steps,omitempty"`
	Steps       []astraAgentWorkflowStep `json:"steps"`
}

func astraAgentRecipeNameValid(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return true
}

// astraAgentLoadRecipe 读取工作区 recipe 并替换 {{参数}} 占位符；缺少必填参数时报错。
func astraAgentLoadRecipe(workspaceDir, name string, params map[string]string) (astraAgentWorkflowArgs, error) {
	var a astraAgentWorkflowArgs
	name = strings.ToLower(strings.TrimSpace(name))
	if !astraAgentRecipeNameValid(name) {
		return a, fmt.Errorf("recipe 名称非法：%s", name)
	}
	path := filepath.Join(workspaceDir, ".astra", "recipes", name+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		return a, fmt.Errorf("未知工作流模板：%s（内置 research_report、implement_test、dual_review，或在工作区 .astra/recipes/%s.json 定义 recipe）", name, name)
	}
	var rec astraAgentRecipe
	if err := json.Unmarshal(data, &rec); err != nil {
		return a, fmt.Errorf("recipe %s 解析失败：%v", name, err)
	}
	for _, p := range rec.Parameters {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if _, ok := params[p]; !ok {
			return a, fmt.Errorf("recipe %s 缺少必填参数：%s", name, p)
		}
	}
	repl := strings.NewReplacer()
	pairs := make([]string, 0, len(params)*2)
	for k, v := range params {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		pairs = append(pairs, "{{"+k+"}}", v)
	}
	repl = strings.NewReplacer(pairs...)
	steps := make([]astraAgentWorkflowStep, 0, len(rec.Steps))
	for _, st := range rec.Steps {
		st.Task = repl.Replace(st.Task)
		st.Context = repl.Replace(st.Context)
		steps = append(steps, st)
	}
	a = astraAgentWorkflowArgs{Template: name, Task: params["task"], Context: params["context"], Steps: steps, MaxSteps: rec.MaxSteps}
	if a.MaxSteps <= 0 {
		a.MaxSteps = 6
	}
	return a, nil
}

func astraAgentWorkflowTemplateSteps(tpl, task, context string) ([]astraAgentWorkflowStep, string, error) {
	tpl = strings.ToLower(strings.TrimSpace(tpl))
	task = strings.TrimSpace(task)
	switch tpl {
	case "research_report":
		if task == "" {
			return nil, tpl, fmt.Errorf("research_report 工作流需要 task 参数说明研究主题")
		}
		return []astraAgentWorkflowStep{
			{ID: "research", Role: "researcher", Task: "围绕以下主题做只读调研，输出关键结论、证据来源链接、关键数据、风险与未知项：\n" + task, Context: context},
			{ID: "review", Role: "reviewer", Task: "审查上游研究结论：逐条核查来源是否支撑结论、是否存在矛盾/过时信息或遗漏的关键问题；给出修正后的要点清单与仍需补充的信息。", DependsOn: []string{"research"}},
		}, tpl, nil
	case "implement_test":
		if task == "" {
			return nil, tpl, fmt.Errorf("implement_test 工作流需要 task 参数说明要实现的目标")
		}
		return []astraAgentWorkflowStep{
			{ID: "implement", Role: "coder", Task: "在当前工作区实现以下任务，完成后说明修改的文件与关键实现思路：\n" + task, Context: context},
			{ID: "review", Role: "reviewer", Task: "审查上游实现：检查正确性、边界条件、安全与可维护性问题，按严重程度列出 文件:行、影响与修改建议。", DependsOn: []string{"implement"}},
			{ID: "test", Role: "tester", Task: "针对上游实现检查并运行测试：先用 1-2 步查看改动文件；若有可运行代码/测试，编写或运行测试覆盖正常、边界与错误输入；若只是静态文本/配置而无可执行逻辑，核对内容后直接 finish 给出测试结论，不要反复尝试。报告执行的测试命令、通过/失败结果与修复建议。", DependsOn: []string{"implement"}},
		}, tpl, nil
	case "dual_review":
		if task == "" {
			return nil, tpl, fmt.Errorf("dual_review 工作流需要 task 参数说明审查对象/目标")
		}
		return []astraAgentWorkflowStep{
			{ID: "correctness", Role: "reviewer", Task: "从正确性与安全角度做只读审查（逻辑错误、边界条件、注入/权限/密钥泄露等），按严重程度列出问题与 文件:行。审查对象：" + task, Context: context},
			{ID: "quality", Role: "reviewer", Task: "从可维护性与测试充分性角度做只读审查（结构、命名、重复、错误处理、缺失测试），按严重程度列出问题与 文件:行。审查对象：" + task, Context: context},
		}, tpl, nil
	default:
		return nil, tpl, fmt.Errorf("未知工作流模板：%s（可选 research_report、implement_test、dual_review，或直接传 steps 自定义）", tpl)
	}
}

func astraAgentWorkflowParseArgs(inputStr string) (astraAgentWorkflowArgs, error) {
	var a astraAgentWorkflowArgs
	raw := strings.TrimSpace(inputStr)
	if raw == "" || !strings.HasPrefix(raw, "{") {
		// 兼容直接传一段任务文本：默认走 implement_test 也可以，但这里要求明确模板更安全。
		return a, fmt.Errorf("run_workflow 需要 JSON 参数：{\"template\":\"research_report|implement_test|dual_review\",\"task\":\"...\"} 或 {\"steps\":[{\"id\":\"...\",\"role\":\"...\",\"task\":\"...\",\"depends_on\":[...]}]}")
	}
	if err := json.Unmarshal([]byte(raw), &a); err != nil {
		return a, fmt.Errorf("run_workflow 参数 JSON 解析失败：%v", err)
	}
	return a, nil
}

func astraAgentWorkflowNormalizeAndValidate(a astraAgentWorkflowArgs) (string, []astraAgentWorkflowStep, error) {
	tpl := strings.ToLower(strings.TrimSpace(a.Template))
	steps := a.Steps
	if len(steps) == 0 {
		expanded, normTpl, err := astraAgentWorkflowTemplateSteps(tpl, a.Task, strings.TrimSpace(a.Context))
		if err != nil {
			return "", nil, err
		}
		for i := range expanded {
			if expanded[i].MaxSteps <= 0 {
				if a.MaxSteps > 0 {
					expanded[i].MaxSteps = a.MaxSteps
				} else {
					expanded[i].MaxSteps = 6
				}
			}
			if expanded[i].MaxSteps > astraAgentSubagentMaxSteps {
				expanded[i].MaxSteps = astraAgentSubagentMaxSteps
			}
		}
		return normTpl, expanded, nil
	}
	if len(steps) > 6 {
		return "", nil, fmt.Errorf("自定义工作流最多 6 个步骤，当前 %d 个", len(steps))
	}
	if tpl == "" {
		tpl = "custom"
	}
	seen := map[string]bool{}
	for i := range steps {
		st := &steps[i]
		st.ID = strings.ToLower(strings.TrimSpace(st.ID))
		if st.ID == "" {
			st.ID = fmt.Sprintf("step%d", i+1)
		}
		if seen[st.ID] {
			return "", nil, fmt.Errorf("工作流步骤 id 重复：%s", st.ID)
		}
		seen[st.ID] = true
		st.Role = strings.ToLower(strings.TrimSpace(st.Role))
		if st.Role == "" {
			st.Role = "general"
		}
		if _, ok := astraAgentSubagentLookupRole(st.Role); !ok {
			return "", nil, fmt.Errorf("步骤 %s 的角色未知：%s（可选 general、researcher、reviewer、coder、tester）", st.ID, st.Role)
		}
		st.Task = strings.TrimSpace(st.Task)
		if st.Task == "" {
			return "", nil, fmt.Errorf("步骤 %s 缺少 task", st.ID)
		}
		if st.MaxSteps <= 0 {
			if a.MaxSteps > 0 {
				st.MaxSteps = a.MaxSteps
			} else {
				st.MaxSteps = 6
			}
		}
		if st.MaxSteps > astraAgentSubagentMaxSteps {
			st.MaxSteps = astraAgentSubagentMaxSteps
		}
		if st.Context == "" && strings.TrimSpace(a.Context) != "" {
			st.Context = strings.TrimSpace(a.Context)
		}
	}
	for i := range steps {
		for _, dep := range steps[i].DependsOn {
			dep = strings.ToLower(strings.TrimSpace(dep))
			if dep == "" {
				continue
			}
			if dep == steps[i].ID {
				return "", nil, fmt.Errorf("步骤 %s 不能依赖自己", steps[i].ID)
			}
			if !seen[dep] {
				return "", nil, fmt.Errorf("步骤 %s 依赖不存在的步骤 %s", steps[i].ID, dep)
			}
		}
	}
	// 环检测（Kahn）：同时确认所有步骤都能被调度。
	indeg := map[string]int{}
	adj := map[string][]string{}
	for _, st := range steps {
		indeg[st.ID] = 0
	}
	for _, st := range steps {
		for _, dep := range st.DependsOn {
			dep = strings.ToLower(strings.TrimSpace(dep))
			if dep == "" {
				continue
			}
			adj[dep] = append(adj[dep], st.ID)
			indeg[st.ID]++
		}
	}
	queue := []string{}
	for _, st := range steps {
		if indeg[st.ID] == 0 {
			queue = append(queue, st.ID)
		}
	}
	visited := 0
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		visited++
		for _, nxt := range adj[cur] {
			indeg[nxt]--
			if indeg[nxt] == 0 {
				queue = append(queue, nxt)
			}
		}
	}
	if visited != len(steps) {
		return "", nil, fmt.Errorf("工作流步骤存在循环依赖，请检查 depends_on")
	}
	return tpl, steps, nil
}

// astraAgentRunWorkflow 执行多 Agent 工作流：同一波次内无依赖步骤并发执行，有依赖步骤等待上游结果并自动注入上下文；
// 所有子任务都会登记到 astra_agent_subtasks（带 workflow/phase），前端可实时看到进度与结果。
func astraAgentRunWorkflow(env astraAgentToolEnv, inputStr string) (string, []astraAgentArtifact, error) {
	a, err := astraAgentWorkflowParseArgs(inputStr)
	if err != nil {
		return "", nil, err
	}
	// 未定义 steps 且不是内置模板名时，尝试加载工作区持久化 recipe。
	if len(a.Steps) == 0 && strings.TrimSpace(a.Template) != "" {
		lower := strings.ToLower(strings.TrimSpace(a.Template))
		if lower != "research_report" && lower != "implement_test" && lower != "dual_review" {
			if loaded, rerr := astraAgentLoadRecipe(env.WorkspaceDir, lower, a.Params); rerr == nil {
				if a.MaxSteps > 0 {
					loaded.MaxSteps = a.MaxSteps
				}
				a = loaded
				if a.MaxSteps <= 0 {
					a.MaxSteps = 6
				}
			}
		}
	}
	tpl, steps, err := astraAgentWorkflowNormalizeAndValidate(a)
	if err != nil {
		return "", nil, err
	}
	if len(steps) == 0 {
		return "", nil, fmt.Errorf("工作流没有可执行步骤")
	}
	// 预先检查总量上限，避免工作流执行一半才发现超限。
	existing := len(model.ListAstraAgentSubtasks(env.TaskID))
	if model.DB != nil && existing+len(steps) > astraAgentSubagentMaxTotal {
		return "", nil, fmt.Errorf("每个任务最多 %d 个子 Agent（已有 %d 个，本工作流需要 %d 个），请减少步骤或复用已有子任务结果", astraAgentSubagentMaxTotal, existing, len(steps))
	}
	// 提前校验所有角色在当前权限模式下可执行，避免中途失败。
	for _, st := range steps {
		req, perr := astraAgentPrepareSubagentReq(env, st.Task, st.MaxSteps, "", st.Role, "")
		if perr != nil {
			return "", nil, fmt.Errorf("工作流步骤 %s（%s）不可执行：%v", st.ID, st.Role, perr)
		}
		_ = req
	}
	type wfStepResult struct {
		status string // done / failed / skipped
		out    string
		errMsg string
		steps  int
		durMs  int64
		arts   []astraAgentArtifact
	}
	results := map[string]*wfStepResult{}
	allArts := []astraAgentArtifact{}
	pending := map[string]astraAgentWorkflowStep{}
	order := make([]string, 0, len(steps))
	for _, st := range steps {
		pending[st.ID] = st
		order = append(order, st.ID)
	}
	workflowStart := time.Now()
	for len(pending) > 0 {
		if env.Ctx.Err() != nil {
			return "", nil, env.Ctx.Err()
		}
		// 找出当前所有依赖已满足的步骤。
		ready := []astraAgentWorkflowStep{}
		ids := make([]string, 0, len(pending))
		for id := range pending {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			st := pending[id]
			ok := true
			for _, dep := range st.DependsOn {
				dep = strings.ToLower(strings.TrimSpace(dep))
				if _, done := results[dep]; !done {
					ok = false
					break
				}
			}
			if ok {
				ready = append(ready, st)
			}
		}
		if len(ready) == 0 {
			return "", nil, fmt.Errorf("工作流调度失败：存在无法满足的依赖")
		}
		// 如果某个就绪步骤的上游失败/跳过，则本步骤直接跳过，不消耗子 Agent 名额。
		runnable := make([]astraAgentWorkflowStep, 0, len(ready))
		for _, st := range ready {
			failedDep := ""
			for _, dep := range st.DependsOn {
				dep = strings.ToLower(strings.TrimSpace(dep))
				if r := results[dep]; r != nil && r.status != "done" {
					failedDep = dep
					break
				}
			}
			if failedDep != "" {
				delete(pending, st.ID)
				results[st.ID] = &wfStepResult{status: "skipped", errMsg: "依赖步骤 " + failedDep + " 未成功，已跳过"}
				continue
			}
			runnable = append(runnable, st)
		}
		if len(runnable) == 0 {
			continue
		}
		type rawRes struct {
			id      string
			out     string
			arts    []astraAgentArtifact
			err     error
			started time.Time
		}
		ch := make(chan rawRes, len(runnable))
		var wg sync.WaitGroup
		for _, st := range runnable {
			st := st
			delete(pending, st.ID)
			wg.Add(1)
			go func() {
				defer wg.Done()
				// 注入上游步骤结果（按依赖声明顺序）。
				ctxParts := []string{}
				if st.Context != "" {
					ctxParts = append(ctxParts, st.Context)
				}
				if len(st.DependsOn) > 0 {
					for _, dep := range st.DependsOn {
						dep = strings.ToLower(strings.TrimSpace(dep))
						if r := results[dep]; r != nil && r.status == "done" {
							ctxParts = append(ctxParts, fmt.Sprintf("上游步骤 %s 的结果（请在此基础上继续，不要重复劳动）：\n%s", dep, astraTruncate(r.out, 4000)))
						}
					}
				}
				stepEnv := env
				out, arts, rerr := astraAgentRunSubagentLabeled(stepEnv, st.Task, st.MaxSteps, "", st.Role, strings.Join(ctxParts, "\n\n"), tpl, st.ID)
				ch <- rawRes{id: st.ID, out: out, arts: arts, err: rerr, started: time.Now()}
			}()
		}
		wg.Wait()
		close(ch)
		// 收齐本波次结果，按步骤定义顺序保存，保证输出稳定。
		got := map[string]rawRes{}
		for r := range ch {
			got[r.id] = r
		}
		for _, st := range ready {
			if _, stillPending := pending[st.ID]; stillPending {
				continue
			}
			if _, already := results[st.ID]; already {
				continue
			}
			r, ok := got[st.ID]
			if !ok {
				continue
			}
			// 从 DB 读取耗时/步数（子任务行已落库）。
			subs := model.ListAstraAgentSubtasks(env.TaskID)
			for i := len(subs) - 1; i >= 0; i-- {
				if subs[i] != nil && subs[i].Phase == st.ID && subs[i].Workflow == tpl && subs[i].CreatedAt >= workflowStart.Unix()-1 {
					results[st.ID] = &wfStepResult{status: subs[i].Status, out: r.out, errMsg: subs[i].Error, steps: subs[i].StepCount, durMs: subs[i].DurationMs, arts: r.arts}
					break
				}
			}
			if results[st.ID] == nil {
				stt := "done"
				if r.err != nil {
					stt = "failed"
				}
				results[st.ID] = &wfStepResult{status: stt, out: r.out, errMsg: fmt.Sprint(r.err), arts: r.arts}
			}
			for _, a := range r.arts {
				allArts = astraAgentMergeArtifacts(allArts, []astraAgentArtifact{a})
			}
		}
	}
	// 汇总输出。
	okN, failN, skipN := 0, 0, 0
	for _, id := range order {
		switch results[id].status {
		case "done":
			okN++
		case "failed", "stopped":
			failN++
		case "skipped":
			skipN++
		default:
			failN++
		}
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("[工作流完成] workflow=%s 共 %d 步：成功 %d，失败 %d，跳过 %d，总耗时 %.1fs\n", tpl, len(steps), okN, failN, skipN, time.Since(workflowStart).Seconds()))
	b.WriteString("以下是各步骤执行结果，请主 Agent 综合核验、去重并形成最终结论/继续必要修改：\n")
	for i, st := range steps {
		r := results[st.ID]
		b.WriteString(fmt.Sprintf("\n## %d. %s · %s（%s）· %s", i+1, st.ID, astraAgentSubagentRoleLabel(st.Role), st.Role, astraAgentSubtaskStatusLabel(r.status)))
		if r.steps > 0 {
			b.WriteString(fmt.Sprintf(" · %d 步", r.steps))
		}
		if r.durMs > 0 {
			b.WriteString(fmt.Sprintf(" · %.1fs", float64(r.durMs)/1000))
		}
		b.WriteString("\n任务：" + astraTruncate(st.Task, 500) + "\n")
		if r.status == "skipped" {
			b.WriteString("结果：跳过（" + r.errMsg + "）\n")
		} else {
			if strings.TrimSpace(r.errMsg) != "" {
				b.WriteString("错误：" + astraTruncate(r.errMsg, 600) + "\n")
			}
			if strings.TrimSpace(r.out) != "" {
				b.WriteString("结果：\n" + astraTruncate(strings.TrimSpace(r.out), 5000) + "\n")
			} else if r.status != "done" {
				b.WriteString("结果：（无输出）\n")
			}
		}
		b.WriteString("---\n")
	}
	return strings.TrimSpace(b.String()), allArts, nil
}
