package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/term"
)

type tuiSession struct {
	cfg         cliConfig
	projectID   int
	projectName string
	projects    []cliProject
	mode        string
	model       string
	group       string
	allow       []string
	goalMode    bool
	goal        string
	acceptance  string
	timeoutSec  int
	color       bool
	history     []string
}

func tuiHistoryPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = "."
	}
	return filepath.Join(home, ".config", "astra-agent", "tui_history")
}

func tuiLoadHistory() []string {
	f, err := os.Open(tuiHistoryPath())
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 4096), 256*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line != "" {
			out = append(out, line)
		}
	}
	if len(out) > 200 {
		out = out[len(out)-200:]
	}
	return out
}

func tuiSaveHistory(history []string) {
	if len(history) > 200 {
		history = history[len(history)-200:]
	}
	p := tuiHistoryPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return
	}
	var b strings.Builder
	for _, line := range history {
		line = strings.ReplaceAll(strings.ReplaceAll(line, "\n", " "), "\r", " ")
		if strings.TrimSpace(line) != "" {
			b.WriteString(line)
			b.WriteString("\n")
		}
	}
	_ = os.WriteFile(p, []byte(b.String()), 0o600)
}

func (s *tuiSession) c(code, text string) string {
	if !s.color {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

func (s *tuiSession) dim(text string) string    { return s.c("2", text) }
func (s *tuiSession) bold(text string) string   { return s.c("1", text) }
func (s *tuiSession) green(text string) string  { return s.c("32", text) }
func (s *tuiSession) cyan(text string) string   { return s.c("36", text) }
func (s *tuiSession) yellow(text string) string { return s.c("33", text) }
func (s *tuiSession) red(text string) string    { return s.c("31", text) }

func (s *tuiSession) projectLabel() string {
	if s.projectID > 0 {
		if s.projectName != "" {
			return fmt.Sprintf("%s #%d", s.projectName, s.projectID)
		}
		return fmt.Sprintf("#%d", s.projectID)
	}
	return "无项目"
}

func (s *tuiSession) prompt() string {
	label := s.projectLabel()
	if s.color {
		return s.green("astra") + s.dim(" [") + s.cyan(label) + s.dim(" · "+s.mode+"]") + s.green(" › ") + "\x1b[0m"
	}
	return fmt.Sprintf("astra [%s · %s] › ", label, s.mode)
}

func (s *tuiSession) loadCLIInfo() {
	if isCIToken(s.cfg) {
		return
	}
	if strings.TrimSpace(s.model) != "" && strings.TrimSpace(s.group) != "" {
		return
	}
	var meta struct {
		DefaultModel string `json:"default_model"`
		DefaultGroup string `json:"default_group"`
	}
	if err := apiRequest(s.cfg, http.MethodGet, "/api/astra/agent/cli/info", nil, &meta); err != nil {
		return
	}
	if strings.TrimSpace(s.model) == "" {
		s.model = strings.TrimSpace(meta.DefaultModel)
	}
	if strings.TrimSpace(s.group) == "" {
		s.group = strings.TrimSpace(meta.DefaultGroup)
	}
}

func (s *tuiSession) refreshProjects() error {
	var list []cliProject
	if err := apiRequest(s.cfg, http.MethodGet, "/api/astra/agent/projects", nil, &list); err != nil {
		return err
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	s.projects = list
	if s.projectID > 0 {
		found := false
		for _, p := range list {
			if p.ID == s.projectID {
				s.projectName = p.Name
				found = true
				break
			}
		}
		if !found {
			s.projectID = 0
			s.projectName = ""
		}
	}
	return nil
}

func (s *tuiSession) banner() {
	fmt.Println()
	fmt.Println(s.bold("  Astra Agent 交互会话") + s.dim(" · astra-agent "+cliVersion))
	fmt.Printf("  %s %s\n", s.dim("连接"), s.cfg.BaseURL)
	model := s.model
	if model == "" {
		model = "服务端默认"
	}
	fmt.Printf("  %s %s  %s %s  %s %s\n", s.dim("模型"), model, s.dim("模式"), s.mode, s.dim("项目"), s.projectLabel())
	if len(s.allow) > 0 {
		fmt.Printf("  %s %s\n", s.dim("额外白名单"), strings.Join(s.allow, ", "))
	}
	fmt.Println(s.dim("  直接输入任务描述开始执行；输入 /help 查看命令，Tab 补全，↑↓ 历史，Ctrl-C 取消当前行。"))
	fmt.Println()
}

func (s *tuiSession) help() {
	fmt.Println(s.bold("会话命令"))
	fmt.Println("  /project [ID|名称|off]    查看或切换项目工作区")
	fmt.Println("  /model [名称]             查看或设置模型（留空使用服务端默认）")
	fmt.Println("  /group [分组]             查看或设置模型分组")
	fmt.Println("  /mode [模式]              查看或切换权限模式：plan/edit/build/guarded/yolo")
	fmt.Println("  /allow [域名...|clear]    设置本会话任务的额外网络白名单")
	fmt.Println("  /goal [目标|验收标准|off] 设置或关闭 Goal 目标模式（目标|验收标准用 | 分隔）")
	fmt.Println("  /tasks                    列出最近任务")
	fmt.Println("  /open <任务ID>            查看任务详情")
	fmt.Println("  /watch <任务ID>           实时跟踪任务直到结束（可交互审批/回答）")
	fmt.Println("  /stop <任务ID>            停止任务")
	fmt.Println("  /resume <任务ID>          断点续跑失败/已停止的任务")
	fmt.Println("  /approve <任务ID> [--remember] /deny <任务ID> /answer <任务ID> <回答>")
	fmt.Println("  /checkpoints <任务ID>     列出检查点")
	fmt.Println("  /diff <任务ID> [--apply]  查看差异或应用到当前本地仓库")
	fmt.Println("  /clear                    清屏")
	fmt.Println("  /help                     显示本帮助")
	fmt.Println("  /quit                     退出会话")
	fmt.Println(s.dim("  行编辑：Ctrl-A/E 行首/行尾，Ctrl-U/K 删除前后，Ctrl-W 删除词，Tab 补全命令。"))
}

func (s *tuiSession) complete(line string) []string {
	if !strings.HasPrefix(line, "/") {
		return nil
	}
	if strings.ContainsAny(line, " \t") {
		fields := strings.Fields(line)
		if len(fields) == 2 {
			switch fields[0] {
			case "/mode":
				var out []string
				for _, m := range []string{"plan", "edit", "build", "guarded", "yolo"} {
					if strings.HasPrefix(m, fields[1]) {
						out = append(out, "/mode "+m)
					}
				}
				return out
			case "/allow":
				if strings.HasPrefix("clear", fields[1]) {
					return []string{"/allow clear"}
				}
			case "/goal":
				if strings.HasPrefix("off", fields[1]) {
					return []string{"/goal off"}
				}
			}
		}
		return nil
	}
	var out []string
	for _, cmd := range []string{"/project", "/model", "/group", "/mode", "/allow", "/goal", "/tasks", "/open", "/watch", "/stop", "/resume", "/approve", "/deny", "/answer", "/checkpoints", "/diff", "/clear", "/help", "/quit"} {
		if strings.HasPrefix(cmd, strings.ToLower(line)) {
			out = append(out, cmd)
		}
	}
	return out
}

func (s *tuiSession) addHistory(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	if len(s.history) > 0 && s.history[len(s.history)-1] == line {
		return
	}
	s.history = append(s.history, line)
	if len(s.history) > 200 {
		s.history = s.history[len(s.history)-200:]
	}
	tuiSaveHistory(s.history)
}

func (s *tuiSession) setGoal(raw string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		if s.goalMode {
			fmt.Printf("Goal 模式：开启 · 目标：%s · 验收：%s\n", maxRunes(s.goal, 80), maxRunes(s.acceptance, 80))
		} else {
			fmt.Println("Goal 模式：关闭")
		}
		return
	}
	if raw == "off" || raw == "clear" || raw == "关闭" {
		s.goalMode = false
		s.goal = ""
		s.acceptance = ""
		fmt.Println("已关闭 Goal 模式。")
		return
	}
	s.goalMode = true
	if i := strings.Index(raw, "|"); i >= 0 {
		s.goal = strings.TrimSpace(raw[:i])
		s.acceptance = strings.TrimSpace(raw[i+1:])
	} else {
		s.goal = raw
		s.acceptance = ""
	}
	fmt.Printf("Goal 模式已开启：目标=%s", maxRunes(s.goal, 80))
	if s.acceptance != "" {
		fmt.Printf(" · 验收=%s", maxRunes(s.acceptance, 80))
	}
	fmt.Println()
}

func (s *tuiSession) handleSlash(line string) bool {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return false
	}
	cmd := strings.ToLower(fields[0])
	rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, fields[0]), ""))
	restRaw := strings.TrimSpace(line[len(fields[0]):])
	_ = rest
	switch cmd {
	case "/quit", "/exit", "/q":
		return true
	case "/help", "/h", "/?":
		s.help()
	case "/clear":
		_, _ = os.Stdout.WriteString("\x1b[H\x1b[2J")
		s.banner()
	case "/projects", "/project":
		if cmd == "/project" && restRaw != "" {
			target := strings.TrimSpace(restRaw)
			if target == "off" || target == "none" || target == "关闭" {
				s.projectID = 0
				s.projectName = ""
				fmt.Println("已取消项目绑定，后续任务使用一次性工作区。")
				return false
			}
			if err := s.refreshProjects(); err != nil {
				fmt.Println(s.red("加载项目失败：" + err.Error()))
				return false
			}
			var chosen *cliProject
			if id, err := strconv.Atoi(target); err == nil {
				for i := range s.projects {
					if s.projects[i].ID == id {
						chosen = &s.projects[i]
						break
					}
				}
			} else {
				for i := range s.projects {
					if strings.EqualFold(s.projects[i].Name, target) || strings.HasPrefix(strings.ToLower(s.projects[i].Name), strings.ToLower(target)) {
						chosen = &s.projects[i]
						break
					}
				}
			}
			if chosen == nil {
				fmt.Printf("未找到项目：%s。输入 /projects 查看可用项目。\n", target)
				return false
			}
			s.projectID = chosen.ID
			s.projectName = chosen.Name
			fmt.Printf("已切换项目：#%d %s\n", chosen.ID, chosen.Name)
			return false
		}
		if err := s.refreshProjects(); err != nil {
			fmt.Println(s.red("加载项目失败：" + err.Error()))
			return false
		}
		if len(s.projects) == 0 {
			fmt.Println("还没有项目，可在网页端创建，或运行 astra-agent projects create --name 名称。")
			return false
		}
		fmt.Println("项目列表：")
		for _, p := range s.projects {
			mark := "  "
			if p.ID == s.projectID {
				mark = "▶ "
			}
			state := "正常"
			if !p.WorkspaceAlive {
				state = "工作区丢失"
			}
			fmt.Printf("%s#%-4d %-24s %-10s 任务 %d  %s\n", mark, p.ID, p.Name, state, p.TaskCount, p.RepoURL)
		}
	case "/model":
		if restRaw != "" {
			s.model = restRaw
			if s.model == "default" || s.model == "默认" {
				s.model = ""
			}
		}
		if s.model == "" {
			fmt.Println("模型：服务端默认")
		} else {
			fmt.Printf("模型：%s\n", s.model)
		}
	case "/group":
		if restRaw != "" {
			s.group = restRaw
			if s.group == "default" || s.group == "默认" {
				s.group = ""
			}
		}
		if s.group == "" {
			fmt.Println("模型分组：服务端默认")
		} else {
			fmt.Printf("模型分组：%s\n", s.group)
		}
	case "/mode":
		if restRaw == "" {
			fmt.Printf("权限模式：%s（可选 plan / edit / build / guarded / yolo）\n", s.mode)
			return false
		}
		m := strings.ToLower(restRaw)
		ok := false
		for _, cand := range []string{"plan", "edit", "build", "guarded", "yolo"} {
			if m == cand {
				ok = true
				break
			}
		}
		if !ok {
			fmt.Println(s.red("无效模式；可选 plan / edit / build / guarded / yolo"))
		} else {
			s.mode = m
			fmt.Printf("权限模式已切换为 %s\n", m)
		}
	case "/allow":
		if restRaw == "" {
			if len(s.allow) == 0 {
				fmt.Println("额外网络白名单：未设置（仅默认依赖源）")
			} else {
				fmt.Printf("额外网络白名单：%s\n", strings.Join(s.allow, ", "))
			}
			return false
		}
		if restRaw == "clear" || restRaw == "clear " {
			s.allow = nil
			fmt.Println("已清空额外网络白名单。")
			return false
		}
		parts := strings.FieldsFunc(restRaw, func(r rune) bool {
			return r == ',' || r == '，' || r == ';' || r == '；' || r == ' ' || r == '\t'
		})
		var allow []string
		seen := map[string]bool{}
		for _, p := range parts {
			p = strings.ToLower(strings.TrimSpace(p))
			if p == "" || seen[p] {
				continue
			}
			seen[p] = true
			allow = append(allow, p)
		}
		if len(allow) > 20 {
			fmt.Println(s.red("额外网络白名单最多 20 个域名。"))
			return false
		}
		s.allow = allow
		fmt.Printf("额外网络白名单已设置为：%s\n", strings.Join(allow, ", "))
	case "/goal":
		s.setGoal(restRaw)
	case "/tasks":
		if err := cmdTasks(nil); err != nil {
			fmt.Println(s.red(err.Error()))
		}
	case "/open":
		id, err := tuiParseID(restRaw, "用法：/open <任务ID>")
		if err != nil {
			fmt.Println(s.red(err.Error()))
			return false
		}
		t, err := getTask(s.cfg, id)
		if err != nil {
			fmt.Println(s.red("读取任务失败：" + err.Error()))
			return false
		}
		s.printTask(t)
	case "/watch":
		id, err := tuiParseID(restRaw, "用法：/watch <任务ID>")
		if err != nil {
			fmt.Println(s.red(err.Error()))
			return false
		}
		if code, werr := watchTask(s.cfg, id, s.timeoutSec, false); werr != nil {
			fmt.Println(s.red("跟踪任务失败：" + werr.Error()))
		} else if code != 0 {
			fmt.Println(s.yellow(fmt.Sprintf("任务 #%d 未成功完成。", id)))
		}
	case "/stop":
		id, err := tuiParseID(restRaw, "用法：/stop <任务ID>")
		if err != nil {
			fmt.Println(s.red(err.Error()))
			return false
		}
		if err := cmdStop([]string{strconv.Itoa(id)}); err != nil {
			fmt.Println(s.red(err.Error()))
		}
	case "/resume":
		id, err := tuiParseID(restRaw, "用法：/resume <任务ID>")
		if err != nil {
			fmt.Println(s.red(err.Error()))
			return false
		}
		if err := cmdResume([]string{strconv.Itoa(id), "--timeout", strconv.Itoa(s.timeoutSec)}); err != nil {
			fmt.Println(s.red("续跑失败：" + err.Error()))
		}
	case "/approve":
		fields := strings.Fields(restRaw)
		if len(fields) == 0 {
			fmt.Println(s.red("用法：/approve <任务ID> [--remember]"))
			return false
		}
		args := []string{fields[0]}
		for _, f := range fields[1:] {
			if f == "--remember" || f == "-remember" {
				args = append(args, "--remember")
			}
		}
		if err := cmdApprove(args); err != nil {
			fmt.Println(s.red(err.Error()))
		}
	case "/deny":
		id, err := tuiParseID(restRaw, "用法：/deny <任务ID>")
		if err != nil {
			fmt.Println(s.red(err.Error()))
			return false
		}
		if err := cmdApprove([]string{strconv.Itoa(id), "--decision", "deny"}); err != nil {
			fmt.Println(s.red(err.Error()))
		}
	case "/answer":
		fields := strings.Fields(restRaw)
		if len(fields) < 2 {
			fmt.Println(s.red("用法：/answer <任务ID> <回答内容>"))
			return false
		}
		if err := cmdAnswer(fields); err != nil {
			fmt.Println(s.red(err.Error()))
		}
	case "/checkpoints":
		id, err := tuiParseID(restRaw, "用法：/checkpoints <任务ID>")
		if err != nil {
			fmt.Println(s.red(err.Error()))
			return false
		}
		if err := cmdCheckpoints([]string{strconv.Itoa(id)}); err != nil {
			fmt.Println(s.red(err.Error()))
		}
	case "/diff":
		if strings.TrimSpace(restRaw) == "" {
			fmt.Println(s.red("用法：/diff <任务ID> [--apply] [--stat] [--dir 目录]"))
			return false
		}
		if err := cmdDiff(strings.Fields(restRaw)); err != nil {
			fmt.Println(s.red(err.Error()))
		}
	default:
		fmt.Printf("未知命令：%s（输入 /help 查看可用命令）\n", cmd)
	}
	return false
}

