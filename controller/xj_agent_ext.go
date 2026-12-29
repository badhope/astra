package controller

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/badhope/astra/common"
	"github.com/badhope/astra/model"
)

// xjAgentToolEnv 把执行工具所需的上下文收拢，供主循环、断点审批续跑和子 Agent 复用。
type xjAgentToolEnv struct {
	Ctx                context.Context
	TaskID             int
	UserID             int
	WorkspaceDir       string
	Step               int
	TokenKey           string
	ModelName          string
	Group              string
	ProviderBaseURL    string
	ProviderAPIKey     string
	PermissionMode     string
	TrustedHooksDigest string
	OnPlan             func([]xjAgentPlanItem)
}

// ---------- Skills：管理员目录 + 用户技能库 + 任务工作区 .agents/skills ----------
type xjAgentSkill struct {
	Name        string
	Description string
	Body        string
	Source      string            // admin / user / workspace
	Files       map[string]string // 参考文件：相对路径 -> 文本内容
}

const (
	xjAgentSkillMaxFiles      = 20
	xjAgentSkillMaxFileBytes  = 32 * 1024
	xjAgentSkillMaxTotalBytes = 120 * 1024
)

func xjAgentSkillRefExtAllowed(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".md", ".txt", ".json", ".yaml", ".yml", ".csv", ".toml", ".ini", ".py", ".js", ".ts", ".tsx", ".jsx", ".sh", ".sql", ".html", ".css", ".xml", ".go", ".java", ".c", ".cpp", ".h", ".rb", ".php":
		return true
	}
	return false
}

// xjAgentReadSkillDirFiles 读取技能目录下的参考资料（references/、scripts/ 等），
// 跳过隐藏项与符号链接，限制数量、单文件与总量，避免技能包拖垮上下文或磁盘读取。
func xjAgentReadSkillDirFiles(root, skillRel string) map[string]string {
	out := map[string]string{}
	total := 0
	var walk func(rel string, depth int)
	walk = func(rel string, depth int) {
		if len(out) >= xjAgentSkillMaxFiles || depth > 3 {
			return
		}
		baseRel := skillRel
		if rel != "" {
			baseRel = skillRel + "/" + rel
		}
		entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(baseRel)))
		if err != nil {
			return
		}
		for _, e := range entries {
			if len(out) >= xjAgentSkillMaxFiles {
				return
			}
			name := e.Name()
			if name == "" || strings.HasPrefix(name, ".") {
				continue
			}
			childRel := name
			if rel != "" {
				childRel = rel + "/" + name
			}
			readRel := skillRel + "/" + childRel
			li, err := os.Lstat(filepath.Join(root, filepath.FromSlash(readRel)))
			if err != nil || li.Mode()&os.ModeSymlink != 0 {
				continue
			}
			if li.IsDir() {
				walk(childRel, depth+1)
				continue
			}
			if !li.Mode().IsRegular() || !xjAgentSkillRefExtAllowed(name) || li.Size() > xjAgentSkillMaxFileBytes {
				continue
			}
			data, err := xjAgentReadArtifactFile(root, filepath.FromSlash(readRel))
			if err != nil || len(data) == 0 || len(data) > xjAgentSkillMaxFileBytes || total+len(data) > xjAgentSkillMaxTotalBytes {
				continue
			}
			if bytes.IndexByte(data, 0) >= 0 {
				continue
			}
			out[childRel] = string(data)
			total += len(data)
		}
	}
	walk("", 0)
	return out
}

func xjAgentSkillsDir() string {
	dir := strings.TrimSpace(common.AgentEnv("XJ_AGENT_SKILLS_DIR"))
	if dir == "" {
		dir = "/opt/astra/agent_skills"
	}
	return dir
}

