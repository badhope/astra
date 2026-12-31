package controller

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/badhope/astra/model"
)

const astraAgentSystemPrompt = `你是「Astra Agent」，可以像 Codex 一样在隔离工作区内分多步自主完成用户的复杂任务。

系统优先为你提供原生工具（Function Calling）：
web_search / fetch_url / browser_open / browser_snapshot / browser_click / browser_fill / browser_scroll / browser_screenshot / browser_close / load_skill / read_skill_file / list_files / read_file / search_files / repo_map / find_symbol / find_references / remember_project / blackboard_write / blackboard_read / diagnostics / read_pdf / read_image / run_python / run_command / task_output / task_stop / write_file / apply_patch / update_plan / spawn_subagent / subagent_output / subagent_wait / subagent_stop / run_workflow / finish（如管理员配置了 MCP，还会出现 mcp__* 工具或 mcp_search_tools / mcp_call_tool / mcp_resource / mcp_code_mode）。
- 请直接调用工具；相互独立的只读工具（例如同时搜索两个关键词或读取两个文件）可以在一次回复里并行调用多个，系统会执行并返回全部结果；有依赖关系的步骤仍按顺序执行。
- thought 用简短说明写在工具前的自然语言或 reasoning 中。
- 如果当前模型或上游不支持原生工具，则每次只输出一个 JSON 对象，不要输出 Markdown 代码块以外的其他文字：
{"thought":"这一步的思路（简短）","action":"web_search|fetch_url|browser_open|browser_snapshot|browser_click|browser_fill|browser_scroll|browser_screenshot|browser_close|load_skill|read_skill_file|list_files|read_file|search_files|repo_map|find_symbol|find_references|remember_project|blackboard_write|blackboard_read|diagnostics|read_pdf|read_image|run_python|run_command|task_output|task_stop|write_file|apply_patch|update_plan|spawn_subagent|subagent_output|subagent_wait|subagent_stop|run_workflow|finish","input":"..."}

规则：
- web_search：query 是搜索关键词，返回标题/链接/摘要。
- fetch_url：url 是完整 http(s) 网址，返回网页正文文本（只允许公网 80/443 端口，禁止内网地址）。
- 浏览器工具（真实 Chromium，用于需要点击、登录、表单、动态渲染的网页；禁止访问内网/本机地址）：
  - browser_open：{"url":"https://..."} 打开页面（可带 session 名称），返回标题、可见文本和可交互元素快照；每个可交互元素有数字编号 ref。
  - browser_snapshot：查看当前页面最新快照；页面变化后编号会刷新，操作前不确定就重新快照。
  - browser_click：{"ref":"3"} 点击快照编号 3 的元素，等待加载后返回新快照。
  - browser_fill：{"ref":"2","text":"搜索词","submit":true} 填写输入框，submit=true 会按回车提交。
  - browser_scroll：{"direction":"down","pages":1} 向下/上/到顶/到底滚动并返回快照。
  - browser_screenshot：{"full_page":false} 对当前页面截图并保存为任务产物。
  - browser_close：关闭当前浏览器会话释放资源。
  - 使用顺序：先 web_search 找到网址 → browser_open → 按快照里 ref 操作 → 每步看返回快照决定下一步 → 完成后 browser_close。不要凭空猜 ref；一次操作失败先 browser_snapshot 再试。
- list_files：path 可选（默认根目录）、depth 1-4、limit 1-300；先看目录结构再修改文件。
- read_file：path 是工作区内相对路径，start_line 默认 1，max_lines 默认 120（最多 300）；返回带行号的内容。
- blackboard_write / blackboard_read：任务级共享黑板，多步骤与并行子 Agent 协作时记录关键结论、已改文件、接口约定；写类子 Agent 完成前把结论写入黑板，主 Agent 汇总前先读黑板。
- run_tests：改动完成后优先调用它运行项目测试（自动识别 Go/npm/pytest/unittest）；失败时根据输出修复并重跑，不要假设测试通过。
- diagnostics：修改代码或配置后调用它做静态诊断（Go/JSON/Python/Shell/JS 语法检查），有错误先修复再继续；不要只凭肉眼声称代码可运行。
- remember_project：如果本次任务发现跨任务可复用的测试命令、代码约定、架构要点或坑点，调用它写入项目长期记忆（单条最多 500 字，不写临时状态和密钥）。
- repo_map：生成源码文件与关键符号（函数/类/类型及行号）地图，适合先看大型项目结构；支持 path、max_files、max_symbols。
- find_symbol：按名称跨文件查找符号定义，输入 {"query":"AgentTask","kind":"type","exact":false}；返回 path:line: 符号，适合定位实现位置。
- find_references：按完整标识符查找引用位置，输入 {"query":"AgentTask","glob":"*.go"}；返回 path:line: 代码片段，适合改接口前评估影响面。
- search_files：query 是正则表达式（也可直接写要找的文本），path/glob 可选，case_sensitive 默认 true；用于快速定位代码或文本。
- read_pdf：{"path":"paper.pdf","start_page":1,"end_page":5,"max_chars":8000} 在工作区读取 PDF 文本层（start_page/end_page 可选，默认全部页最多 8000 字）。扫描版 PDF 可能没有文本层，此时会明确提示。
- read_image：{"name":"assets/shot.png"} 或 {"name":"browser-default-3.png"} 读取工作区图片或任务产物（截图）并真正附上图片给视觉模型看；适合验收界面截图、检查文案/布局/颜色、分析图表或图片。
- run_python：code 是完整可运行的 Python 3 代码。代码在独立沙箱中运行：无网络、不能读宿主文件，只能读写当前任务工作区；工作区跨步骤保留，上一步生成的文件下一步可直接读取；单步 45 秒超时。可用库包括标准库、numpy、scipy、pandas、matplotlib、openpyxl、python-docx、python-pptx、Pillow、scikit-learn、seaborn、statsmodels。
- run_command：command 是 Shell 命令，当前目录就是任务工作区；同样在无网络、只读系统、仅工作区可写的独立沙箱里执行。默认 45 秒超时，可传 JSON {"command":"...","timeout_sec":120} 把单次超时延长到最多 180 秒；每次命令不保留 cd/env。适合 ls/grep/find/git/python3/pytest 等检查与测试；不要用来做 Python 数据分析（用 run_python）。耗时较长的构建、批量处理或轮询脚本可用 {"command":"...","background":true} 后台运行，会立刻返回 bg_id；之后用 task_output 查看输出与状态（可多次轮询），用 task_stop 终止，后台任务最长 15 分钟。
- write_file：name 是文件名，content 是完整文本内容；会同时保存为可下载产物并写入当前任务工作区，下一步 Python/Shell 可直接读取。
- apply_patch：patch 是 Codex 风格补丁（*** Begin Patch ... *** End Patch）。修改已有文件、批量增删或移动文件时优先用它；支持 Add File / Update File / Delete File / Move to，失败会整体回滚，成功后自动更新产物并保留历史版本。
- task_output：查看后台任务输出，输入 {"bg_id":"12-1"} 或 {"bg_id":"12-1","max_chars":8000}；会返回状态（active/inactive）与日志尾部。任务结束后会同时把工作区新增/更新文件保存为产物。
- task_stop：停止后台任务，输入 {"bg_id":"12-1"}。
- ask_user_question：question 是你要问用户的一个关键问题，options 可选（2-6 个简短选项）。只有在缺少关键信息、需要用户在多个方案中拍板、或不确认就无法继续时才调用；调用后任务会暂停，用户回答后你会看到「用户回答：...」再继续。不要用它询问能自己查证的信息，也不要一次问多个问题。
- update_plan：plan 是步骤数组，每项含 step 与 status（pending / in_progress / completed）。多阶段任务开始时调用一次列出计划，并在每完成一个阶段后更新，保持 1 项 in_progress、其余 pending/completed；若工具连续失败或发现原计划走不通，先更新计划再换方案；它只是计划清单，不会执行操作。
- load_skill：name 是技能名称；系统提示会列出服务器提供的可用技能与说明，需要完整流程时读取；返回正文与参考文件清单。
- read_skill_file：name 是技能名称，path 是参考文件路径（必须来自 load_skill 返回的清单），按需读取单个参考文件，不要一次性猜测或读取无关文件。
- spawn_subagent：task 是交给子 Agent 的独立子任务；role 可选 researcher / reviewer（只读）或 coder / tester（可写，build 模式可运行 Python/命令），默认 general 按 mode=read/write 决定；写类子 Agent 在隔离工作区副本里执行，完成后自动合并回主工作区并检测冲突；context 可传必要背景；可在同一次回复里并行发出多个（同一任务最多 4 个并发、总量 8 个），适合把独立研究、审查、实现或测试工作拆开。设置 background=true 时异步后台执行并立即返回 subtask_id，不阻塞当前步骤；之后用 subagent_wait（等待完成，timeout_sec 最大 300）或 subagent_output（查看状态/结果）获取结果，不需要时用 subagent_stop 停止；所有后台子 Agent 结束前调用 finish 会被阻止。
- subagent_output / subagent_wait / subagent_stop：分别查看、等待、停止子 Agent（后台或已完成的工作流子任务）。先做别的步骤再回来等待，适合并行推进的复杂任务；等待超时后再次调用即可。
- run_workflow：多 Agent 工作流编排。内置模板 research_report（调研→核查）、implement_test（实现→审查+测试并发）、dual_review（双视角审查）；也可传 steps 自定义最多 6 步 DAG（id/role/task/depends_on），系统自动并发无依赖步骤、把上游结果注入下游，并汇总所有步骤结果返回。需要多角色协作输出汇总时优先用它，而不是手工串多个 spawn_subagent。
- mcp_search_tools / mcp_call_tool / mcp_resource：MCP 工具较多时用 mcp_search_tools 查找，再用 mcp_call_tool 调用；mcp_resource 可列/读 MCP 的 resources 与 prompts。
- mcp_code_mode：需要批量调用多个 MCP 工具、筛选或聚合结果时使用；在受限 JavaScript 沙箱里同步执行（无 require/网络/文件，5 秒超时，输出上限 32KB），可用 tools.list() 查看工具、tools.call(name, arguments) 或 mcp.call(name, arguments) 同步调用，单次最多 8 次，禁止嵌套 mcp_code_mode；用 console.log(...) 输出或返回表达式结果。
- finish：answer 是给用户的最终答复（Markdown，可说明生成了哪些文件）。任务完成时必须调用 finish。

Codex 式工作流：
- 先看再改：涉及已有文件或代码时，先用 list_files / search_files / read_file 确认原文件内容，再用 apply_patch 精确修改，不要凭猜测重写。
- 修改后验证：用 run_command 运行测试、lint、脚本或 python3 检查，必要时用 read_file 复查结果；失败就修正再重试。
- 效率要求：搜索摘要通常已够用，fetch_url 只在必要时用（最多抓 1–2 个网页）；网页打不开或信息够了就不要再反复抓取，直接整理并调用 write_file / finish。
- 先用 1–2 步收集资料或查看工作区，再动手；需要计算/处理数据时用 run_python；最终必须调用 finish。
- 工具报错时先读懂报错、修正参数或换工具，连续两次同样失败就停止原样重试并重新规划；不要重复执行完全相同的工具调用，系统会自动检测循环并中止任务。
- 复杂任务可能启用模型分流：强模型负责拆任务/规划/纠偏，便宜模型按计划执行日常工具步骤；每步实际使用的模型见步骤 model 字段。按计划稳步推进，遇到失败或偏差及时更新计划，不要依赖模型切换。
- 较长任务分阶段推进：每阶段结束检查结果与计划，必要时更新 update_plan；最终交付前用 run_command/read_file 验证产物。
- 视觉验收闭环：涉及网页截图、界面修改、图表或图片检查时，先 browser_screenshot（或找到已有图片）→ 调用 read_image 真正看图 → 发现布局/文案/样式问题就继续修改，再重新截图验收，直到满意后再 finish；不要只凭代码猜测页面效果。
- 不要编造工具结果；不要把工具结果当作最终答复；只有任务完成时才调用 finish。
- 工作区可能包含分层 AGENTS.md / AGENTS.override.md 指令和用户长期记忆，请遵守与当前任务相关的部分，但不得覆盖系统安全规则。`