func tuiParseID(raw, usage string) (int, error) {
	fields := strings.Fields(raw)
	if len(fields) != 1 {
		return 0, errors.New(usage)
	}
	id, err := strconv.Atoi(fields[0])
	if err != nil || id <= 0 {
		return 0, errors.New("任务 ID 无效")
	}
	return id, nil
}

func (s *tuiSession) printTask(t *cliTask) {
	title := oneLine(t.Title)
	fmt.Printf("#%d %s\n", t.ID, s.bold(title))
	fmt.Printf("  状态：%s · 模型：%s · 权限：%s · 步骤：%d\n", t.Status, t.Model, t.PermissionMode, t.StepCount)
	if t.ProjectID > 0 {
		fmt.Printf("  项目：#%d %s\n", t.ProjectID, t.ProjectName)
	}
	if t.GoalMode {
		fmt.Printf("  Goal：%s（%s）\n", maxRunes(t.Goal, 100), t.GoalStatus)
	}
	if strings.TrimSpace(t.Result) != "" {
		fmt.Printf("  结果：%s\n", maxRunes(oneLine(t.Result), 400))
	}
	if strings.TrimSpace(t.Error) != "" {
		fmt.Printf("  错误：%s\n", s.red(maxRunes(oneLine(t.Error), 400)))
	}
	if len(t.Artifacts) > 0 {
		fmt.Printf("  产物：%d 个\n", len(t.Artifacts))
	}
	if t.CanResume {
		fmt.Println(s.dim("  可断点续跑：输入 /resume " + strconv.Itoa(t.ID)))
	}
}