func xjAgentLoadSkills() []xjAgentSkill {
	root := xjAgentSkillsDir()
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	out := make([]xjAgentSkill, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		dirInfo, err := os.Lstat(filepath.Join(root, e.Name()))
		if err != nil || dirInfo.Mode()&os.ModeSymlink != 0 {
			continue
		}
		data, err := xjAgentReadArtifactFile(root, filepath.Join(e.Name(), "SKILL.md"))
		if err != nil || len(bytes.TrimSpace(data)) == 0 {
			continue
		}
		sk := xjAgentParseSkillMd(e.Name(), string(data))
		if sk.Name != "" {
			sk.Source = "admin"
			sk.Files = xjAgentReadSkillDirFiles(root, e.Name())
			out = append(out, sk)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if len(out) > 30 {
		out = out[:30]
	}
	return out
}

func xjAgentParseSkillMd(dirName, raw string) xjAgentSkill {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	name, desc := dirName, ""
	body := raw
	if strings.HasPrefix(raw, "---\n") {
		rest := raw[4:]
		if strings.Contains(rest, "\n---\n") || strings.HasPrefix(rest, "---\n") {
			idx := strings.Index(rest, "\n---")
			if idx >= 0 {
				head := rest[:idx]
				body = strings.TrimLeft(rest[idx+4:], "\n")
				for _, line := range strings.Split(head, "\n") {
					kv := strings.SplitN(line, ":", 2)
					if len(kv) != 2 {
						continue
					}
					k := strings.ToLower(strings.TrimSpace(kv[0]))
					v := strings.Trim(strings.TrimSpace(kv[1]), `"'`)
					switch k {
					case "name":
						if v != "" {
							name = v
						}
					case "description":
						desc = v
					}
				}
			}
		}
	}
	if desc == "" {
		for _, line := range strings.Split(body, "\n") {
			t := strings.TrimSpace(strings.TrimLeft(line, "#"))
			if t != "" {
				desc = t
				break
			}
		}
	}
	return xjAgentSkill{Name: xjTruncate(name, 80), Description: xjTruncate(desc, 200), Body: xjTruncate(strings.TrimSpace(body), 12000)}
}

func xjAgentLoadUserSkills(userId int) []xjAgentSkill {
	if userId <= 0 || model.DB == nil {
		return nil
	}
	list, err := model.ListXjAgentSkills(userId)
	if err != nil {
		return nil
	}
	out := make([]xjAgentSkill, 0, len(list))
	for _, row := range list {
		if row == nil || strings.TrimSpace(row.Name) == "" || strings.TrimSpace(row.Content) == "" {
			continue
		}
		sk := xjAgentParseSkillMd(row.Name, row.Content)
		sk.Name = xjTruncate(row.Name, 80)
		if strings.TrimSpace(row.Description) != "" {
			sk.Description = xjTruncate(strings.TrimSpace(row.Description), 200)
		}
		if sk.Description == "" {
			sk.Description = "用户技能"
		}
		sk.Source = "user"
		if files, ferr := model.ListXjAgentSkillFiles(row.Id); ferr == nil && len(files) > 0 {
			sk.Files = make(map[string]string, len(files))
			for _, f := range files {
				if f != nil && strings.TrimSpace(f.Path) != "" {
					sk.Files[f.Path] = f.Content
				}
			}
		}
		out = append(out, sk)
	}
	return out
}

func xjAgentLoadWorkspaceSkills(workspaceDir string) []xjAgentSkill {
	if strings.TrimSpace(workspaceDir) == "" {
		return nil
	}
	root := filepath.Join(workspaceDir, ".agents", "skills")
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	out := make([]xjAgentSkill, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		di, err := os.Lstat(filepath.Join(root, e.Name()))
		if err != nil || di.Mode()&os.ModeSymlink != 0 {
			continue
		}
		data, err := xjAgentReadArtifactFile(workspaceDir, filepath.Join(".agents", "skills", e.Name(), "SKILL.md"))
		if err != nil || len(bytes.TrimSpace(data)) == 0 {
			continue
		}
		sk := xjAgentParseSkillMd(e.Name(), string(data))
		if sk.Name != "" {
			sk.Source = "workspace"
			sk.Files = xjAgentReadSkillDirFiles(workspaceDir, ".agents/skills/"+e.Name())
			out = append(out, sk)
		}
	}
	return out
}

func xjAgentLoadSkillsForUser(userId int, workspaceDir string) []xjAgentSkill {
	merged := map[string]xjAgentSkill{}
	add := func(list []xjAgentSkill) {
		for _, sk := range list {
			key := strings.ToLower(strings.TrimSpace(sk.Name))
			if key == "" {
				continue
			}
			merged[key] = sk
		}
	}
	add(xjAgentLoadSkills())
	add(xjAgentLoadUserSkills(userId))
	add(xjAgentLoadWorkspaceSkills(workspaceDir))
	out := make([]xjAgentSkill, 0, len(merged))
	for _, sk := range merged {
		out = append(out, sk)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if len(out) > 60 {
		out = out[:60]
	}
	return out
}

func xjAgentLoadSkillByNameFor(userId int, workspaceDir, name string) (string, error) {
	want := strings.ToLower(strings.TrimSpace(name))
	if want == "" {
		return "", fmt.Errorf("load_skill 需要 name 参数")
	}
	for _, sk := range xjAgentLoadSkillsForUser(userId, workspaceDir) {
		if strings.ToLower(sk.Name) == want {
			src := "服务器技能"
			if sk.Source == "user" {
				src = "我的技能"
			} else if sk.Source == "workspace" {
				src = "项目技能"
			}
			text := "技能：" + sk.Name + "（" + src + "）\n\n" + sk.Body
			if len(sk.Files) > 0 {
				paths := make([]string, 0, len(sk.Files))
				for p := range sk.Files {
					paths = append(paths, p)
				}
				sort.Strings(paths)
				text += "\n\n参考文件（需要时用 read_skill_file 按路径读取）：\n- " + strings.Join(paths, "\n- ")
			}
			return text, nil
		}
	}
	return "", fmt.Errorf("未找到技能：%s", name)
}

// xjAgentReadSkillFileByNameFor 按需读取技能包里的单个参考文件，路径必须精确匹配技能包清单。
func xjAgentReadSkillFileByNameFor(userId int, workspaceDir, name, path string) (string, error) {
	wantName := strings.ToLower(strings.TrimSpace(name))
	wantPath := strings.Trim(strings.ReplaceAll(strings.TrimSpace(path), "\\", "/"), "/")
	if wantPath == "" {
		return "", fmt.Errorf("read_skill_file 需要 path 参数")
	}
	for _, sk := range xjAgentLoadSkillsForUser(userId, workspaceDir) {
		if strings.ToLower(sk.Name) != wantName {
			continue
		}
		content, ok := sk.Files[wantPath]
		if !ok {
			available := make([]string, 0, len(sk.Files))
			for p := range sk.Files {
				available = append(available, p)
			}
			sort.Strings(available)
			if len(available) == 0 {
				return "", fmt.Errorf("技能 %s 没有参考文件", sk.Name)
			}
			return "", fmt.Errorf("技能 %s 中不存在参考文件 %s；可用文件：%s", sk.Name, wantPath, strings.Join(available, "、"))
		}
		return "技能：" + sk.Name + " · 参考文件：" + wantPath + "\n\n" + content, nil
	}
	return "", fmt.Errorf("未找到技能：%s", name)
}

func xjAgentLoadSkillByName(name string) (string, error) {
	return xjAgentLoadSkillByNameFor(0, "", name)
}

func xjAgentSkillIndexPromptFor(userId int, workspaceDir string) string {
	skills := xjAgentLoadSkillsForUser(userId, workspaceDir)
	if len(skills) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n【可用技能（需要完整步骤时调用 load_skill 读取正文）】\n")
	total := 0
	for _, sk := range skills {
		tag := ""
		if sk.Source == "user" {
			tag = "（我的）"
		} else if sk.Source == "workspace" {
			tag = "（项目）"
		}
		fileHint := ""
		if len(sk.Files) > 0 {
			fileHint = fmt.Sprintf("（含 %d 个参考文件）", len(sk.Files))
		}
		line := fmt.Sprintf("- %s%s：%s%s\n", sk.Name, tag, sk.Description, fileHint)
		if total+len(line) > 2000 {
			break
		}
		b.WriteString(line)
		total += len(line)
	}
	return b.String()
}

func xjAgentSkillIndexPrompt() string {
	return xjAgentSkillIndexPromptFor(0, "")
}

// ---------- Hooks：管理员配置 + 任务工作区 .agents/hooks.json（需信任摘要） ----------
type xjAgentHookConfig struct {
	Event     string `json:"event"`
	Command   string `json:"command"`
	TimeoutMs int    `json:"timeout_ms"`
}

func xjAgentValidHookEvent(event string) bool {
	switch strings.ToLower(strings.TrimSpace(event)) {
	case "sessionstart", "userpromptsubmit", "pretooluse", "posttooluse", "stop":
		return true
	}
	return false
}

func xjAgentAdminHooks() []xjAgentHookConfig {
	rawCfg := strings.TrimSpace(common.AgentEnv("XJ_AGENT_HOOKS_JSON"))
	if rawCfg == "" {
		return nil
	}
	var hooks []xjAgentHookConfig
	if err := json.Unmarshal([]byte(rawCfg), &hooks); err != nil {
		return nil
	}
	return hooks
}

func xjAgentRunHookList(ctx context.Context, taskId int, event string, payload map[string]any, hooks []xjAgentHookConfig, source, dir string) (bool, string) {
	if taskId <= 0 || len(hooks) == 0 {
		return false, ""
	}
	payloadBytes, _ := json.Marshal(payload)
	if strings.TrimSpace(dir) == "" {
		dir = os.TempDir()
	} else if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		dir = os.TempDir()
	}
	var msgs []string
	prefix := ""
	if source != "" {
		prefix = "[" + source + "] "
	}
	for _, h := range hooks {
		if !strings.EqualFold(strings.TrimSpace(h.Event), event) || strings.TrimSpace(h.Command) == "" {
			continue
		}
		timeout := time.Duration(h.TimeoutMs) * time.Millisecond
		if timeout <= 0 || timeout > 10*time.Second {
			timeout = 5 * time.Second
		}
		hctx, cancel := context.WithTimeout(ctx, timeout)
		cmd := exec.CommandContext(hctx, "/bin/sh", "-c", h.Command)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"ASTRA_AGENT_HOOK_EVENT="+event,
			"ASTRA_AGENT_HOOK_SOURCE="+source,
			fmt.Sprintf("ASTRA_AGENT_TASK_ID=%d", taskId),
			// 旧名字保留给已有 hook 脚本
			"XJ_AGENT_HOOK_EVENT="+event,
			"XJ_AGENT_HOOK_SOURCE="+source,
			fmt.Sprintf("XJ_AGENT_TASK_ID=%d", taskId),
		)
		cmd.Stdin = bytes.NewReader(payloadBytes)
		out := newXjAgentHookBuffer(64 << 10)
		cmd.Stdout = out
		cmd.Stderr = out
		// A hook that forks a background child inheriting stdout/stderr must not
		// keep cmd.Run blocked after the hook timeout has fired.
		cmd.WaitDelay = 500 * time.Millisecond
		err := cmd.Run()
		cancel()
		text := xjTruncate(strings.TrimSpace(out.String()), 1000)
		if hctx.Err() == context.DeadlineExceeded {
			msgs = append(msgs, prefix+event+" hook 超时")
			continue
		}
		if err != nil {
			code := -1
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			}
			if code == 2 {
				return true, prefix + event + " hook 阻断：" + text
			}
			if text != "" {
				msgs = append(msgs, prefix+event+" hook 失败："+text)
			}
			continue
		}
		if strings.HasPrefix(text, "{") {
			var res struct {
				Block  bool   `json:"block"`
				Reason string `json:"reason"`
			}
			if json.Unmarshal([]byte(text), &res) == nil && res.Block {
				reason := res.Reason
				if reason == "" {
					reason = text
				}
				return true, prefix + event + " hook 阻断：" + xjTruncate(reason, 500)
			}
		}
		if text != "" {
			msgs = append(msgs, prefix+text)
		}
	}
	return false, strings.Join(msgs, "；")
}

