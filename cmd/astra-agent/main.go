package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

const (
	cliVersion       = "1.2.0"
	defaultServerURL = "https://astra.badhope.top"
)

type cliConfig struct {
	BaseURL  string `json:"base_url"`
	Token    string `json:"token"`
	Username string `json:"username"`
}

func xdgConfigDir(name string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = "."
	}
	return filepath.Join(home, ".config", name)
}

func configPath() string {
	return filepath.Join(xdgConfigDir("astra-agent"), "config.json")
}

// legacyConfigPath 是改名前 (xj-agent) 的配置位置，只读兜底以便老用户无感迁移。
func legacyConfigPath() string {
	return filepath.Join(xdgConfigDir("xj-agent"), "config.json")
}

// cliEnv 读新名字的环境变量，未设置时兼容旧的 XJ_AGENT_* 变量。
func cliEnv(primary, legacy string) string {
	if v := strings.TrimSpace(os.Getenv(primary)); v != "" {
		return v
	}
	return strings.TrimSpace(os.Getenv(legacy))
}

func loadConfig() cliConfig {
	cfg := cliConfig{BaseURL: defaultServerURL}
	raw, err := os.ReadFile(configPath())
	if err != nil {
		raw, err = os.ReadFile(legacyConfigPath())
	}
	if err == nil {
		_ = json.Unmarshal(raw, &cfg)
	}
	if v := cliEnv("ASTRA_AGENT_BASE", "XJ_AGENT_BASE"); v != "" {
		cfg.BaseURL = v
	}
	if v := cliEnv("ASTRA_AGENT_TOKEN", "XJ_AGENT_TOKEN"); v != "" {
		cfg.Token = v
	}
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultServerURL
	}
	return cfg
}

func saveConfig(cfg cliConfig) error {
	p := configPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	raw, _ := json.MarshalIndent(cfg, "", "  ")
	if err := os.WriteFile(p, raw, 0o600); err != nil {
		return err
	}
	return os.Chmod(p, 0o600)
}