func (s *tuiSession) submitTask(prompt string) {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return
	}
	if isCIToken(s.cfg) {
		fmt.Println(s.red("CI 令牌不支持交互式会话，请使用 astra-agent exec。"))
		return
	}
	s.loadCLIInfo()
	if strings.TrimSpace(s.model) == "" || strings.TrimSpace(s.group) == "" {
		fmt.Println(s.red("缺少默认模型配置，请用 /model 模型名 和 /group 分组 设置。"))
		return
	}
	body := map[string]any{
		"prompt":          prompt,
		"model":           strings.TrimSpace(s.model),
		"group":           strings.TrimSpace(s.group),
		"permission_mode": s.mode,
		"project_id":      s.projectID,
		"confirmed":       true,
		"max_cost":        0,
	}
	if s.goalMode {
		goal := strings.TrimSpace(s.goal)
		if goal == "" {
			goal = prompt
		}
		body["goal_mode"] = true
		body["goal"] = goal
		body["acceptance_criteria"] = strings.TrimSpace(s.acceptance)
	}
	if len(s.allow) > 0 {
		body["network_allowlist"] = append([]string(nil), s.allow...)
	}
	var task cliTask
	if err := apiRequest(s.cfg, http.MethodPost, tasksBasePath(s.cfg), body, &task); err != nil {
		fmt.Println(s.red("创建任务失败：" + err.Error()))
		return
	}
	fmt.Printf("%s 已创建任务 #%d：%s\n", s.green("●"), task.ID, maxRunes(oneLine(task.Title), 80))
	code, err := watchTask(s.cfg, task.ID, s.timeoutSec, false)
	if err != nil {
		fmt.Println(s.red("跟踪任务失败：" + err.Error()))
		fmt.Printf("可稍后输入 /open %d 查看任务 #%d。\n", task.ID, task.ID)
		return
	}
	if code != 0 {
		fmt.Println(s.yellow(fmt.Sprintf("任务 #%d 未成功完成，输入 /open %d 查看详情。", task.ID, task.ID)))
	}
}