// xjAgentRunHooks 保留旧签名：仅执行管理员配置的 hooks（单测与兼容使用）。
func xjAgentRunHooks(ctx context.Context, taskId int, event string, payload map[string]any) (bool, string) {
	return xjAgentRunHookList(ctx, taskId, event, payload, xjAgentAdminHooks(), "admin", os.TempDir())
}

// xjAgentProjectHooks 读取任务工作区 .agents/hooks.json，返回 hooks、sha256 摘要与事件列表。
func xjAgentProjectHooks(workspaceDir string) ([]xjAgentHookConfig, string, []string, error) {
	if strings.TrimSpace(workspaceDir) == "" {
		return nil, "", nil, nil
	}
	data, err := xjAgentReadArtifactFile(workspaceDir, filepath.Join(".agents", "hooks.json"))
	if err != nil {
		return nil, "", nil, err
	}
	if len(data) > 64*1024 {
		return nil, "", nil, fmt.Errorf("hooks.json 过大")
	}
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	var raw []xjAgentHookConfig
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, digest, nil, err
	}
	hooks := make([]xjAgentHookConfig, 0, len(raw))
	eventsSet := map[string]bool{}
	events := make([]string, 0, 5)
	for _, h := range raw {
		if !xjAgentValidHookEvent(h.Event) || strings.TrimSpace(h.Command) == "" {
			continue
		}
		if !eventsSet[strings.ToLower(h.Event)] {
			eventsSet[strings.ToLower(h.Event)] = true
			events = append(events, strings.ToLower(h.Event))
		}
		hooks = append(hooks, h)
	}
	sort.Strings(events)
	return hooks, digest, events, nil
}

