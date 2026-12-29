package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

type evalTask struct {
	Name               string              `json:"name"`
	Prompt             string              `json:"prompt"`
	GoalMode           bool                `json:"goal_mode"`
	Goal               string              `json:"goal"`
	AcceptanceCriteria string              `json:"acceptance_criteria"`
	PermissionMode     string              `json:"permission_mode"`
	ProjectID          int                 `json:"project_id"`
	ExpectArtifacts    []string            `json:"expect_artifacts"`
	ExpectArtifactHas  map[string][]string `json:"expect_artifact_contains"`
	ExpectResultHas    []string            `json:"expect_result_contains"`
}

type evalResult struct {
	Name       string `json:"name"`
	TaskID     int    `json:"task_id"`
	Status     string `json:"status"`
	GoalStatus string `json:"goal_status"`
	Passed     bool   `json:"passed"`
	Steps      int    `json:"steps"`
	CostQuota  int64  `json:"cost_quota"`
	DurationMs int64  `json:"duration_ms"`
	Reason     string `json:"reason,omitempty"`
	Result     string `json:"result,omitempty"`
}

type apiTask struct {
	ID         int    `json:"id"`
	Status     string `json:"status"`
	GoalStatus string `json:"goal_status"`
	Result     string `json:"result"`
	Error      string `json:"error"`
	StepCount  int    `json:"step_count"`
	CostQuota  int64  `json:"cost_quota"`
	Artifacts  []struct {
		Name string `json:"name"`
	} `json:"artifacts"`
}

func main() {
	base := flag.String("base", envOr("ASTRA_AGENT_BASE", envOr("XJ_AGENT_BASE", "https://astra.badhope.top")), "Astra 服务地址")
	token := flag.String("token", envOr("ASTRA_AGENT_TOKEN", envOr("XJ_AGENT_TOKEN", "")), "登录令牌或项目 CI 令牌")
	tasksFile := flag.String("tasks", "docs/astra/evals/smoke.json", "评测任务 JSON 文件")
	modelName := flag.String("model", "", "模型名称（CI 令牌可留空）")
	group := flag.String("group", "", "模型分组（CI 令牌可留空）")
	mode := flag.String("mode", "", "默认权限模式（单个任务可覆盖）")
	projectID := flag.Int("project", 0, "默认项目工作区 ID")
	maxCost := flag.Float64("max-cost", 1, "单任务金额上限（元）")
	timeoutSec := flag.Int("timeout", 600, "单个任务最长等待秒数")
	outFile := flag.String("out", "", "评测结果 JSON 输出路径")
	minPassRate := flag.Float64("min-pass-rate", 1, "CI 门禁最低通过率（0-1，默认 1 表示必须全部通过）")
	flag.Parse()
	if *minPassRate < 0 || *minPassRate > 1 {
		fmt.Fprintln(os.Stderr, "错误：--min-pass-rate 必须在 0 到 1 之间")
		os.Exit(2)
	}
	if strings.TrimSpace(*token) == "" {
		fmt.Fprintln(os.Stderr, "错误：需要 --token 或环境变量 ASTRA_AGENT_TOKEN（登录令牌或 astraci_ 项目 CI 令牌）")
		os.Exit(2)
	}
	raw, err := os.ReadFile(*tasksFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "读取任务集失败：", err)
		os.Exit(2)
	}
	var tasks []evalTask
	if err := json.Unmarshal(raw, &tasks); err != nil {
		fmt.Fprintln(os.Stderr, "解析任务集失败：", err)
		os.Exit(2)
	}
	if len(tasks) == 0 {
		fmt.Fprintln(os.Stderr, "任务集为空")
		os.Exit(2)
	}
	client := &http.Client{Timeout: 30 * time.Second}
	baseURL := strings.TrimRight(*base, "/")
	trimmedToken := strings.TrimSpace(*token)
	isCI := strings.HasPrefix(trimmedToken, "astraci_") || strings.HasPrefix(trimmedToken, "xjci_")
	createPath := "/api/xj/agent/tasks"
	if isCI {
		createPath = "/api/xj/agent/ci/tasks"
	}
	var results []evalResult
	passedCount := 0
	startAll := time.Now()
	for i, task := range tasks {
		if strings.TrimSpace(task.Name) == "" {
			task.Name = fmt.Sprintf("task-%d", i+1)
		}
		modeVal := task.PermissionMode
		if strings.TrimSpace(modeVal) == "" {
			modeVal = *mode
		}
		if strings.TrimSpace(modeVal) == "" {
			modeVal = "build"
		}
		proj := task.ProjectID
		if proj == 0 {
			proj = *projectID
		}
		goalMode := task.GoalMode || strings.TrimSpace(task.AcceptanceCriteria) != "" || strings.TrimSpace(task.Goal) != ""
		body := map[string]any{
			"prompt": task.Prompt, "model": strings.TrimSpace(*modelName), "group": strings.TrimSpace(*group),
			"permission_mode": modeVal, "title": task.Name, "confirmed": true,
			"max_cost": *maxCost, "project_id": proj, "goal_mode": goalMode,
			"goal": strings.TrimSpace(task.Goal), "acceptance_criteria": strings.TrimSpace(task.AcceptanceCriteria),
		}
		createdAt := time.Now()
		var created apiTask
		if err := doJSON(client, http.MethodPost, baseURL+createPath, *token, body, &created); err != nil {
			results = append(results, evalResult{Name: task.Name, Passed: false, Reason: "创建任务失败：" + err.Error()})
			continue
		}
		deadline := time.Now().Add(time.Duration(*timeoutSec) * time.Second)
		var cur apiTask
		var reason string
		for {
			if err := doJSON(client, http.MethodGet, baseURL+taskDetailPath(isCI, created.ID), *token, nil, &cur); err != nil {
				reason = "查询任务失败：" + err.Error()
				break
			}
			if cur.Status == "done" || cur.Status == "failed" || cur.Status == "stopped" {
				break
			}
			if time.Now().After(deadline) {
				reason = "等待超时"
				break
			}
			time.Sleep(2 * time.Second)
		}
		if cur.ID == 0 {
			cur = created
		}
		res := evalResult{
			Name: task.Name, TaskID: cur.ID, Status: cur.Status, GoalStatus: cur.GoalStatus,
			Steps: cur.StepCount, CostQuota: cur.CostQuota, DurationMs: time.Since(createdAt).Milliseconds(),
			Result: truncate(cur.Result, 600),
		}
		if reason == "" {
			reason = evaluateTask(task, cur, goalMode)
		}
		if reason == "" && len(task.ExpectArtifactHas) > 0 {
			if isCI {
				reason = "项目 CI 令牌不支持产物内容断言，请使用登录令牌"
			} else {
				for _, name := range sortedMapKeys(task.ExpectArtifactHas) {
					content, ferr := fetchArtifactContent(client, baseURL, *token, cur.ID, name)
					if ferr != nil {
						reason = "读取产物失败：" + ferr.Error()
						break
					}
					if why := checkArtifactContent(name, content, task.ExpectArtifactHas[name]); why != "" {
						reason = why
						break
					}
				}
			}
		}
		if reason == "" {
			res.Passed = true
			passedCount++
		} else {
			res.Reason = reason
		}
		results = append(results, res)
		mark := "FAIL"
		if res.Passed {
			mark = "PASS"
		}
		fmt.Printf("[%s] %s task=%d status=%s goal=%s steps=%d cost=%d duration=%dms %s\n", mark, res.Name, res.TaskID, res.Status, res.GoalStatus, res.Steps, res.CostQuota, res.DurationMs, res.Reason)
	}
	passRate := float64(passedCount) / float64(len(results))
	gateOK := passRate >= *minPassRate
	summary := map[string]any{
		"total": len(results), "passed": passedCount, "failed": len(results) - passedCount,
		"pass_rate":   passRate,
		"ci_gate":     map[string]any{"min_pass_rate": *minPassRate, "ok": gateOK},
		"duration_ms": time.Since(startAll).Milliseconds(), "results": results,
		"generated_at": time.Now().UTC().Format(time.RFC3339),
	}
	out, _ := json.MarshalIndent(summary, "", "  ")
	if *outFile != "" {
		if err := os.WriteFile(*outFile, out, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "写入结果失败：", err)
			os.Exit(2)
		}
	}
	fmt.Printf("\nSummary: %d/%d passed (%.1f%%), min_pass_rate=%.0f%%, gate=%s, total %dms\n", passedCount, len(results), 100*passRate, *minPassRate*100, map[bool]string{true: "PASS", false: "FAIL"}[gateOK], time.Since(startAll).Milliseconds())
	if !gateOK {
		os.Exit(1)
	}
}