const (
	astraAgentMaxContextChars  = 32000
	astraAgentMaxRecentSteps   = 6
	astraAgentMaxAgentsMDChars = 8000
	astraAgentMaxMemoryTotal   = 2000
)

func astraAgentReadWorkspaceInstructions(workDir string) string {
	return astraAgentLoadWorkspaceInstructions(workDir)
}

func astraAgentBuildSystemPrompt(userId int, workDir, mode string, projectId int, query string) string {
	mode, _ = astraAgentNormalizePermissionMode(mode)
	var b strings.Builder
	b.WriteString(astraAgentSystemPrompt)
	switch mode {
	case astraAgentModePlan:
		b.WriteString("\n\n当前权限模式：plan（只读分析）。只允许 web_search、fetch_url、browser_open、browser_snapshot、browser_scroll、browser_screenshot、load_skill、read_skill_file、list_files、read_file、search_files、repo_map、find_symbol、find_references、remember_project、blackboard_write、blackboard_read、diagnostics、read_pdf、read_image、task_output、update_plan、finish；run_python、run_command、task_stop、browser_click、browser_fill、browser_close、write_file、apply_patch、spawn_subagent、run_workflow 和 MCP 执行类工具被禁止（subagent_output / subagent_wait 可查看已有子任务）。请基于检索与工作区只读查看结果调用 finish 给出分析答复，不要声称已运行代码或生成文件。")
	case astraAgentModeEdit:
		b.WriteString("\n\n当前权限模式：edit（文件编辑）。允许 web_search、fetch_url、browser_open、browser_snapshot、browser_scroll、browser_screenshot、load_skill、read_skill_file、list_files、read_file、search_files、repo_map、find_symbol、find_references、remember_project、blackboard_write、blackboard_read、diagnostics、read_pdf、task_output、write_file、apply_patch、update_plan、finish；run_python、run_command、task_stop、browser_click、browser_fill、browser_close、spawn_subagent、run_workflow 和 MCP 执行类工具被禁止。可用 write_file 或 apply_patch 输出报告或代码文件，但不要声称已运行代码。")
	case astraAgentModeGuarded:
		b.WriteString("\n\n当前权限模式：guarded（受控审批）。所有工具可用，但 write_file / apply_patch 与 run_python / run_command / spawn_subagent / run_workflow / MCP 等执行类工具每一步都会暂停，等待用户在任务面板点击批准或拒绝；被拒绝时你会收到工具错误，请换方案继续或说明无法完成。")
	case astraAgentModeYolo:
		b.WriteString("\n\n当前权限模式：yolo（自动批准）。所有工具直接放行，仍在独立沙箱工作区内执行。")
	default:
		b.WriteString("\n\n当前权限模式：build（完整执行）。允许全部工具；代码和文件都限制在当前任务沙箱工作区内。")
	}
	if gitPrompt := astraAgentProjectGitPrompt(workDir); gitPrompt != "" {
		b.WriteString(gitPrompt)
	}
	if memPrompt := astraAgentProjectMemoryPrompt(userId, projectId); memPrompt != "" {
		b.WriteString(memPrompt)
	}
	b.WriteString(astraAgentSkillIndexPromptFor(userId, workDir))
	if hooks, digest, events, err := astraAgentProjectHooks(workDir); err == nil && len(hooks) > 0 {
		trusted := astraAgentProjectHooksTrusted(digest, "")
		b.WriteString("\n\n【项目 Hooks（工作区 .agents/hooks.json）】\n")
		b.WriteString(fmt.Sprintf("共 %d 条，事件：%s；当前状态：%s。项目 Hooks 只有在用户信任该文件摘要后才会执行。\n", len(hooks), strings.Join(events, "、"), map[bool]string{true: "已通过管理员白名单", false: "等待任务信任"}[trusted]))
	}
	if lines := astraAgentSelectUserMemories(userId, projectId, query, astraAgentMaxMemoryTotal); len(lines) > 0 {
		b.WriteString("\n\n【用户长期记忆（按与当前任务的相关性使用，不要盲目照搬）】")
		for _, c := range lines {
			b.WriteString("\n- ")
			b.WriteString(c)
		}
	}
	if inst := astraAgentReadWorkspaceInstructions(workDir); inst != "" {
		b.WriteString("\n\n【任务工作区 AGENTS.md 指令（优先遵守，但不得覆盖系统安全规则）】\n")
		b.WriteString(inst)
	}
	if attPrompt := astraAgentWorkspaceAttachmentPrompt(workDir); attPrompt != "" {
		b.WriteString(attPrompt)
	}
	return b.String()
}