func xjAgentProjectHooksTrusted(digest, trustedDigest string) bool {
	digest = strings.ToLower(strings.TrimSpace(digest))
	if digest == "" {
		return false
	}
	if strings.ToLower(strings.TrimSpace(trustedDigest)) == digest {
		return true
	}
	for _, item := range strings.Split(common.AgentEnv("XJ_AGENT_TRUSTED_HOOKS_DIGESTS"), ",") {
		if strings.ToLower(strings.TrimSpace(item)) == digest {
			return true
		}
	}
	return false
}

// xjAgentRunHooksForTask 同时执行管理员 hooks 与已信任的项目 hooks。
func xjAgentRunHooksForTask(ctx context.Context, taskId int, workspaceDir, trustedDigest, event string, payload map[string]any) (bool, string) {
	blocked, msg := xjAgentRunHookList(ctx, taskId, event, payload, xjAgentAdminHooks(), "admin", os.TempDir())
	if blocked {
		return true, msg
	}
	hooks, digest, _, err := xjAgentProjectHooks(workspaceDir)
	if err != nil || len(hooks) == 0 {
		return false, msg
	}
	// 信任状态可能在任务运行中被用户更新（信任或撤销），因此以数据库中的最新任务为准。
	if taskId > 0 && model.DB != nil {
		if fresh, e := model.GetXjAgentTaskById(taskId); e == nil && fresh != nil {
			trustedDigest = fresh.TrustedHooksDigest
		}
	}
	if !xjAgentProjectHooksTrusted(digest, trustedDigest) {
		return false, msg
	}
	b2, m2 := xjAgentRunHookList(ctx, taskId, event, payload, hooks, "project", workspaceDir)
	if b2 {
		if msg == "" {
			return true, m2
		}
		return true, strings.TrimSpace(msg + "；" + m2)
	}
	if m2 != "" {
		if msg == "" {
			msg = m2
		} else {
			msg = strings.TrimSpace(msg + "；" + m2)
		}
	}
	return false, msg
}