// taskDetailPath returns the polling endpoint for a task. Project CI tokens
// authenticate under /api/xj/agent/ci and are rejected by the dashboard
// /api/xj/agent/tasks handler, so both creation and polling must use the CI
// route when the token carries the xjci_ prefix.
func taskDetailPath(isCI bool, id int) string {
	if isCI {
		return fmt.Sprintf("/api/xj/agent/ci/tasks/%d", id)
	}
	return fmt.Sprintf("/api/xj/agent/tasks/%d", id)
}

func evaluateTask(task evalTask, got apiTask, goalMode bool) string {
	if got.Status != "done" {
		if got.Error != "" {
			return fmt.Sprintf("任务状态 %s：%s", got.Status, truncate(got.Error, 200))
		}
		return "任务状态不是 done：" + got.Status
	}
	if goalMode && got.GoalStatus != "passed" {
		return "Goal 验收未通过（goal_status=" + got.GoalStatus + "）"
	}
	artifactSet := map[string]bool{}
	for _, a := range got.Artifacts {
		artifactSet[a.Name] = true
	}
	for _, want := range task.ExpectArtifacts {
		if !artifactSet[want] {
			return "缺少预期产物：" + want
		}
	}
	lower := strings.ToLower(got.Result)
	for _, needle := range task.ExpectResultHas {
		if !strings.Contains(lower, strings.ToLower(needle)) {
			return "结果未包含预期文本：" + needle
		}
	}
	return ""
}

func doJSON(client *http.Client, method, url, token string, body any, out any) error {
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	var env struct {
		Success bool            `json:"success"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncate(string(raw), 200))
	}
	if resp.StatusCode >= 400 || (!env.Success && env.Message != "") {
		return errors.New(env.Message)
	}
	if out != nil && len(env.Data) > 0 {
		return json.Unmarshal(env.Data, out)
	}
	return nil
}

func envOr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func sortedMapKeys(m map[string][]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func checkArtifactContent(name, content string, needles []string) string {
	lower := strings.ToLower(content)
	for _, needle := range needles {
		if strings.TrimSpace(needle) == "" {
			continue
		}
		if !strings.Contains(lower, strings.ToLower(needle)) {
			return fmt.Sprintf("产物 %s 未包含预期文本：%s", name, needle)
		}
	}
	return ""
}

func fetchArtifactContent(client *http.Client, baseURL, token string, taskID int, name string) (string, error) {
	u := fmt.Sprintf("%s/api/xj/agent/tasks/%d/artifacts/%s", baseURL, taskID, url.PathEscape(name))
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d：%s", resp.StatusCode, truncate(strings.TrimSpace(string(raw)), 160))
	}
	return string(raw), nil
}