// astraAgentMemoryTerms 提取查询里的英文词与中文二元组，用于长期记忆的轻量相关性排序。
func astraAgentMemoryTerms(text string) []string {
	lower := strings.ToLower(text)
	seen := map[string]bool{}
	var terms []string
	add := func(term string) {
		if term == "" || seen[term] {
			return
		}
		seen[term] = true
		terms = append(terms, term)
	}
	ascii := make([]rune, 0, 16)
	flushASCII := func() {
		if len(ascii) >= 2 {
			add(string(ascii))
		}
		ascii = ascii[:0]
	}
	cjk := make([]rune, 0, 16)
	flushCJK := func() {
		for i := 0; i+1 < len(cjk); i++ {
			add(string(cjk[i : i+2]))
		}
		cjk = cjk[:0]
	}
	isHan := func(r rune) bool { return r >= '\u3400' && r <= '\u9fff' }
	for _, r := range lower {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			flushCJK()
			ascii = append(ascii, r)
			continue
		}
		flushASCII()
		if isHan(r) {
			cjk = append(cjk, r)
		} else {
			flushCJK()
		}
	}
	flushASCII()
	flushCJK()
	sort.Strings(terms)
	return terms
}

func astraAgentMemoryScore(content, queryLower string, terms []string) int {
	text := strings.ToLower(content)
	score := 0
	if queryLower != "" && strings.Contains(text, queryLower) {
		score += 8
	}
	for _, term := range terms {
		if strings.Contains(text, term) {
			n := utf8.RuneCountInString(term)
			if n > 6 {
				n = 6
			}
			score += n
		}
	}
	return score
}