// ---------- 工具执行统一入口（主循环 / 审批续跑 / 子 Agent 复用） ----------
func xjAgentExecuteTool(env xjAgentToolEnv, action, inputStr string, tc *xjAgentToolCall) (string, []xjAgentArtifact, error) {
	action = strings.ToLower(strings.TrimSpace(action))
	if blocked, msg := xjAgentRunHooksForTask(env.Ctx, env.TaskID, env.WorkspaceDir, env.TrustedHooksDigest, "PreToolUse", map[string]any{
		"task_id": env.TaskID, "step": env.Step, "tool": action, "input": xjTruncate(inputStr, 2000),
	}); blocked {
		return "", nil, fmt.Errorf("%s", msg)
	}

	var out string
	var arts []xjAgentArtifact
	var err error
	switch action {
	case "web_search":
		out, err = xjAgentWebSearch(env.Ctx, inputStr)
	case "fetch_url":
		out, err = xjAgentFetchURL(env.Ctx, inputStr)
	case "apply_patch":
		out, arts, err = xjAgentApplyPatchTool(env, inputStr)
	case "update_plan":
		out, err = xjAgentUpdatePlanTool(env, inputStr)
	case "load_skill":
		name := strings.TrimSpace(inputStr)
		if strings.HasPrefix(name, "{") {
			var a struct {
				Name string `json:"name"`
			}
			if json.Unmarshal([]byte(name), &a) == nil {
				name = a.Name
			}
		}
		out, err = xjAgentLoadSkillByNameFor(env.UserID, env.WorkspaceDir, name)
	case "read_skill_file":
		var a struct {
			Name string `json:"name"`
			Path string `json:"path"`
		}
		if json.Unmarshal([]byte(inputStr), &a) != nil || strings.TrimSpace(a.Name) == "" || strings.TrimSpace(a.Path) == "" {
			err = fmt.Errorf("read_skill_file 需要 name 和 path 参数")
		} else {
			out, err = xjAgentReadSkillFileByNameFor(env.UserID, env.WorkspaceDir, a.Name, a.Path)
		}
	case "list_files":
		out, err = xjAgentListFilesTool(env.WorkspaceDir, inputStr)
	case "read_file":
		out, err = xjAgentReadFileTool(env.WorkspaceDir, inputStr)
	case "search_files":
		out, err = xjAgentSearchFilesTool(env.WorkspaceDir, inputStr)
	case "repo_map":
		out, err = xjAgentRepoMapTool(env.WorkspaceDir, inputStr)
	case "find_symbol":
		out, err = xjAgentFindSymbolTool(env.WorkspaceDir, inputStr)
	case "find_references":
		out, err = xjAgentFindReferencesTool(env.WorkspaceDir, inputStr)
	case "remember_project":
		out, err = xjAgentRememberProjectTool(env.TaskID, env.UserID, inputStr)
	case "blackboard_write":
		out, err = xjAgentBlackboardWriteTool(env.TaskID, inputStr)
	case "blackboard_read":
		out, err = xjAgentBlackboardReadTool(env.TaskID, inputStr)
	case "diagnostics":
		out, err = xjAgentDiagnosticsTool(env.Ctx, env.WorkspaceDir, inputStr)
	case "read_pdf":
		out, err = xjAgentReadPDFTool(env.Ctx, env.TaskID, env.WorkspaceDir, env.Step, inputStr)
	case "read_image":
		out, err = xjAgentReadImageTool(env.TaskID, env.WorkspaceDir, inputStr)
	case "browser_open", "browser_snapshot", "browser_click", "browser_fill", "browser_scroll", "browser_screenshot", "browser_close":
		out, arts, err = xjAgentBrowserAction(env.Ctx, env.TaskID, action, inputStr, env.Step)
	case "run_python":
		out, arts, err = xjAgentRunPython(env.Ctx, env.TaskID, env.WorkspaceDir, env.Step, inputStr)
		if err == nil && len(arts) > 0 {
			names := make([]string, 0, len(arts))
			for _, a := range arts {
				names = append(names, a.Name)
			}
			out += "\n[已保存产物：" + strings.Join(names, "、") + "]"
		}
	case "run_tests":
		out, arts, err = xjAgentRunTestsTool(env.Ctx, env.TaskID, env.WorkspaceDir, env.Step, inputStr)
	case "run_command":
		out, arts, err = xjAgentRunCommand(env.Ctx, env.TaskID, env.WorkspaceDir, env.Step, inputStr)
		if err == nil && len(arts) > 0 {
			names := make([]string, 0, len(arts))
			for _, a := range arts {
				names = append(names, a.Name)
			}
			out += "\n[已保存产物：" + strings.Join(names, "、") + "]"
		}
	case "task_output":
		out, arts, err = xjAgentTaskOutput(env.Ctx, env.TaskID, env.WorkspaceDir, env.Step, inputStr)
	case "task_stop":
		out, err = xjAgentTaskStop(env.TaskID, env.WorkspaceDir, inputStr)
	case "write_file":
		var wf struct {
			Name    string `json:"name"`
			Content string `json:"content"`
		}
		if tc != nil {
			wf.Name = tc.Name
			wf.Content = tc.Content
		}
		if strings.TrimSpace(wf.Name) == "" {
			_ = json.Unmarshal([]byte(inputStr), &wf)
		}
		if strings.TrimSpace(wf.Name) == "" {
			err = fmt.Errorf("write_file 需要提供 name（文件名）和 content（文件内容）")
		} else {
			content := []byte(wf.Content)
			if e := xjAgentWriteWorkspaceFile(env.WorkspaceDir, wf.Name, content); e != nil {
				err = fmt.Errorf("写入工作区失败：%v", e)
			} else {
				a, e := xjAgentSaveArtifact(env.TaskID, wf.Name, content)
				if e != nil {
					err = e
				} else {
					a.Step = env.Step
					arts = []xjAgentArtifact{a}
					out = fmt.Sprintf("文件已保存：%s（%d 字节），下一步 Python 可直接读取，用户也可在任务里下载", a.Name, a.Size)
				}
			}
		}
	case "spawn_subagent":
		prompt := strings.TrimSpace(inputStr)
		maxSteps := 6
		modeHint := "read"
		roleHint := ""
		contextHint := ""
		background := false
		if strings.HasPrefix(prompt, "{") {
			var a struct {
				Task       string `json:"task"`
				Prompt     string `json:"prompt"`
				MaxSteps   int    `json:"max_steps"`
				Mode       string `json:"mode"`
				Role       string `json:"role"`
				Context    string `json:"context"`
				Background bool   `json:"background"`
			}
			if json.Unmarshal([]byte(prompt), &a) == nil {
				if strings.TrimSpace(a.Task) != "" {
					prompt = a.Task
				} else if strings.TrimSpace(a.Prompt) != "" {
					prompt = a.Prompt
				}
				if a.MaxSteps > 0 {
					maxSteps = a.MaxSteps
				}
				if strings.EqualFold(strings.TrimSpace(a.Mode), "write") {
					modeHint = "write"
				}
				roleHint = a.Role
				contextHint = a.Context
				background = a.Background
			}
		}
		if prompt == "" {
			err = fmt.Errorf("spawn_subagent 需要 task 参数")
		} else if background {
			out, arts, err = xjAgentSpawnSubagentBackground(env, prompt, maxSteps, modeHint, roleHint, contextHint)
		} else {
			out, arts, err = xjAgentRunSubagent(env, prompt, maxSteps, modeHint, roleHint, contextHint)
		}
	case "subagent_output":
		out, err = xjAgentSubtaskOutput(env, inputStr)
	case "subagent_wait":
		out, err = xjAgentSubtaskWait(env, inputStr)
	case "subagent_stop":
		out, err = xjAgentSubtaskStop(env, inputStr)
	case "run_workflow":
		out, arts, err = xjAgentRunWorkflow(env, inputStr)
	case "mcp_search_tools":
		out, err = xjAgentMCPSearchTools(inputStr)
	case "mcp_call_tool":
		var req struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if e := json.Unmarshal([]byte(inputStr), &req); e != nil || strings.TrimSpace(req.Name) == "" {
			err = fmt.Errorf("mcp_call_tool 需要 name 和 arguments")
		} else {
			args := map[string]any{}
			if len(req.Arguments) > 0 {
				_ = json.Unmarshal(req.Arguments, &args)
			}
			local := xjAgentMCPResolveName(req.Name)
			out, err = xjAgentMCPCallToolArgs(env.Ctx, local, args)
		}
	case "mcp_resource":
		out, err = xjAgentMCPResource(inputStr)
	default:
		xjAgentExtMu.RLock()
		_, isDirectMCP := xjAgentMCPMeta[action]
		xjAgentExtMu.RUnlock()
		if isDirectMCP {
			out, err = xjAgentMCPCallTool(env.Ctx, action, inputStr)
		} else if _, ok := xjAgentDynamicToolSpecByName(action); ok {
			err = fmt.Errorf("动态工具 %s 没有可用的调用实现", action)
		} else {
			err = fmt.Errorf("未知工具：%s", action)
		}
	}
	if err == nil {
		if _, msg := xjAgentRunHooksForTask(env.Ctx, env.TaskID, env.WorkspaceDir, env.TrustedHooksDigest, "PostToolUse", map[string]any{
			"task_id": env.TaskID, "step": env.Step, "tool": action, "input": xjTruncate(inputStr, 1000), "output": xjTruncate(out, 1000),
		}); msg != "" {
			out += "\n[Hook] " + xjTruncate(msg, 500)
		}
	}
	return out, arts, err
}

// ---------- 子 Agent 2.0：角色化、隔离工作区、冲突安全合并与实时进度 ----------