func cmdTUI(args []string) error {
	fs := flag.NewFlagSet("tui", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	projectId := fs.Int("project", 0, "项目工作区 ID")
	modelName := fs.String("model", "", "模型名称（留空使用服务端默认）")
	group := fs.String("group", "", "模型分组（留空使用服务端默认）")
	mode := fs.String("mode", "build", "权限模式：plan / edit / build / guarded / yolo")
	timeoutSec := fs.Int("timeout", 900, "等待任务的最长秒数")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg := loadConfig()
	if cfg.Token == "" {
		return errors.New("尚未登录，请先运行 astra-agent login --base " + cfg.BaseURL)
	}
	if isCIToken(cfg) {
		return errors.New("CI 令牌不支持交互式会话，请使用 astra-agent exec 进行非交互执行")
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("tui 需要在交互式终端中运行；脚本或 CI 请使用 astra-agent run / exec")
	}
	m := strings.ToLower(strings.TrimSpace(*mode))
	valid := false
	for _, cand := range []string{"plan", "edit", "build", "guarded", "yolo"} {
		if m == cand {
			valid = true
			break
		}
	}
	if !valid {
		return errors.New("权限模式无效，可选 plan / edit / build / guarded / yolo")
	}
	if *timeoutSec < 10 || *timeoutSec > 86400 {
		return errors.New("--timeout 需在 10 到 86400 秒之间")
	}
	s := &tuiSession{
		cfg: cfg, mode: m, model: strings.TrimSpace(*modelName), group: strings.TrimSpace(*group),
		timeoutSec: *timeoutSec,
		color:      os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb",
		history:    tuiLoadHistory(),
	}
	if *projectId < 0 {
		return errors.New("项目 ID 无效")
	}
	if *projectId > 0 {
		s.projectID = *projectId
	}
	_ = s.refreshProjects()
	if *projectId > 0 && s.projectID == 0 {
		return fmt.Errorf("项目 #%d 不存在或无权访问", *projectId)
	}
	s.loadCLIInfo()
	s.banner()
	defer tuiSaveHistory(s.history)

	for {
		line, err := tuiReadLine(s.prompt(), s.complete, s.history)
		if err != nil {
			if errors.Is(err, errTUIInterrupt) {
				continue
			}
			if errors.Is(err, io.EOF) {
				fmt.Println(s.dim("已退出 Astra Agent 会话。"))
				return nil
			}
			return err
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		s.addHistory(line)
		if strings.HasPrefix(line, "/") {
			if s.handleSlash(line) {
				fmt.Println(s.dim("已退出 Astra Agent 会话。"))
				return nil
			}
			continue
		}
		s.submitTask(line)
	}
}