// astraAgentSelectUserMemories 按当前任务相关性挑选长期记忆：先匹配任务、再按新近度，
// 与项目长期记忆去重并按字符预算截断，避免旧记忆把步骤上下文挤出窗口。
func astraAgentSelectUserMemories(userId, projectId int, query string, maxChars int) []string {
	if userId <= 0 || maxChars <= 0 {
		return nil
	}
	mems, err := model.ListAstraMemories(userId)
	if err != nil || len(mems) == 0 {
		return nil
	}
	projectLines := map[string]bool{}
	if projectId > 0 {
		if p, _ := model.GetAstraAgentProjectById(projectId); p != nil {
			for _, line := range strings.Split(p.Memory, "\n") {
				norm := astraAgentNormalizeMemoryLine(line)
				if norm != "" {
					projectLines[norm] = true
				}
			}
		}
	}
	queryLower := strings.TrimSpace(strings.ToLower(query))
	terms := astraAgentMemoryTerms(query)
	type scoredMemory struct {
		content string
		score   int
		id      int
		norm    string
	}
	scored := make([]scoredMemory, 0, len(mems))
	seen := map[string]bool{}
	for _, m := range mems {
		if m == nil {
			continue
		}
		c := astraTruncate(strings.TrimSpace(m.Content), 200)
		if c == "" {
			continue
		}
		norm := astraAgentNormalizeMemoryLine(c)
		if norm == "" || seen[norm] || projectLines[norm] {
			continue
		}
		seen[norm] = true
		scored = append(scored, scoredMemory{
			content: c,
			score:   astraAgentMemoryScore(c, queryLower, terms),
			id:      m.Id,
			norm:    norm,
		})
	}
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		return scored[i].id > scored[j].id
	})
	out := make([]string, 0, len(scored))
	total := 0
	for _, item := range scored {
		size := utf8.RuneCountInString(item.content)
		if total+size > maxChars {
			break
		}
		out = append(out, item.content)
		total += size
	}
	return out
}