type xjAgentSubagentReq struct {
	roleSpec    xjAgentSubagentRoleSpec
	wantWrite   bool
	subMode     string
	modeLabel   string
	prompt      string
	contextHint string
	maxSteps    int
}

func xjAgentPrepareSubagentReq(env xjAgentToolEnv, prompt string, maxSteps int, modeHint, roleHint, contextHint string) (xjAgentSubagentReq, error) {
	if maxSteps <= 0 {
		maxSteps = 4
	}
	if maxSteps > xjAgentSubagentMaxSteps {
		maxSteps = xjAgentSubagentMaxSteps
	}
	roleSpec, ok := xjAgentSubagentLookupRole(roleHint)
	if !ok {
		return xjAgentSubagentReq{}, fmt.Errorf("未知子 Agent 角色：%s（可选 researcher、reviewer、coder、tester、general）", strings.TrimSpace(roleHint))
	}
	wantWrite := strings.EqualFold(strings.TrimSpace(modeHint), "write")
	if roleSpec.DefaultMode == "read" {
		wantWrite = false
	} else if roleSpec.DefaultMode == "write" {
		wantWrite = true
	}
	parentMode, _ := xjAgentNormalizePermissionMode(env.PermissionMode)
	subMode := xjAgentModePlan
	if wantWrite {
		if parentMode == xjAgentModePlan {
			return xjAgentSubagentReq{}, fmt.Errorf("当前只读模式不允许派出可写的 %s 子 Agent", roleSpec.Name)
		}
		if parentMode == xjAgentModeEdit {
			subMode = xjAgentModeEdit
		} else {
			subMode = xjAgentModeBuild
		}
	}
	modeLabel := "read"
	if wantWrite {
		modeLabel = "write"
	}
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return xjAgentSubagentReq{}, fmt.Errorf("spawn_subagent 需要 task 参数")
	}
	contextHint = strings.TrimSpace(contextHint)
	if contextHint != "" && len([]rune(contextHint)) > xjAgentSubagentMaxContextRune {
		contextHint = string([]rune(contextHint)[:xjAgentSubagentMaxContextRune]) + "…（背景已截断）"
	}
	return xjAgentSubagentReq{roleSpec: roleSpec, wantWrite: wantWrite, subMode: subMode, modeLabel: modeLabel, prompt: prompt, contextHint: contextHint, maxSteps: maxSteps}, nil
}

func xjAgentRunSubagent(env xjAgentToolEnv, prompt string, maxSteps int, modeHint, roleHint, contextHint string) (string, []xjAgentArtifact, error) {
	return xjAgentRunSubagentLabeled(env, prompt, maxSteps, modeHint, roleHint, contextHint, "", "")
}

// xjAgentRunSubagentLabeled 同步执行一个子 Agent；workflow/phase 用于工作流子任务分组与界面展示。
func xjAgentRunSubagentLabeled(env xjAgentToolEnv, prompt string, maxSteps int, modeHint, roleHint, contextHint, workflow, phase string) (string, []xjAgentArtifact, error) {
	req, err := xjAgentPrepareSubagentReq(env, prompt, maxSteps, modeHint, roleHint, contextHint)
	if err != nil {
		return "", nil, err
	}
	// 先占并发槽，再登记子任务；每任务最多 4 个并发、8 个总量。
	release, err := xjAgentSubagentAcquire(env.Ctx, env.TaskID)
	if err != nil {
		return "", nil, err
	}
	defer release()
	now := common.GetTimestamp()
	sub := &model.XjAgentSubtask{
		ParentTaskId: env.TaskID,
		UserId:       env.UserID,
		Prompt:       xjTruncate(req.prompt, 2000),
		Role:         req.roleSpec.Name,
		Mode:         req.modeLabel,
		Status:       "running",
		Isolated:     req.wantWrite,
		Background:   false,
		Workflow:     xjTruncate(workflow, 60),
		Phase:        xjTruncate(phase, 60),
		CreatedAt:    now,
	}
	if err := xjAgentSubagentReserveRow(sub); err != nil {
		return "", nil, err
	}
	started := time.Now()
	xjAgentEventPublish(env.TaskID)
	xjTraceEvent(env.TaskID, "subagent_started", map[string]any{
		"subtask_id": sub.Id, "role": req.roleSpec.Name, "mode": req.modeLabel, "isolated": req.wantWrite,
		"max_steps": req.maxSteps, "background": false, "workflow": workflow, "phase": phase,
	}, 0)
	return xjAgentExecuteSubtask(env, req, sub, started)
}