type apiEnvelope struct {
	Success bool            `json:"success"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func apiRequest(cfg cliConfig, method, path string, body any, dataOut any) error {
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, cfg.BaseURL+path, rdr)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "astra-agent-cli/"+cliVersion)
	if cfg.Token != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.Token)
	}
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("无法连接服务器 %s：%w", cfg.BaseURL, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	var env apiEnvelope
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &env)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || (len(raw) > 0 && !env.Success && env.Message != "") {
		msg := strings.TrimSpace(env.Message)
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		if resp.StatusCode == http.StatusUnauthorized {
			return fmt.Errorf("登录状态无效或已过期（%s），请重新运行 astra-agent login", msg)
		}
		return errors.New(msg)
	}
	if dataOut != nil && len(env.Data) > 0 && string(env.Data) != "null" {
		if err := json.Unmarshal(env.Data, dataOut); err != nil {
			return fmt.Errorf("解析服务器返回失败：%w", err)
		}
	}
	return nil
}

func readPassword(prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	if st, err := os.Stdin.Stat(); err == nil && (st.Mode()&os.ModeCharDevice) != 0 {
		// 关闭终端回显；失败则退回普通读取。
		cmd := exec.Command("stty", "-echo")
		cmd.Stdin = os.Stdin
		if cmd.Run() == nil {
			defer func() {
				c := exec.Command("stty", "echo")
				c.Stdin = os.Stdin
				_ = c.Run()
				fmt.Fprintln(os.Stderr)
			}()
		}
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func readLine(prompt string) string {
	fmt.Fprint(os.Stderr, prompt)
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	return strings.TrimSpace(line)
}

func stdinIsTTY() bool {
	st, err := os.Stdin.Stat()
	return err == nil && (st.Mode()&os.ModeCharDevice) != 0
}

func isCIToken(cfg cliConfig) bool {
	token := strings.TrimSpace(cfg.Token)
	return strings.HasPrefix(token, "astraci_") || strings.HasPrefix(token, "xjci_")
}

func tasksBasePath(cfg cliConfig) string {
	if isCIToken(cfg) {
		return "/api/xj/agent/ci/tasks"
	}
	return "/api/xj/agent/tasks"
}

func cmdLogin(args []string) error {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	base := fs.String("base", "", "服务地址，例如 https://astra.badhope.top")
	username := fs.String("username", "", "用户名")
	password := fs.String("password", "", "密码（建议交互输入或使用环境变量）")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg := loadConfig()
	if strings.TrimSpace(*base) != "" {
		cfg.BaseURL = strings.TrimRight(strings.TrimSpace(*base), "/")
	}
	user := strings.TrimSpace(*username)
	if user == "" {
		user = cliEnv("ASTRA_AGENT_USERNAME", "XJ_AGENT_USERNAME")
	}
	if user == "" {
		user = readLine("用户名：")
	}
	pass := *password
	if pass == "" {
		pass = cliEnv("ASTRA_AGENT_PASSWORD", "XJ_AGENT_PASSWORD")
	}
	if pass == "" {
		var err error
		pass, err = readPassword("密码：")
		if err != nil {
			return fmt.Errorf("读取密码失败：%w", err)
		}
	}
	if user == "" || pass == "" {
		return errors.New("用户名和密码不能为空")
	}
	var data struct {
		AccessToken string `json:"access_token"`
	}
	anon := cliConfig{BaseURL: cfg.BaseURL}
	if err := apiRequest(anon, http.MethodPost, "/api/user/login", map[string]string{"username": user, "password": pass}, &data); err != nil {
		return err
	}
	if strings.TrimSpace(data.AccessToken) == "" {
		return errors.New("登录成功但服务器没有返回访问令牌")
	}
	cfg.Token = data.AccessToken
	cfg.Username = user
	if err := saveConfig(cfg); err != nil {
		return fmt.Errorf("保存登录配置失败：%w", err)
	}
	fmt.Printf("已登录 %s（%s），配置已保存到 %s\n", user, cfg.BaseURL, configPath())
	return nil
}

type cliStep struct {
	Index    int    `json:"index"`
	Thought  string `json:"thought"`
	Action   string `json:"action"`
	Input    string `json:"input"`
	Output   string `json:"output"`
	At       int64  `json:"at"`
	Duration int64  `json:"duration_ms"`
}

type cliArtifact struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	Kind string `json:"kind"`
}

type cliSubtask struct {
	ID     int    `json:"id"`
	Role   string `json:"role"`
	Status string `json:"status"`
	Prompt string `json:"prompt"`
	Result string `json:"result"`
	Error  string `json:"error"`
}

type cliTask struct {
	ID              int            `json:"id"`
	Title           string         `json:"title"`
	Prompt          string         `json:"prompt"`
	Model           string         `json:"model"`
	Group           string         `json:"group"`
	ProjectID       int            `json:"project_id"`
	ProjectName     string         `json:"project_name"`
	PermissionMode  string         `json:"permission_mode"`
	GoalMode        bool           `json:"goal_mode"`
	Goal            string         `json:"goal"`
	GoalStatus      string         `json:"goal_status"`
	Verification    any            `json:"verification"`
	Status          string         `json:"status"`
	Result          string         `json:"result"`
	Error           string         `json:"error"`
	StepCount       int            `json:"step_count"`
	CostQuota       int64          `json:"cost_quota"`
	MaxSteps        int            `json:"max_steps"`
	CreatedAt       int64          `json:"created_at"`
	UpdatedAt       int64          `json:"updated_at"`
	FinishedAt      int64          `json:"finished_at"`
	Steps           []cliStep      `json:"steps"`
	Artifacts       []cliArtifact  `json:"artifacts"`
	Subtasks        []cliSubtask   `json:"subtasks"`
	PendingApproval map[string]any `json:"pending_approval"`
	CanResume       bool           `json:"can_resume"`
	CanFollowup     bool           `json:"can_followup"`
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func maxRunes(s string, n int) string {
	if n <= 0 || utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "…"
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}

func buildPromptWithContext(prompt string, files []string) (string, error) {
	if strings.TrimSpace(prompt) == "" && len(files) > 0 {
		prompt = "请阅读并处理我附带的文件"
	}
	var b strings.Builder
	b.WriteString(strings.TrimSpace(prompt))
	budget := 14000
	for _, f := range files {
		if strings.TrimSpace(f) == "" {
			continue
		}
		abs, _ := filepath.Abs(f)
		raw, err := os.ReadFile(f)
		if err != nil {
			return "", fmt.Errorf("读取上下文文件 %s 失败：%w", f, err)
		}
		if len(raw) > 512*1024 {
			raw = raw[:512*1024]
		}
		text := string(raw)
		if utf8.RuneCountInString(text) > 6000 {
			text = maxRunes(text, 6000)
		}
		if utf8.RuneCountInString(text) > budget {
			text = maxRunes(text, budget)
		}
		budget -= utf8.RuneCountInString(text)
		if budget <= 0 {
			b.WriteString("\n\n（上下文文件过多，其余内容已省略，请按需读取工作区文件）")
			break
		}
		fmt.Fprintf(&b, "\n\n--- 文件：%s ---\n%s", abs, text)
	}
	out := b.String()
	if utf8.RuneCountInString(out) > 4000 {
		return "", fmt.Errorf("任务描述加文件上下文超过 4000 字，请减少 --context-file 内容或直接让 Agent 在工作区读取文件")
	}
	return out, nil
}

func getTask(cfg cliConfig, id int) (*cliTask, error) {
	var t cliTask
	if err := apiRequest(cfg, http.MethodGet, fmt.Sprintf("%s/%d", tasksBasePath(cfg), id), nil, &t); err != nil {
		return nil, err
	}
	return &t, nil
}

func handlePendingInline(cfg cliConfig, t *cliTask, handled map[string]bool) {
	if t.Status != "waiting_approval" || t.PendingApproval == nil {
		return
	}
	raw, _ := json.Marshal(t.PendingApproval)
	key := fmt.Sprintf("%d:%d", t.ID, t.UpdatedAt)
	if isCIToken(cfg) {
		if !handled[key] {
			handled[key] = true
			fmt.Fprintf(os.Stderr, "任务 #%d 正在等待审批/回答；CI 令牌不支持交互式审批，请前往Astra Agent 网页端处理任务 #%d。\n", t.ID, t.ID)
		}
		return
	}
	if handled[key] || !stdinIsTTY() {
		if !handled[key] {
			handled[key] = true
			fmt.Fprintf(os.Stderr, "任务 #%d 正在等待审批/回答，可在另一个终端运行 astra-agent status %d 查看并用 approve/answer 继续。\n", t.ID, t.ID)
		}
		return
	}
	handled[key] = true
	kind, _ := t.PendingApproval["kind"].(string)
	question, _ := t.PendingApproval["question"].(string)
	action, _ := t.PendingApproval["action"].(string)
	if kind == "question" || strings.EqualFold(action, "ask_user_question") {
		fmt.Fprintf(os.Stderr, "\nAgent 提问：%s\n", question)
		if opts, ok := t.PendingApproval["options"].([]any); ok && len(opts) > 0 {
			for i, o := range opts {
				fmt.Fprintf(os.Stderr, "  %d. %v\n", i+1, o)
			}
		}
		ans := readLine("回答：")
		if ans != "" {
			if err := apiRequest(cfg, http.MethodPost, fmt.Sprintf("/api/xj/agent/tasks/%d/answer", t.ID), map[string]string{"answer": ans}, nil); err != nil {
				fmt.Fprintf(os.Stderr, "提交回答失败：%v\n", err)
			} else {
				fmt.Fprintln(os.Stderr, "已提交回答，任务继续执行。")
			}
		}
		return
	}
	fmt.Fprintf(os.Stderr, "\nAgent 请求批准操作：%s\n", action)
	if input, ok := t.PendingApproval["input"].(string); ok && input != "" {
		fmt.Fprintf(os.Stderr, "操作内容：%s\n", maxRunes(input, 600))
	}
	ans := strings.ToLower(readLine("允许执行？[y/N]："))
	decision := "denied"
	if ans == "y" || ans == "yes" || ans == "是" || ans == "允许" {
		decision = "approved"
	}
	if err := apiRequest(cfg, http.MethodPost, fmt.Sprintf("/api/xj/agent/tasks/%d/approval", t.ID), map[string]any{"decision": decision}, nil); err != nil {
		fmt.Fprintf(os.Stderr, "提交审批失败：%v\n", err)
	} else {
		fmt.Fprintf(os.Stderr, "已提交审批：%s。\n", decision)
	}
	_ = raw
}

func watchTask(cfg cliConfig, id int, timeoutSeconds int, jsonOut bool) (int, error) {
	deadline := time.Now().Add(time.Duration(timeoutSeconds) * time.Second)
	printed := 0
	lastStatus := ""
	handled := map[string]bool{}
	for {
		t, err := getTask(cfg, id)
		if err != nil {
			return 1, err
		}
		if t.Status != lastStatus {
			if !jsonOut {
				fmt.Fprintf(os.Stderr, "状态：%s\n", t.Status)
			}
			lastStatus = t.Status
		}
		if !jsonOut && len(t.Steps) > printed {
			for i := printed; i < len(t.Steps); i++ {
				st := t.Steps[i]
				title := oneLine(st.Thought)
				if title == "" {
					title = st.Action
				}
				fmt.Fprintf(os.Stderr, "[%d] %s %s\n", st.Index, st.Action, maxRunes(title, 140))
				if strings.TrimSpace(st.Output) != "" && st.Action != "finish" {
					fmt.Fprintf(os.Stderr, "    %s\n", maxRunes(oneLine(st.Output), 200))
				}
			}
			printed = len(t.Steps)
		}
		if t.Status == "waiting_approval" {
			handlePendingInline(cfg, t, handled)
		}
		switch t.Status {
		case "done":
			if jsonOut {
				raw, _ := json.MarshalIndent(t, "", "  ")
				fmt.Println(string(raw))
			} else {
				if strings.TrimSpace(t.Result) != "" {
					fmt.Println(t.Result)
				} else {
					fmt.Println("任务已完成（没有返回文字结果）。")
				}
				fmt.Fprintf(os.Stderr, "任务 #%d 完成，共 %d 步。\n", t.ID, t.StepCount)
			}
			return 0, nil
		case "failed", "stopped":
			if jsonOut {
				raw, _ := json.MarshalIndent(t, "", "  ")
				fmt.Println(string(raw))
			} else {
				msg := t.Error
				if msg == "" {
					msg = "任务" + t.Status
				}
				fmt.Fprintf(os.Stderr, "任务 #%d %s：%s\n", t.ID, t.Status, msg)
			}
			return 1, nil
		}
		if time.Now().After(deadline) {
			return 1, fmt.Errorf("等待超时，任务 #%d 仍在 %s；可稍后运行 astra-agent status %d 查看", id, t.Status, id)
		}
		time.Sleep(1500 * time.Millisecond)
	}
}

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	projectId := fs.Int("project", 0, "绑定项目工作区 ID")
	modelName := fs.String("model", "", "模型名称（留空使用服务器默认）")
	group := fs.String("group", "", "模型分组（留空使用服务器默认）")
	mode := fs.String("mode", "build", "权限模式：plan / edit / build / guarded / yolo")
	maxCost := fs.Float64("max-cost", 0, "单任务金额上限（元，0 表示服务端默认）")
	title := fs.String("title", "", "任务标题")
	timeoutSec := fs.Int("timeout", 900, "等待任务的最长秒数")
	noWait := fs.Bool("no-wait", false, "只创建任务，不等待结束")
	jsonOut := fs.Bool("json", false, "最终输出完整任务 JSON")
	goal := fs.String("goal", "", "Goal 目标模式的目标（填写后开启 Goal 验收闭环）")
	acceptance := fs.String("acceptance", "", "Goal 验收标准（可多条，用分号或换行分隔）")
	contextFiles := stringList{}
	fs.Var(&contextFiles, "context-file", "作为上下文附带的本地文件，可重复指定")
	allowDomains := stringList{}
	fs.Var(&allowDomains, "allow-domain", "任务级额外出站域名白名单，可重复指定（例如 api.example.com）")
	promptFile := fs.String("prompt-file", "", "从文件读取任务描述")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg := loadConfig()
	if cfg.Token == "" {
		return errors.New("尚未登录，请先运行 astra-agent login --base " + cfg.BaseURL)
	}
	prompt := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if strings.TrimSpace(*promptFile) != "" {
		raw, err := os.ReadFile(*promptFile)
		if err != nil {
			return fmt.Errorf("读取 --prompt-file 失败：%w", err)
		}
		prompt = strings.TrimSpace(string(raw))
	}
	prompt, err := buildPromptWithContext(prompt, contextFiles)
	if err != nil {
		return err
	}
	if prompt == "" {
		return errors.New("请提供任务描述，例如：astra-agent run --project 1 \"检查并修复登录接口的 Bug\"")
	}
	if !isCIToken(cfg) && (strings.TrimSpace(*modelName) == "" || strings.TrimSpace(*group) == "") {
		var meta struct {
			DefaultModel string `json:"default_model"`
			DefaultGroup string `json:"default_group"`
		}
		if err := apiRequest(cfg, http.MethodGet, "/api/xj/agent/cli/info", nil, &meta); err != nil {
			return fmt.Errorf("读取默认模型配置失败：%w", err)
		}
		if strings.TrimSpace(*modelName) == "" {
			*modelName = meta.DefaultModel
		}
		if strings.TrimSpace(*group) == "" {
			*group = meta.DefaultGroup
		}
	}
	body := map[string]any{
		"prompt": prompt, "model": strings.TrimSpace(*modelName), "group": strings.TrimSpace(*group),
		"permission_mode": strings.TrimSpace(*mode), "title": strings.TrimSpace(*title),
		"confirmed": true, "max_cost": *maxCost, "project_id": *projectId,
		"goal_mode": strings.TrimSpace(*goal) != "" || strings.TrimSpace(*acceptance) != "",
		"goal":      strings.TrimSpace(*goal), "acceptance_criteria": strings.TrimSpace(*acceptance),
	}
	if len(allowDomains) > 0 {
		body["network_allowlist"] = []string(allowDomains)
	}
	var task cliTask
	if err := apiRequest(cfg, http.MethodPost, tasksBasePath(cfg), body, &task); err != nil {
		return err
	}
	if *noWait {
		if *jsonOut {
			raw, _ := json.MarshalIndent(task, "", "  ")
			fmt.Println(string(raw))
		} else {
			fmt.Printf("已创建任务 #%d（%s），当前状态：%s\n", task.ID, task.Title, task.Status)
		}
		return nil
	}
	if !*jsonOut {
		fmt.Fprintf(os.Stderr, "已创建任务 #%d：%s\n", task.ID, task.Title)
	}
	code, werr := watchTask(cfg, task.ID, *timeoutSec, *jsonOut)
	if werr != nil {
		return werr
	}
	if code != 0 {
		return errors.New("任务未成功完成")
	}
	return nil
}

// cmdExec 面向脚本与 CI 的非交互执行入口：不询问任何内容，仅输出最终结果或 JSON。
func cmdExec(args []string) error {
	fs := flag.NewFlagSet("exec", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	projectId := fs.Int("project", 0, "绑定项目工作区 ID")
	modelName := fs.String("model", "", "模型名称")
	group := fs.String("group", "", "模型分组")
	mode := fs.String("mode", "build", "权限模式：plan / edit / build / guarded / yolo")
	maxCost := fs.Float64("max-cost", 0, "单任务金额上限（元）")
	timeoutSec := fs.Int("timeout", 900, "等待任务的最长秒数")
	goal := fs.String("goal", "", "Goal 目标模式目标")
	acceptance := fs.String("acceptance", "", "Goal 验收标准")
	jsonOut := fs.Bool("json", true, "输出完整 JSON（默认开启，适合脚本与 CI）")
	title := fs.String("title", "", "任务标题")
	allowDomains := stringList{}
	fs.Var(&allowDomains, "allow-domain", "任务级额外出站域名白名单，可重复指定（例如 api.example.com）")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg := loadConfig()
	if cfg.Token == "" {
		return errors.New("尚未登录或未设置 ASTRA_AGENT_TOKEN，请先运行 astra-agent login 或配置 CI 令牌")
	}
	prompt := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if prompt == "" {
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, 4000*1024))
		if err == nil {
			prompt = strings.TrimSpace(string(raw))
		}
	}
	if prompt == "" {
		return errors.New("exec 需要任务描述（命令行参数或标准输入）")
	}
	if !isCIToken(cfg) && (strings.TrimSpace(*modelName) == "" || strings.TrimSpace(*group) == "") {
		var meta struct {
			DefaultModel string `json:"default_model"`
			DefaultGroup string `json:"default_group"`
		}
		if err := apiRequest(cfg, http.MethodGet, "/api/xj/agent/cli/info", nil, &meta); err != nil {
			return fmt.Errorf("读取默认模型配置失败：%w", err)
		}
		if strings.TrimSpace(*modelName) == "" {
			*modelName = meta.DefaultModel
		}
		if strings.TrimSpace(*group) == "" {
			*group = meta.DefaultGroup
		}
	}
	body := map[string]any{
		"prompt": prompt, "model": strings.TrimSpace(*modelName), "group": strings.TrimSpace(*group),
		"permission_mode": strings.TrimSpace(*mode), "title": strings.TrimSpace(*title),
		"confirmed": true, "max_cost": *maxCost, "project_id": *projectId,
		"goal_mode": strings.TrimSpace(*goal) != "" || strings.TrimSpace(*acceptance) != "",
		"goal":      strings.TrimSpace(*goal), "acceptance_criteria": strings.TrimSpace(*acceptance),
	}
	if len(allowDomains) > 0 {
		body["network_allowlist"] = []string(allowDomains)
	}
	var task cliTask
	if err := apiRequest(cfg, http.MethodPost, tasksBasePath(cfg), body, &task); err != nil {
		return err
	}
	code, werr := watchTask(cfg, task.ID, *timeoutSec, *jsonOut)
	if werr != nil {
		return werr
	}
	if code != 0 {
		return errors.New("任务未成功完成")
	}
	return nil
}

func cmdStatus(args []string) error {
	jsonOut := false
	pos := make([]string, 0, len(args))
	for _, a := range args {
		if a == "--json" || a == "-json" {
			jsonOut = true
		} else {
			pos = append(pos, a)
		}
	}
	if len(pos) < 1 {
		return errors.New("用法：astra-agent status <任务ID> [--json]")
	}
	id, err := strconv.Atoi(pos[0])
	if err != nil || id <= 0 {
		return errors.New("任务 ID 无效")
	}
	cfg := loadConfig()
	if cfg.Token == "" {
		return errors.New("尚未登录，请先运行 astra-agent login")
	}
	t, err := getTask(cfg, id)
	if err != nil {
		return err
	}
	if jsonOut {
		raw, _ := json.MarshalIndent(t, "", "  ")
		fmt.Println(string(raw))
		return nil
	}
	fmt.Printf("任务 #%d：%s\n", t.ID, t.Title)
	fmt.Printf("状态：%s   模型：%s / %s   模式：%s\n", t.Status, t.Model, t.Group, t.PermissionMode)
	fmt.Printf("步数：%d/%d   费用额度：%d", t.StepCount, t.MaxSteps, t.CostQuota)
	if t.ProjectID > 0 {
		fmt.Printf("   项目：#%d %s", t.ProjectID, t.ProjectName)
	}
	fmt.Println()
	if t.Status == "waiting_approval" {
		fmt.Println("等待审批/回答：", string(mustJSON(t.PendingApproval)))
	}
	if len(t.Steps) > 0 {
		fmt.Println("\n步骤：")
		for _, st := range t.Steps {
			fmt.Printf("  [%d] %s  %s\n", st.Index, st.Action, maxRunes(oneLine(st.Thought), 120))
			if strings.TrimSpace(st.Output) != "" && st.Action != "finish" {
				fmt.Printf("      输出：%s\n", maxRunes(oneLine(st.Output), 180))
			}
		}
	}
	if len(t.Subtasks) > 0 {
		fmt.Println("\n子任务：")
		for _, s := range t.Subtasks {
			fmt.Printf("  #%d [%s] %s - %s\n", s.ID, s.Role, s.Status, maxRunes(oneLine(firstNonEmpty(s.Result, s.Error, s.Prompt)), 160))
		}
	}
	if len(t.Artifacts) > 0 {
		fmt.Println("\n产物：")
		for _, a := range t.Artifacts {
			fmt.Printf("  %s (%d bytes)\n", a.Name, a.Size)
		}
	}
	if t.Result != "" {
		fmt.Println("\n结果：")
		fmt.Println(t.Result)
	}
	if t.Error != "" {
		fmt.Println("\n错误：")
		fmt.Println(t.Error)
	}
	return nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func mustJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func cmdTasks(args []string) error {
	fs := flag.NewFlagSet("tasks", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	jsonOut := fs.Bool("json", false, "输出 JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg := loadConfig()
	if cfg.Token == "" {
		return errors.New("尚未登录，请先运行 astra-agent login")
	}
	var data struct {
		Tasks []cliTask `json:"tasks"`
	}
	if err := apiRequest(cfg, http.MethodGet, tasksBasePath(cfg), nil, &data); err != nil {
		return err
	}
	if *jsonOut {
		raw, _ := json.MarshalIndent(data.Tasks, "", "  ")
		fmt.Println(string(raw))
		return nil
	}
	if len(data.Tasks) == 0 {
		fmt.Println("还没有任务。")
		return nil
	}
	for _, t := range data.Tasks {
		fmt.Printf("#%-5d %-18s %-10s %s\n", t.ID, t.Status, t.Model, maxRunes(t.Title, 60))
	}
	return nil
}

func cmdStop(args []string) error {
	if len(args) < 1 {
		return errors.New("用法：astra-agent stop <任务ID>")
	}
	id, err := strconv.Atoi(args[0])
	if err != nil || id <= 0 {
		return errors.New("任务 ID 无效")
	}
	cfg := loadConfig()
	if cfg.Token == "" {
		return errors.New("尚未登录，请先运行 astra-agent login")
	}
	if err := apiRequest(cfg, http.MethodPost, fmt.Sprintf("%s/%d/stop", tasksBasePath(cfg), id), map[string]any{}, nil); err != nil {
		return err
	}
	fmt.Printf("已停止任务 #%d\n", id)
	return nil
}

func cmdApprove(args []string) error {
	if isCIToken(loadConfig()) {
		return errors.New("CI 令牌不支持交互式审批，请在Astra Agent 网页端处理该任务")
	}
	decision := "approve"
	remember := false
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--remember" || a == "-remember":
			remember = true
		case a == "--decision" || a == "-decision":
			if i+1 >= len(args) {
				return errors.New("--decision 需要一个值：approve 或 deny")
			}
			i++
			decision = args[i]
		case strings.HasPrefix(a, "--decision="):
			decision = strings.TrimPrefix(a, "--decision=")
		case strings.HasPrefix(a, "-decision="):
			decision = strings.TrimPrefix(a, "-decision=")
		default:
			pos = append(pos, a)
		}
	}
	if len(pos) < 1 {
		return errors.New("用法：astra-agent approve <任务ID> [--decision approve|deny]")
	}
	id, err := strconv.Atoi(pos[0])
	if err != nil || id <= 0 {
		return errors.New("任务 ID 无效")
	}
	cfg := loadConfig()
	if cfg.Token == "" {
		return errors.New("尚未登录，请先运行 astra-agent login")
	}
	body := map[string]any{"decision": strings.TrimSpace(decision), "remember": remember}
	if remember {
		body["scope"] = "task"
	}
	if err := apiRequest(cfg, http.MethodPost, fmt.Sprintf("/api/xj/agent/tasks/%d/approval", id), body, nil); err != nil {
		return err
	}
	fmt.Printf("已提交审批：%s\n", decision)
	return nil
}

func cmdAnswer(args []string) error {
	if isCIToken(loadConfig()) {
		return errors.New("CI 令牌不支持交互式回答，请在Astra Agent 网页端处理该任务")
	}
	if len(args) < 2 {
		return errors.New("用法：astra-agent answer <任务ID> <回答内容>")
	}
	id, err := strconv.Atoi(args[0])
	if err != nil || id <= 0 {
		return errors.New("任务 ID 无效")
	}
	answer := strings.TrimSpace(strings.Join(args[1:], " "))
	if answer == "" {
		return errors.New("回答不能为空")
	}
	cfg := loadConfig()
	if cfg.Token == "" {
		return errors.New("尚未登录，请先运行 astra-agent login")
	}
	if err := apiRequest(cfg, http.MethodPost, fmt.Sprintf("/api/xj/agent/tasks/%d/answer", id), map[string]string{"answer": answer}, nil); err != nil {
		return err
	}
	fmt.Printf("已提交回答，任务 #%d 继续执行。\n", id)
	return nil
}

type cliProject struct {
	ID             int    `json:"id"`
	Name           string `json:"name"`
	Description    string `json:"description"`
	RepoURL        string `json:"repo_url"`
	Branch         string `json:"branch"`
	TaskCount      int    `json:"task_count"`
	WorkspaceAlive bool   `json:"workspace_alive"`
}

func cmdProjects(args []string) error {
	cfg := loadConfig()
	if cfg.Token == "" {
		return errors.New("尚未登录，请先运行 astra-agent login")
	}
	if len(args) > 0 && args[0] == "create" {
		fs := flag.NewFlagSet("projects create", flag.ContinueOnError)
		fs.SetOutput(os.Stderr)
		name := fs.String("name", "", "项目名称")
		repo := fs.String("repo", "", "公开 Git 仓库地址（可选）")
		branch := fs.String("branch", "", "分支（可选）")
		desc := fs.String("description", "", "项目说明")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if strings.TrimSpace(*name) == "" {
			return errors.New("请用 --name 指定项目名称")
		}
		var p cliProject
		if err := apiRequest(cfg, http.MethodPost, "/api/xj/agent/projects", map[string]string{
			"name": strings.TrimSpace(*name), "repo_url": strings.TrimSpace(*repo),
			"branch": strings.TrimSpace(*branch), "description": strings.TrimSpace(*desc),
		}, &p); err != nil {
			return err
		}
		fmt.Printf("已创建项目 #%d：%s\n", p.ID, p.Name)
		return nil
	}
	if len(args) > 1 && args[0] == "delete" {
		id, err := strconv.Atoi(args[1])
		if err != nil || id <= 0 {
			return errors.New("项目 ID 无效")
		}
		if err := apiRequest(cfg, http.MethodDelete, fmt.Sprintf("/api/xj/agent/projects/%d", id), nil, nil); err != nil {
			return err
		}
		fmt.Printf("已删除项目 #%d\n", id)
		return nil
	}
	jsonOut := false
	for _, a := range args {
		if a == "--json" {
			jsonOut = true
		}
	}
	var list []cliProject
	if err := apiRequest(cfg, http.MethodGet, "/api/xj/agent/projects", nil, &list); err != nil {
		return err
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	if jsonOut {
		raw, _ := json.MarshalIndent(list, "", "  ")
		fmt.Println(string(raw))
		return nil
	}
	if len(list) == 0 {
		fmt.Println("还没有项目。可用 astra-agent projects create --name 名称 创建。")
		return nil
	}
	for _, p := range list {
		state := "正常"
		if !p.WorkspaceAlive {
			state = "工作区丢失"
		}
		fmt.Printf("#%-4d %-24s %-10s 任务 %d  %s\n", p.ID, p.Name, state, p.TaskCount, p.RepoURL)
	}
	return nil
}

func cmdCI(args []string) error {
	if len(args) == 0 || args[0] != "init" {
		return errors.New("用法：astra-agent ci init --platform github|gitlab [--dir .] [--schedule \"0 1 * * 1-5\"] [--prompt \"...\"] [--mode build]")
	}
	fs := flag.NewFlagSet("ci init", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	platform := fs.String("platform", "github", "CI 平台：github 或 gitlab")
	dir := fs.String("dir", ".", "仓库根目录")
	schedule := fs.String("schedule", "", "可选：cron 表达式，例如 0 1 * * 1-5（留空只支持手动触发）")
	prompt := fs.String("prompt", "检查仓库当前状态，总结待改进项并给出下一步建议。", "默认任务描述")
	mode := fs.String("mode", "build", "权限模式：plan / edit / build / guarded / yolo")
	baseURL := fs.String("base", defaultServerURL, "服务地址（可在 CI Secret 中覆盖）")
	force := fs.Bool("force", false, "覆盖已有文件（会先备份 .bak-astra-agent）")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	root := strings.TrimSpace(*dir)
	if root == "" {
		root = "."
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return fmt.Errorf("目录不存在：%s", root)
	}
	base := strings.TrimRight(strings.TrimSpace(*baseURL), "/")
	if base == "" {
		base = defaultServerURL
	}
	modeVal := strings.TrimSpace(*mode)
	if modeVal == "" {
		modeVal = "build"
	}
	promptVal := strings.TrimSpace(*prompt)
	if promptVal == "" {
		promptVal = "检查仓库当前状态，总结待改进项并给出下一步建议。"
	}
	scheduleVal := strings.TrimSpace(*schedule)
	jsonYAML := func(s string) string {
		b, _ := json.Marshal(s)
		return string(b)
	}
	ghDefaultSingle := strings.ReplaceAll(promptVal, "'", "''")
	ghBaseSingle := strings.ReplaceAll(base, "'", "''")
	writeWithBackup := func(target string, content string) (string, error) {
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", err
		}
		backup := ""
		if raw, err := os.ReadFile(target); err == nil {
			if !*force && string(raw) == content {
				return target, nil
			}
			backup = target + ".bak-astra-agent"
			if werr := os.WriteFile(backup, raw, 0o644); werr != nil {
				return "", fmt.Errorf("备份旧文件失败：%w", werr)
			}
		}
		if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
			return "", err
		}
		return backup, nil
	}
	switch strings.ToLower(strings.TrimSpace(*platform)) {
	case "github", "gh", "github-actions":
		var b strings.Builder
		b.WriteString("name: Astra Agent\n\non:\n  workflow_dispatch:\n    inputs:\n      prompt:\n        description: 任务描述\n        required: true\n        default: " + jsonYAML(promptVal) + "\n")
		if scheduleVal != "" {
			b.WriteString("  schedule:\n    - cron: " + jsonYAML(scheduleVal) + "\n")
		}
		b.WriteString("permissions:\n  contents: read\n\njobs:\n  astra-agent:\n    runs-on: ubuntu-latest\n    steps:\n      - name: 运行Astra Agent 任务\n        env:\n          ASTRA_AGENT_BASE: ${{ secrets.ASTRA_BASE_URL || '" + ghBaseSingle + "' }}\n          ASTRA_AGENT_TOKEN: ${{ secrets.ASTRA_CI_TOKEN }}\n          ASTRA_PROMPT: ${{ inputs.prompt || '" + ghDefaultSingle + "' }}\n        run: |\n          set -euo pipefail\n          curl -fsSL \"$ASTRA_AGENT_BASE/api/xj/agent/cli/download\" -o /tmp/astra-agent\n          chmod +x /tmp/astra-agent\n          /tmp/astra-agent run --mode " + modeVal + " --json \"$ASTRA_PROMPT\"\n")
		target := filepath.Join(root, ".github", "workflows", "astra-agent.yml")
		backup, err := writeWithBackup(target, b.String())
		if err != nil {
			return err
		}
		fmt.Printf("已生成 GitHub Actions 工作流：%s\n", target)
		if backup != "" {
			fmt.Printf("已备份原文件：%s\n", backup)
		}
		fmt.Println("下一步：在 GitHub 仓库 Settings → Secrets and variables → Actions 添加 Secret：")
		fmt.Println("  ASTRA_CI_TOKEN = <Astra Agent 的 CI 令牌>")
		fmt.Printf("  ASTRA_BASE_URL = %s（可选）\n", base)
		return nil
	case "gitlab", "gl", "gitlab-ci":
		var b strings.Builder
		b.WriteString("stages:\n  - astra-agent\n\n.astra_agent_base: &astra_agent_script\n  - apk add --no-cache curl >/dev/null 2>&1 || true\n  - |\n    set -eu\n    curl -fsSL \"${ASTRA_BASE_URL:-" + base + "}/api/xj/agent/cli/download\" -o /tmp/astra-agent\n    chmod +x /tmp/astra-agent\n    /tmp/astra-agent run --mode " + modeVal + " --json \"$ASTRA_PROMPT\"\n\n")
		b.WriteString("astra-agent:\n  stage: astra-agent\n  image: alpine:3.20\n  variables:\n    ASTRA_PROMPT: " + jsonYAML(promptVal) + "\n  rules:\n    - if: '$CI_PIPELINE_SOURCE == \"web\"'\n      when: manual\n  script: *astra_agent_script\n")
		if scheduleVal != "" {
			b.WriteString("\nastra-agent-scheduled:\n  stage: astra-agent\n  image: alpine:3.20\n  variables:\n    ASTRA_PROMPT: " + jsonYAML(promptVal) + "\n  rules:\n    - if: '$CI_PIPELINE_SOURCE == \"schedule\"'\n  script: *astra_agent_script\n")
		}
		ciPath := filepath.Join(root, ".gitlab-ci.yml")
		target := ciPath
		var backup string
		var err error
		if raw, rerr := os.ReadFile(ciPath); rerr == nil && len(bytes.TrimSpace(raw)) > 0 && !*force {
			target = filepath.Join(root, ".astra-agent-ci.yml")
			backup, err = writeWithBackup(target, b.String())
			if err == nil {
				fmt.Printf("已生成 GitLab CI 片段：%s\n", target)
				if backup != "" {
					fmt.Printf("已备份原文件：%s\n", backup)
				}
				fmt.Println("检测到已有 .gitlab-ci.yml，请在 .gitlab-ci.yml 中加入：")
				fmt.Println("  include:\n    - local: '.astra-agent-ci.yml'")
			}
		} else {
			backup, err = writeWithBackup(target, b.String())
			if err == nil {
				fmt.Printf("已生成 GitLab CI 配置：%s\n", target)
				if backup != "" {
					fmt.Printf("已备份原文件：%s\n", backup)
				}
			}
		}
		if err != nil {
			return err
		}
		fmt.Println("下一步：在 GitLab 项目 Settings → CI/CD → Variables 添加变量：")
		fmt.Println("  ASTRA_CI_TOKEN = <Astra Agent 的 CI 令牌>（勾选 Masked）")
		fmt.Printf("  ASTRA_BASE_URL = %s（可选）\n", base)
		if scheduleVal != "" {
			fmt.Printf("然后在 CI/CD → Schedules 新建定时流水线，cron 参考：%s\n", scheduleVal)
		}
		return nil
	default:
		return errors.New("--platform 只支持 github 或 gitlab")
	}
}

func cmdIdeInit(args []string) error {
	fs := flag.NewFlagSet("ide init", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dir := fs.String("dir", ".", "仓库根目录")
	projectId := fs.Int("project", 0, "默认绑定项目工作区 ID")
	modelName := fs.String("model", "", "默认模型（留空使用服务端默认）")
	group := fs.String("group", "", "默认分组（留空使用服务端默认）")
	mode := fs.String("mode", "build", "自定义任务默认权限模式")
	if err := fs.Parse(args); err != nil {
		return err
	}
	root := *dir
	if strings.TrimSpace(root) == "" {
		root = "."
	}
	vscodeDir := filepath.Join(root, ".vscode")
	if err := os.MkdirAll(vscodeDir, 0o755); err != nil {
		return fmt.Errorf("创建 .vscode 目录失败：%w", err)
	}
	baseArgs := func(extraPrompt string, extraContext string) []string {
		a := []string{"run"}
		if *projectId > 0 {
			a = append(a, "--project", strconv.Itoa(*projectId))
		}
		if strings.TrimSpace(*modelName) != "" {
			a = append(a, "--model", strings.TrimSpace(*modelName))
		}
		if strings.TrimSpace(*group) != "" {
			a = append(a, "--group", strings.TrimSpace(*group))
		}
		if extraContext != "" {
			a = append(a, "--context-file", extraContext)
		}
		a = append(a, extraPrompt)
		return a
	}
	newTasks := []map[string]any{
		{
			"label": "Astra Agent：解释当前文件", "type": "shell", "command": "astra-agent",
			"args":           baseArgs("请解释当前文件的结构、关键逻辑和潜在风险。", ""),
			"problemMatcher": []any{}, "presentation": map[string]any{"reveal": "always", "panel": "dedicated", "clear": false},
		},
		{
			"label": "Astra Agent：审查当前文件", "type": "shell", "command": "astra-agent",
			"args":           append([]string{"--mode", "plan"}, baseArgs("请审查当前文件，找出 Bug、边界条件或安全问题，并给出具体修改建议。", "${file}")...),
			"problemMatcher": []any{}, "presentation": map[string]any{"reveal": "always", "panel": "dedicated", "clear": false},
		},
		{
			"label": "Astra Agent：修复当前文件", "type": "shell", "command": "astra-agent",
			"args":           baseArgs("请检查并修复当前文件中的问题，完成后说明修改内容和验证方式。", "${file}"),
			"problemMatcher": []any{}, "presentation": map[string]any{"reveal": "always", "panel": "dedicated", "clear": false},
		},
		{
			"label": "Astra Agent：自定义任务", "type": "shell", "command": "astra-agent",
			"args":           append([]string{"--mode", strings.TrimSpace(*mode)}, baseArgs("${input:xjAgentPrompt}", "")...),
			"problemMatcher": []any{}, "presentation": map[string]any{"reveal": "always", "panel": "dedicated", "clear": false},
		},
	}
	// 注意：上面 review/fix 的模式参数要放在 run 子命令之后、其余参数之前。
	for i, t := range newTasks {
		if strings.HasPrefix(t["label"].(string), "Astra Agent：审查") {
			t["args"] = append([]string{"run", "--mode", "plan"}, stripRunPrefix(baseArgs("请审查当前文件，找出 Bug、边界条件或安全问题，并给出具体修改建议。", "${file}"))...)
		}
		if strings.HasPrefix(t["label"].(string), "Astra Agent：解释") {
			t["args"] = append([]string{"run", "--mode", "plan"}, stripRunPrefix(baseArgs("请解释当前文件的结构、关键逻辑和潜在风险。", ""))...)
		}
		if strings.HasPrefix(t["label"].(string), "Astra Agent：修复") {
			t["args"] = append([]string{"run", "--mode", "build"}, stripRunPrefix(baseArgs("请检查并修复当前文件中的问题，完成后说明修改内容和验证方式。", "${file}"))...)
		}
		if strings.HasPrefix(t["label"].(string), "Astra Agent：自定义") {
			t["args"] = append([]string{"run", "--mode", strings.TrimSpace(*mode)}, stripRunPrefix(baseArgs("${input:xjAgentPrompt}", ""))...)
		}
		newTasks[i] = t
	}
	tasksPath := filepath.Join(vscodeDir, "tasks.json")
	doc := map[string]any{"version": "2.0.0", "tasks": []any{}, "inputs": []any{
		map[string]any{"id": "xjAgentPrompt", "type": "promptString", "description": "告诉Astra Agent 要做什么", "default": ""},
	}}
	if raw, err := os.ReadFile(tasksPath); err == nil && len(raw) > 0 {
		_ = os.WriteFile(tasksPath+".bak-astra-agent", raw, 0o644)
		var existing map[string]any
		if json.Unmarshal(raw, &existing) == nil {
			if cur, ok := existing["tasks"].([]any); ok {
				kept := make([]any, 0, len(cur))
				for _, item := range cur {
					if m, ok := item.(map[string]any); ok {
						if label, _ := m["label"].(string); strings.HasPrefix(label, "Astra Agent：") {
							continue
						}
					}
					kept = append(kept, item)
				}
				doc["tasks"] = kept
			}
			if inputs, ok := existing["inputs"].([]any); ok {
				merged := make([]any, 0, len(inputs)+1)
				for _, item := range inputs {
					if m, ok := item.(map[string]any); ok {
						if id, _ := m["id"].(string); id == "xjAgentPrompt" {
							continue
						}
					}
					merged = append(merged, item)
				}
				merged = append(merged, doc["inputs"].([]any)...)
				doc["inputs"] = merged
			}
		}
	}
	cur, _ := doc["tasks"].([]any)
	for _, t := range newTasks {
		cur = append(cur, t)
	}
	doc["tasks"] = cur
	raw, _ := json.MarshalIndent(doc, "", "  ")
	if err := os.WriteFile(tasksPath, append(raw, '\n'), 0o644); err != nil {
		return fmt.Errorf("写入 %s 失败：%w", tasksPath, err)
	}
	notePath := filepath.Join(vscodeDir, "astra-agent.md")
	note := "# Astra Agent IDE 集成\n\n" +
		"已生成 `.vscode/tasks.json`。在 VS Code 中按 `Cmd/Ctrl+Shift+P` → `Tasks: Run Task` → 选择「Astra Agent：…」即可运行。\n\n" +
		"- 首次使用先在终端运行 `astra-agent login --base " + defaultServerURL + "`。\n" +
		"- 当前任务默认参数：项目 " + strconv.Itoa(*projectId) + "，模型 `" + firstNonEmpty(strings.TrimSpace(*modelName), "服务端默认") + "`，分组 `" + firstNonEmpty(strings.TrimSpace(*group), "服务端默认") + "`。\n" +
		"- 需要修改时，重新运行 `astra-agent ide init --project <ID> --model <模型> --group <分组>`，只会替换「Astra Agent：」开头的任务，不改动其他任务。\n"
	if _, err := os.Stat(notePath); os.IsNotExist(err) {
		_ = os.WriteFile(notePath, []byte(note), 0o644)
	}
	fmt.Printf("已写入 %s（%d 个Astra Agent 任务）。\n", tasksPath, len(newTasks))
	if _, err := os.Stat(tasksPath + ".bak-astra-agent"); err == nil {
		fmt.Printf("原 tasks.json 已备份为 %s\n", tasksPath+".bak-astra-agent")
	}
	return nil
}

func stripRunPrefix(args []string) []string {
	if len(args) > 0 && args[0] == "run" {
		return args[1:]
	}
	return args
}

func printHelp() {
	fmt.Print(`Astra Agent 命令行工具（astra-agent ` + cliVersion + `）

用法：
  astra-agent login [--base URL] [--username 用户]          登录并保存访问令牌
  astra-agent tui [选项]                                    进入交互式终端会话
  astra-agent run [选项] "<任务描述>"                       创建任务并等待结果
  astra-agent exec [选项] "<任务描述>"                      非交互执行（脚本/CI，默认 JSON 输出）
  astra-agent status <任务ID> [--json]                      查看任务详情
  astra-agent tasks [--json]                                列出最近任务
  astra-agent stop <任务ID>                                 停止任务
  astra-agent resume <任务ID> [--extra-steps 10]            断点续跑失败/已停止的任务
  astra-agent approve <任务ID> [--decision approve|deny]    审批任务中的写操作/命令
  astra-agent answer <任务ID> "<回答>"                      回答 Agent 的提问
  astra-agent projects                                       列出项目工作区
  astra-agent projects create --name 名称 [--repo URL]      创建项目
  astra-agent projects delete <项目ID>                      删除项目
  astra-agent checkpoints <任务ID> [--json]                 列出任务检查点
  astra-agent diff <任务ID> [--checkpoint ID] [--apply]     查看或应用检查点差异到本地仓库
  astra-agent completion <bash|zsh|fish>                    输出 shell 自动补全脚本
  astra-agent ide init [--dir .] [--project ID]             生成 VS Code tasks.json
  astra-agent version                                       查看版本

run 常用选项：
  --project ID          绑定项目工作区（推荐，能复用文件与 Git 历史）
  --model 模型          模型名称，留空使用服务端默认
  --group 分组          模型分组，留空使用服务端默认
  --mode 模式           plan / edit / build / guarded / yolo（默认 build）
  --max-cost 5          单任务金额上限（元）
  --context-file 文件   附带本地文件作为上下文，可重复指定
  --no-wait             创建后立即返回任务 ID
  --json                最终以 JSON 输出
  --timeout 900         等待秒数
  --goal "目标"         开启 Goal 目标模式并填写目标
  --acceptance "标准"   Goal 验收标准（分号或换行分隔）
  --allow-domain 域名   额外允许访问的公网域名，可重复指定（最多 20 个）

diff 常用选项：
  --checkpoint ID       基准检查点（默认任务开始时的检查点）
  --against current|ID  对比目标（默认当前工作区）
  --stat                只显示改动统计
  --apply               应用到 --dir 指定的本地目录（默认当前目录）
  --dir 目录            本地仓库目录
  --json                输出完整 JSON

tui 常用选项：
  --project ID          启动时绑定项目工作区
  --model / --group     覆盖默认模型与分组
  --mode 模式           默认权限模式（默认 build）
  --timeout 900         等待任务的最长秒数

shell 自动补全：
  bash:  astra-agent completion bash > ~/.local/share/bash-completion/completions/astra-agent
  zsh:   astra-agent completion zsh  > "${fpath[1]}/_astra-agent"
  fish:  astra-agent completion fish > ~/.config/fish/completions/astra-agent.fish

环境变量：ASTRA_AGENT_BASE、ASTRA_AGENT_TOKEN、ASTRA_AGENT_USERNAME、ASTRA_AGENT_PASSWORD（旧名 XJ_AGENT_* 仍兼容）
CI 令牌：ASTRA_AGENT_TOKEN 设为 astraci_ 开头时，会自动使用项目级 CI 接口（/api/xj/agent/ci/tasks；旧的 xjci_ 前缀仍兼容）
配置文件：~/.config/astra-agent/config.json（权限 0600）
`)
}

func runMain() int {
	if len(os.Args) < 2 {
		printHelp()
		return 0
	}
	cmd := os.Args[1]
	args := os.Args[2:]
	var err error
	switch cmd {
	case "help", "-h", "--help":
		printHelp()
		return 0
	case "version", "-v", "--version":
		fmt.Println("astra-agent", cliVersion)
		return 0
	case "login":
		err = cmdLogin(args)
	case "tui", "chat":
		err = cmdTUI(args)
	case "run":
		err = cmdRun(args)
	case "exec":
		err = cmdExec(args)
	case "checkpoints":
		err = cmdCheckpoints(args)
	case "diff":
		err = cmdDiff(args)
	case "completion":
		err = cmdCompletion(args)
	case "status":
		err = cmdStatus(args)
	case "tasks", "list":
		err = cmdTasks(args)
	case "stop":
		err = cmdStop(args)
	case "resume":
		err = cmdResume(args)
	case "approve":
		err = cmdApprove(args)
	case "answer":
		err = cmdAnswer(args)
	case "projects":
		err = cmdProjects(args)
	case "ci":
		err = cmdCI(args)
	case "ide", "init-ide", "init-vscode":
		if cmd == "ide" && len(args) > 0 && args[0] != "init" {
			err = errors.New("用法：astra-agent ide init [--dir .] [--project ID]")
		} else {
			if cmd == "ide" && len(args) > 0 {
				args = args[1:]
			}
			err = cmdIdeInit(args)
		}
	default:
		err = fmt.Errorf("未知命令：%s（运行 astra-agent help 查看用法）", cmd)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "错误："+err.Error())
		if errors.Is(err, syscall.EPIPE) {
			return 1
		}
		return 1
	}
	return 0
}

func main() {
	os.Exit(runMain())
}