func astraAgentNormalizeMemoryLine(line string) string {
	s := strings.TrimSpace(line)
	s = strings.TrimSpace(strings.TrimLeft(s, "-*•"))
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// astraAgentBuildStepMessages 从持久化步骤重建上下文，并借鉴 Codex compact：
// 最近步骤保留较完整工具结果，更早步骤折叠为摘要；按上下文预算分层压缩并保证最终不超过上限。
func astraAgentBuildStepMessages(task *model.AstraAgentTask, steps []astraAgentStep, systemPrompt string) []map[string]any {
	if task == nil {
		return []map[string]any{{"role": "system", "content": systemPrompt}}
	}
	var msgs []map[string]any
	for i, tier := range astraAgentContextTiers {
		msgs = astraAgentBuildStepMessagesTier(task, steps, systemPrompt, tier)
		if i == len(astraAgentContextTiers)-1 || astraAgentMessagesChars(msgs) <= astraAgentMaxContextChars {
			return astraAgentClampContextMessages(msgs, astraAgentMaxContextChars)
		}
	}
	return msgs
}

const (
	astraAgentContextImageWeight      = 1200
	astraAgentContextMessageOverhead  = 16
	astraAgentMaxImagesInContext      = 8
	astraAgentMaxImageContextBytes    = int64(24 << 20)
	astraAgentMaxContextArtifactNames = 30
)

type astraAgentContextTier struct {
	recentSteps         int
	thoughtChars        int
	inputChars          int
	outputChars         int
	finishChars         int
	oldThoughtChars     int
	oldInputChars       int
	oldOutputChars      int
	fullFollowups       int // 0 表示全部保留完整内容
	oldFollowupChars    int
	attachmentTextChars int // 0 表示不限制
	maxImages           int
	maxImageBytes       int64
}

var astraAgentContextTiers = []astraAgentContextTier{
	{recentSteps: 6, thoughtChars: 200, inputChars: 600, outputChars: 700, finishChars: 1200, oldThoughtChars: 80, oldInputChars: 0, oldOutputChars: 120, fullFollowups: 0, oldFollowupChars: 0, attachmentTextChars: 0, maxImages: 8, maxImageBytes: 24 << 20},
	{recentSteps: 4, thoughtChars: 120, inputChars: 400, outputChars: 420, finishChars: 800, oldThoughtChars: 50, oldInputChars: 80, oldOutputChars: 70, fullFollowups: 4, oldFollowupChars: 240, attachmentTextChars: 12000, maxImages: 6, maxImageBytes: 16 << 20},
	{recentSteps: 3, thoughtChars: 60, inputChars: 260, outputChars: 260, finishChars: 500, oldThoughtChars: 30, oldInputChars: 60, oldOutputChars: 50, fullFollowups: 2, oldFollowupChars: 140, attachmentTextChars: 6000, maxImages: 4, maxImageBytes: 12 << 20},
	{recentSteps: 2, thoughtChars: 30, inputChars: 150, outputChars: 150, finishChars: 300, oldThoughtChars: 20, oldInputChars: 40, oldOutputChars: 35, fullFollowups: 1, oldFollowupChars: 70, attachmentTextChars: 2500, maxImages: 2, maxImageBytes: 8 << 20},
	{recentSteps: 1, thoughtChars: 0, inputChars: 90, outputChars: 100, finishChars: 200, oldThoughtChars: 0, oldInputChars: 25, oldOutputChars: 25, fullFollowups: 1, oldFollowupChars: 35, attachmentTextChars: 800, maxImages: 1, maxImageBytes: 4 << 20},
}

// astraAgentTrimContextText 按上下文预算截断文本，较长时保留头尾，避免吞掉末尾错误信息与结论。
func astraAgentTrimContextText(s string, max int) string {
	if max <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	note := "…（上下文过长已截断）…"
	noteRunes := []rune(note)
	if max <= len(noteRunes)+4 {
		return string(r[:max])
	}
	keep := max - len(noteRunes)
	head := keep * 2 / 3
	tail := keep - head
	return string(r[:head]) + note + string(r[len(r)-tail:])
}

func astraAgentContentWeight(content any) int {
	switch v := content.(type) {
	case string:
		return utf8.RuneCountInString(v)
	case []any:
		total := 0
		for _, part := range v {
			pm, ok := part.(map[string]any)
			if !ok {
				if str, ok := part.(string); ok {
					total += utf8.RuneCountInString(str)
				}
				continue
			}
			if typ, _ := pm["type"].(string); typ == "image_url" {
				total += astraAgentContextImageWeight
				continue
			}
			if txt, ok := pm["text"].(string); ok {
				total += utf8.RuneCountInString(txt)
			}
		}
		return total
	default:
		if content == nil {
			return 0
		}
		b, _ := json.Marshal(content)
		return utf8.RuneCountInString(string(b))
	}
}

func astraAgentMessageWeight(msg map[string]any) int {
	return astraAgentContextMessageOverhead + astraAgentContentWeight(msg["content"])
}

// astraAgentMessagesChars 返回上下文权重：文本按字符计，图片按固定视觉开销计，不把 base64 当作上下文长度。
func astraAgentMessagesChars(msgs []map[string]any) int {
	total := 0
	for _, m := range msgs {
		total += astraAgentMessageWeight(m)
	}
	return total
}

func astraAgentTrimContextContent(content any, max int) any {
	if max < 0 {
		max = 0
	}
	switch v := content.(type) {
	case string:
		return astraAgentTrimContextText(v, max)
	case []any:
		imgWeight := 0
		for _, part := range v {
			if pm, ok := part.(map[string]any); ok {
				if typ, _ := pm["type"].(string); typ == "image_url" {
					imgWeight += astraAgentContextImageWeight
				}
			}
		}
		textBudget := max - imgWeight
		if textBudget < 0 {
			textBudget = 0
		}
		usedText := 0
		out := make([]any, 0, len(v))
		for _, part := range v {
			pm, ok := part.(map[string]any)
			if !ok {
				continue
			}
			if typ, _ := pm["type"].(string); typ == "image_url" {
				out = append(out, pm)
				continue
			}
			txt, _ := pm["text"].(string)
			if txt == "" {
				continue
			}
			remain := textBudget - usedText
			if remain <= 0 {
				continue
			}
			trimmed := astraAgentTrimContextText(txt, remain)
			usedText += utf8.RuneCountInString(trimmed)
			np := make(map[string]any, len(pm))
			for k, val := range pm {
				np[k] = val
			}
			np["text"] = trimmed
			out = append(out, np)
		}
		if len(out) == 0 {
			out = append(out, map[string]any{"type": "text", "text": ""})
		}
		return out
	default:
		if content == nil {
			return ""
		}
		b, _ := json.Marshal(content)
		return astraAgentTrimContextText(string(b), max)
	}
}

// astraAgentClampContextMessages 作为最后一道硬保险：逐条压缩非系统消息，确保上下文不超预算。
func astraAgentClampContextMessages(msgs []map[string]any, budget int) []map[string]any {
	if budget <= 0 || len(msgs) == 0 || astraAgentMessagesChars(msgs) <= budget {
		return msgs
	}
	for pass := 0; pass < 2; pass++ {
		over := astraAgentMessagesChars(msgs) - budget
		if over <= 0 {
			break
		}
		start, end := 1, len(msgs)-1
		if pass == 1 {
			start, end = len(msgs)-1, len(msgs)
		}
		if start < 1 {
			start = 1
		}
		if end > len(msgs) {
			end = len(msgs)
		}
		for i := start; i < end && over > 0; i++ {
			w := astraAgentMessageWeight(msgs[i])
			if w <= astraAgentContextMessageOverhead+40 {
				continue
			}
			contentTarget := w - over - astraAgentContextMessageOverhead
			if contentTarget < 80 {
				contentTarget = 80
			}
			newContent := astraAgentTrimContextContent(msgs[i]["content"], contentTarget)
			nw := astraAgentMessageWeight(map[string]any{"content": newContent})
			if nw < w {
				msgs[i]["content"] = newContent
				over -= w - nw
			}
		}
	}
	return msgs
}

type astraAgentContextAttachmentSet struct {
	byIndex      map[int][]astraAgentAttachment
	omitted      map[int][]string
	namesByIndex map[int][]string
}

func astraAgentPrepareContextAttachments(atts []astraAgentAttachment, active map[int]bool, latestFollowup int, tier astraAgentContextTier) astraAgentContextAttachmentSet {
	res := astraAgentContextAttachmentSet{
		byIndex:      map[int][]astraAgentAttachment{},
		omitted:      map[int][]string{},
		namesByIndex: map[int][]string{},
	}
	idxSet := map[int]bool{}
	for _, a := range atts {
		res.namesByIndex[a.FollowupIndex] = append(res.namesByIndex[a.FollowupIndex], a.Name)
		if active[a.FollowupIndex] {
			idxSet[a.FollowupIndex] = true
		}
	}
	indices := make([]int, 0, len(idxSet))
	for idx := range idxSet {
		indices = append(indices, idx)
	}
	priority := func(idx int) int {
		switch {
		case latestFollowup > 0 && idx == latestFollowup:
			return 0
		case idx == 0:
			return 1
		default:
			return 2 + latestFollowup - idx
		}
	}
	sort.Slice(indices, func(i, j int) bool {
		pi, pj := priority(indices[i]), priority(indices[j])
		if pi != pj {
			return pi < pj
		}
		return indices[i] > indices[j]
	})
	unlimitedText := tier.attachmentTextChars <= 0
	remainingText := tier.attachmentTextChars
	imgCount := 0
	var imgBytes int64
	for _, idx := range indices {
		for _, a := range atts {
			if a.FollowupIndex != idx {
				continue
			}
			switch a.Kind {
			case "image":
				if strings.TrimSpace(a.DataUrl) == "" {
					continue
				}
				if imgCount >= tier.maxImages || imgBytes+int64(len(a.DataUrl)) > tier.maxImageBytes {
					res.omitted[idx] = append(res.omitted[idx], a.Name)
					continue
				}
				res.byIndex[idx] = append(res.byIndex[idx], a)
				imgCount++
				imgBytes += int64(len(a.DataUrl))
			case "text":
				if strings.TrimSpace(a.Text) == "" {
					continue
				}
				if !unlimitedText && remainingText <= 0 {
					res.omitted[idx] = append(res.omitted[idx], a.Name)
					continue
				}
				cp := a
				if !unlimitedText {
					n := utf8.RuneCountInString(cp.Text)
					if n > remainingText {
						cp.Text = astraAgentTrimContextText(cp.Text, remainingText)
					}
					if n > remainingText {
						n = remainingText
					}
					remainingText -= n
				}
				res.byIndex[idx] = append(res.byIndex[idx], cp)
			}
		}
	}
	return res
}

func astraAgentAppendOmittedAttachmentNote(base string, omitted []string) string {
	if len(omitted) == 0 {
		return base
	}
	return base + "\n\n【因上下文长度限制未随本轮发送的附件：" + strings.Join(omitted, "、") + "】"
}

func astraAgentContextArtifactLine(task *model.AstraAgentTask) string {
	if task == nil || strings.TrimSpace(task.ArtifactsJson) == "" {
		return ""
	}
	var arts []astraAgentArtifact
	if err := json.Unmarshal([]byte(task.ArtifactsJson), &arts); err != nil || len(arts) == 0 {
		return ""
	}
	names := make([]string, 0, len(arts))
	for i, a := range arts {
		if i >= astraAgentMaxContextArtifactNames {
			break
		}
		if strings.TrimSpace(a.Name) != "" {
			names = append(names, a.Name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	line := "已生成文件：" + strings.Join(names, "、")
	if len(arts) > len(names) {
		line += fmt.Sprintf(" 等共 %d 个文件", len(arts))
	}
	return line
}

func astraAgentContextStepLine(s astraAgentStep, tier astraAgentContextTier) string {
	var b strings.Builder
	fmt.Fprintf(&b, "#%d %s", s.Index, s.Action)
	if t := astraAgentTrimContextText(s.Thought, tier.oldThoughtChars); t != "" {
		b.WriteString("：" + t)
	}
	if tier.oldInputChars > 0 {
		if in := astraAgentTrimContextText(s.Input, tier.oldInputChars); in != "" {
			b.WriteString("（输入：" + in + "）")
		}
	}
	if out := astraAgentTrimContextText(s.Output, tier.oldOutputChars); out != "" {
		b.WriteString(" → " + out)
	}
	return b.String()
}

func astraAgentBuildStepMessagesTier(task *model.AstraAgentTask, steps []astraAgentStep, systemPrompt string, tier astraAgentContextTier) []map[string]any {
	originalPrompt := task.Prompt
	followups := astraAgentFollowupPrompts(task.Prompt)
	if idx := strings.Index(originalPrompt, astraAgentFollowupMarker); idx > 0 {
		originalPrompt = strings.TrimRight(originalPrompt[:idx], " \n\t")
	}
	atts := astraAgentTaskAttachments(task)
	latestFollowup := len(followups)
	fullFollowups := len(followups)
	if tier.fullFollowups > 0 && fullFollowups > tier.fullFollowups {
		fullFollowups = tier.fullFollowups
	}
	firstFull := len(followups) - fullFollowups
	activeIdx := map[int]bool{0: true}
	for i := firstFull; i < len(followups); i++ {
		activeIdx[i+1] = true
	}
	ctxAtts := astraAgentPrepareContextAttachments(atts, activeIdx, latestFollowup, tier)
	initialText := fmt.Sprintf("今天是 %s。\n我的任务：%s", time.Now().Format("2006-01-02"), originalPrompt)
	initialText = astraAgentAppendOmittedAttachmentNote(initialText, ctxAtts.omitted[0])
	msgs := []map[string]any{
		{"role": "system", "content": systemPrompt},
		{"role": "user", "content": astraAgentBuildUserContent(initialText, ctxAtts.byIndex[0], 0)},
	}
	recentStart := len(steps) - tier.recentSteps
	if recentStart < 0 {
		recentStart = 0
	}
	stepImageLeft := astraAgentContextImageMaxCount
	stepImageBytesLeft := astraAgentContextImageMaxBytes
	if tier.maxImages > 0 && tier.maxImages < stepImageLeft {
		stepImageLeft = tier.maxImages
	}
	if tier.maxImageBytes > 0 && tier.maxImageBytes < stepImageBytesLeft {
		stepImageBytesLeft = tier.maxImageBytes
	}
	var compactParts []string
	if recentStart > 0 {
		summaries := make([]string, 0, recentStart)
		for _, s := range steps[:recentStart] {
			summaries = append(summaries, astraAgentContextStepLine(s, tier))
		}
		compactParts = append(compactParts, "较早步骤的精简记录（完整产物已保存，不要重复执行已完成步骤）：\n"+strings.Join(summaries, "\n"))
	}
	if artLine := astraAgentContextArtifactLine(task); artLine != "" {
		compactParts = append(compactParts, artLine)
	}
	if firstFull > 0 {
		older := make([]string, 0, firstFull)
		for i := 0; i < firstFull; i++ {
			txt := astraAgentTrimContextText(followups[i], tier.oldFollowupChars)
			if names := ctxAtts.namesByIndex[i+1]; len(names) > 0 {
				txt += "（原附件：" + strings.Join(names, "、") + "，已折叠）"
			}
			older = append(older, fmt.Sprintf("追加要求 %d：%s", i+1, txt))
		}
		compactParts = append(compactParts, "较早追加要求（已折叠，仅保留摘要）：\n"+strings.Join(older, "\n"))
	}
	if len(compactParts) > 0 {
		msgs = append(msgs, map[string]any{
			"role":    "user",
			"content": strings.Join(compactParts, "\n\n"),
		})
	}
	for _, s := range steps[recentStart:] {
		if s.Action == "finish" {
			msgs = append(msgs, map[string]any{
				"role":    "assistant",
				"content": "上一阶段完成答复：\n" + astraAgentTrimContextText(s.Output, tier.finishChars),
			})
			continue
		}
		tc, _ := json.Marshal(map[string]any{
			"thought": astraAgentTrimContextText(s.Thought, tier.thoughtChars),
			"action":  s.Action,
			"input":   astraAgentTrimContextText(s.Input, tier.inputChars),
		})
		msgs = append(msgs, map[string]any{"role": "assistant", "content": string(tc)})
		resultText := fmt.Sprintf("工具结果（第 %d 步 %s）：\n%s\n\n请继续下一步。支持原生工具时直接调用工具；否则只输出一个 JSON 对象。", s.Index, s.Action, astraAgentTrimContextText(s.Output, tier.outputChars))
		var resultContent any = resultText
		if len(s.Images) > 0 && stepImageLeft > 0 && stepImageBytesLeft > 0 {
			urls := astraAgentStepImageURLs(task, s.Images, stepImageLeft, stepImageBytesLeft)
			if len(urls) > 0 {
				parts := make([]any, 0, len(urls)+1)
				parts = append(parts, map[string]any{"type": "text", "text": resultText + "\n【本步骤附带图片，请结合图片实际画面继续分析或验收】"})
				for _, u := range urls {
					parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": u}})
					stepImageBytesLeft -= int64(len(u) * 3 / 4)
				}
				stepImageLeft -= len(urls)
				resultContent = parts
			}
		}
		msgs = append(msgs, map[string]any{
			"role":    "user",
			"content": resultContent,
		})
	}
	for i := firstFull; i < len(followups); i++ {
		followText := fmt.Sprintf("用户追加要求 %d（请基于当前工作区与已有文件继续完成，不要从头重做）：\n%s", i+1, followups[i])
		followText = astraAgentAppendOmittedAttachmentNote(followText, ctxAtts.omitted[i+1])
		msgs = append(msgs, map[string]any{
			"role":    "user",
			"content": astraAgentBuildUserContent(followText, ctxAtts.byIndex[i+1], i+1),
		})
	}
	return msgs
}