// xjAgentSpawnSubagentBackground 异步启动子 Agent：登记 queued 子任务后立即返回，
// 后台 goroutine 独立运行（不随主循环单次工具调用结束而取消），主 Agent 用 subagent_wait / subagent_output 取结果。
func xjAgentSpawnSubagentBackground(env xjAgentToolEnv, prompt string, maxSteps int, modeHint, roleHint, contextHint string) (string, []xjAgentArtifact, error) {
	req, err := xjAgentPrepareSubagentReq(env, prompt, maxSteps, modeHint, roleHint, contextHint)
	if err != nil {
		return "", nil, err
	}
	now := common.GetTimestamp()
	sub := &model.XjAgentSubtask{
		ParentTaskId: env.TaskID,
		UserId:       env.UserID,
		Prompt:       xjTruncate(req.prompt, 2000),
		Role:         req.roleSpec.Name,
		Mode:         req.modeLabel,
		Status:       "queued",
		Isolated:     req.wantWrite,
		Background:   true,
		CreatedAt:    now,
	}
	if err := xjAgentSubagentReserveRow(sub); err != nil {
		return "", nil, err
	}
	started := time.Now()
	bgCtx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	xjAgentRegisterBackgroundSubtask(env.TaskID, sub.Id, cancel)
	xjAgentEventPublish(env.TaskID)
	xjTraceEvent(env.TaskID, "subagent_queued", map[string]any{
		"subtask_id": sub.Id, "role": req.roleSpec.Name, "mode": req.modeLabel,
		"isolated": req.wantWrite, "background": true, "max_steps": req.maxSteps,
	}, 0)
	taskID, subID := env.TaskID, sub.Id
	go func() {
		defer xjAgentUnregisterBackgroundSubtask(taskID, subID)
		defer cancel()
		env2 := env
		env2.Ctx = bgCtx
		release, aerr := xjAgentSubagentAcquire(bgCtx, taskID)
		if aerr != nil {
			st, msg := "failed", "子任务已取消"
			if errors.Is(aerr, context.Canceled) {
				st, msg = "stopped", "已手动停止"
			} else if errors.Is(aerr, context.DeadlineExceeded) {
				msg = "等待并发槽超时"
			}
			if model.DB != nil {
				_ = model.UpdateXjAgentSubtask(subID, xjAgentSubagentFinishFields(sub, st, "", msg, nil, nil, time.Since(started).Milliseconds()))
			}
			xjAgentEventPublish(taskID)
			xjTraceEvent(taskID, "subagent_finished", map[string]any{"subtask_id": subID, "role": req.roleSpec.Name, "status": st, "error": msg}, time.Since(started).Milliseconds())
			return
		}
		defer release()
		if model.DB != nil {
			_ = model.UpdateXjAgentSubtask(subID, map[string]any{"status": "running"})
		}
		xjAgentEventPublish(taskID)
		xjTraceEvent(taskID, "subagent_started", map[string]any{
			"subtask_id": subID, "role": req.roleSpec.Name, "mode": req.modeLabel,
			"isolated": req.wantWrite, "max_steps": req.maxSteps, "background": true,
		}, 0)
		_, _, _ = xjAgentExecuteSubtask(env2, req, sub, started)
	}()
	return fmt.Sprintf("[后台子 Agent 已启动] subtask_id=%d role=%s mode=%s isolated=%v max_steps=%d\n它会异步执行，不会阻塞当前步骤。你可以继续做其他工作；完成后必须调用 subagent_wait {\"subtask_id\":%d,\"timeout_sec\":120} 或 subagent_output {\"subtask_id\":%d} 获取并汇总它的结果；不再需要时可调用 subagent_stop {\"subtask_id\":%d} 停止。所有后台子 Agent 结束前调用 finish 会被系统阻止。", sub.Id, req.roleSpec.Name, req.modeLabel, req.wantWrite, req.maxSteps, sub.Id, sub.Id, sub.Id), nil, nil
}

func xjAgentExecuteSubtask(env xjAgentToolEnv, req xjAgentSubagentReq, sub *model.XjAgentSubtask, started time.Time) (string, []xjAgentArtifact, error) {
	roleSpec := req.roleSpec
	wantWrite := req.wantWrite
	subMode := req.subMode
	prompt := req.prompt
	contextHint := req.contextHint
	maxSteps := req.maxSteps

	childWorkspace := env.WorkspaceDir
	var shadow string
	var baseline map[string]string
	copySkipped := 0
	var err error
	if wantWrite {
		mu := xjAgentSubagentWorkspaceLock(env.TaskID)
		mu.Lock()
		shadow, baseline, copySkipped, err = xjAgentSubagentPrepareShadow(env.WorkspaceDir, env.TaskID, sub.Id)
		mu.Unlock()
		if err != nil {
			errMsg := "准备工作区副本失败：" + err.Error()
			fields := xjAgentSubagentFinishFields(sub, "failed", "", errMsg, nil, nil, time.Since(started).Milliseconds())
			if sub.Id > 0 && model.DB != nil {
				_ = model.UpdateXjAgentSubtask(sub.Id, fields)
			}
			xjAgentEventPublish(env.TaskID)
			xjTraceEvent(env.TaskID, "subagent_finished", map[string]any{
				"subtask_id": sub.Id, "role": roleSpec.Name, "status": "failed", "error": xjTruncate(errMsg, 300),
			}, time.Since(started).Milliseconds())
			return "", nil, fmt.Errorf("%s", errMsg)
		}
		if shadow != "" {
			defer os.RemoveAll(shadow)
		}
		childWorkspace = shadow
	}

	steps := []xjAgentStep{}
	allArts := []xjAgentArtifact{}
	completed := false
	complete := func(status, ans, errMsg string) (string, []xjAgentArtifact, error) {
		if completed {
			return ans, allArts, nil
		}
		completed = true
		var mergeRes *xjAgentSubagentMergeResult
		outText := ans
		var retErr error
		if status == "done" && shadow != "" {
			mu := xjAgentSubagentWorkspaceLock(env.TaskID)
			mu.Lock()
			mr, merr := xjAgentSubagentMerge(env.TaskID, env.WorkspaceDir, shadow, sub.Id, baseline)
			mu.Unlock()
			if merr != nil {
				status = "failed"
				errMsg = "隔离工作区合并失败：" + merr.Error()
				outText = strings.TrimSpace(ans + "\n\n[合并失败] " + merr.Error())
				retErr = merr
			} else {
				mergeRes = mr
				allArts = xjAgentMergeArtifacts(allArts, mr.Artifacts)
				summary := mr.Summary(copySkipped)
				outText = strings.TrimSpace(ans + "\n\n[" + summary + "]")
			}
		}
		dur := time.Since(started).Milliseconds()
		fields := xjAgentSubagentFinishFields(sub, status, ans, errMsg, steps, mergeRes, dur)
		if sub.Id > 0 && model.DB != nil {
			_ = model.UpdateXjAgentSubtask(sub.Id, fields)
		}
		xjAgentEventPublish(env.TaskID)
		tp := map[string]any{
			"subtask_id": sub.Id, "role": roleSpec.Name, "status": status,
			"step_count": len(steps), "isolated": shadow != "", "background": sub.Background,
		}
		if mergeRes != nil {
			tp["changed_files"] = len(mergeRes.ChangedFiles())
			tp["conflicts"] = len(mergeRes.Conflicts)
		}
		if errMsg != "" {
			tp["error"] = xjTruncate(errMsg, 300)
		}
		xjTraceEvent(env.TaskID, "subagent_finished", tp, dur)
		return outText, allArts, retErr
	}

	sys := xjAgentSubagentSystemPrompt(roleSpec, subMode, shadow != "")
	userMsg := "请完成以下子任务：\n" + prompt
	if contextHint != "" {
		userMsg = "主 Agent 提供的背景与上下文：\n" + contextHint + "\n\n请完成以下子任务：\n" + prompt
	}
	msgs := []map[string]any{
		{"role": "system", "content": sys},
		{"role": "user", "content": userMsg},
	}
	stepLimit := maxSteps
	for i := 0; i < stepLimit; i++ {
		if env.Ctx.Err() != nil {
			status, msg := "failed", "任务已取消"
			if sub.Background && errors.Is(env.Ctx.Err(), context.Canceled) {
				status, msg = "stopped", "已手动停止或任务已取消"
			}
			out, arts, _ := complete(status, "", msg)
			return out, arts, env.Ctx.Err()
		}
		var resp *xjAgentModelResponse
		var err error
		if env.Group == "provider" && env.ProviderBaseURL != "" {
			resp, err = xjAgentCallProviderModel(env.Ctx, env.ProviderBaseURL, env.ProviderAPIKey, env.ModelName, subMode, msgs)
		} else {
			resp, err = xjAgentCallModel(env.Ctx, env.TokenKey, env.ModelName, env.Group, subMode, msgs)
		}
		if err != nil {
			status, msg := "failed", err.Error()
			if env.Ctx.Err() != nil && sub.Background {
				status, msg = "stopped", "已手动停止或任务已取消"
			}
			out, arts, _ := complete(status, "", msg)
			return out, arts, err
		}
		var tc *xjAgentToolCall
		var rawContent string
		stepStarted := time.Now()
		if len(resp.ToolCalls) > 0 {
			nc := resp.ToolCalls[0]
			c, cerr := xjAgentNativeToolToCall(nc)
			if cerr != nil {
				msgs = append(msgs, map[string]any{"role": "user", "content": "工具调用参数错误：" + cerr.Error()})
				continue
			}
			tc = c
		} else if strings.TrimSpace(resp.Content) != "" {
			if parsed, ok := xjExtractJSON(resp.Content); ok {
				tc = parsed
				rawContent = resp.Content
			} else {
				ans := strings.TrimSpace(resp.Content)
				out, arts, ferr := complete("done", ans, "")
				return out, arts, ferr
			}
		} else {
			msgs = append(msgs, map[string]any{"role": "user", "content": "请继续调用允许的工具，或给出最终结论。"})
			continue
		}
		action := strings.ToLower(strings.TrimSpace(tc.Action))
		inputStr := xjAgentInputString(tc.Input)
		if action == "finish" {
			ans := strings.TrimSpace(inputStr)
			if ans == "" {
				msgs = append(msgs, map[string]any{"role": "user", "content": "finish 需要提供结论内容。"})
				continue
			}
			out, arts, ferr := complete("done", ans, "")
			return out, arts, ferr
		}
		if action == "spawn_subagent" || action == "update_plan" || action == "run_workflow" || action == "subagent_output" || action == "subagent_wait" || action == "subagent_stop" || !xjAgentModeAllowsTool(subMode, action) {
			msg := fmt.Sprintf("子 Agent 当前角色 %s（模式 %s）不允许使用工具 %s，请改用允许的工具。", roleSpec.Name, subMode, action)
			msgs = append(msgs, map[string]any{"role": "user", "content": msg})
			continue
		}
		subEnv := env
		subEnv.WorkspaceDir = childWorkspace
		subEnv.Step = env.Step + i + 1
		subEnv.PermissionMode = subMode
		subEnv.OnPlan = nil
		out, arts, ierr := xjAgentExecuteTool(subEnv, action, inputStr, tc)
		if ierr != nil {
			out = "工具执行出错：" + ierr.Error()
		}
		allArts = xjAgentMergeArtifacts(allArts, arts)
		st := xjAgentStep{
			Index:            i + 1,
			Thought:          xjTruncate(tc.Thought, 400),
			Action:           action,
			Input:            xjTruncate(inputStr, 2000),
			Output:           xjTruncate(strings.TrimSpace(out), 2500),
			DurationMs:       time.Since(stepStarted).Milliseconds(),
			PromptTokens:     resp.Usage.PromptTokens,
			CompletionTokens: resp.Usage.CompletionTokens,
			CachedTokens:     resp.Usage.CachedTokens,
			At:               common.GetTimestamp(),
		}
		steps = append(steps, st)
		if sub.Id > 0 && model.DB != nil {
			sb, _ := json.Marshal(steps)
			_ = model.UpdateXjAgentSubtask(sub.Id, map[string]any{"steps_json": string(sb), "step_count": len(steps)})
		}
		xjAgentEventPublish(env.TaskID)
		xjTraceEvent(env.TaskID, "subagent_step", map[string]any{
			"subtask_id": sub.Id, "role": roleSpec.Name, "step": i + 1, "action": action,
		}, time.Since(stepStarted).Milliseconds())
		if rawContent != "" {
			msgs = append(msgs, map[string]any{"role": "assistant", "content": xjTruncate(rawContent, 4000)})
		} else if resp.Content != "" {
			msgs = append(msgs, map[string]any{"role": "assistant", "content": xjTruncate(resp.Content, 2000)})
		}
		msgs = append(msgs, map[string]any{
			"role":    "user",
			"content": fmt.Sprintf("工具结果（第 %d 步 %s）：\n%s\n\n请继续，完成后调用 finish。", i+1, action, st.Output),
		})
	}
	err = fmt.Errorf("子 Agent 在 %d 步内没有给出结论", stepLimit)
	out, arts, _ := complete("failed", "", err.Error())
	return out, arts, err
}
