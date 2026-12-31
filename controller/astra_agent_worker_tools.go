package controller

import (
	"strings"

	"github.com/badhope/astra/model"
)

type astraAgentNativeToolCall struct {
	Id        string
	Name      string
	Arguments string
}

type astraAgentUsage struct {
	PromptTokens     int
	CompletionTokens int
	CachedTokens     int
}

type astraAgentModelResponse struct {
	Content   string
	Reasoning string
	ToolCalls []astraAgentNativeToolCall
	Usage     astraAgentUsage
}

func astraAgentAnyText(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []any:
		var b strings.Builder
		for _, item := range t {
			switch p := item.(type) {
			case string:
				b.WriteString(p)
			case map[string]any:
				if text, ok := p["text"].(string); ok {
					b.WriteString(text)
				}
			}
		}
		return b.String()
	default:
		return ""
	}
}

const (
	astraAgentModePlan    = "plan"
	astraAgentModeEdit    = "edit"
	astraAgentModeBuild   = "build"
	astraAgentModeGuarded = "guarded"
	astraAgentModeYolo    = "yolo"
)

type astraAgentToolSpec struct {
	Name        string
	Description string
	Permission  string // read / write / exec / finish
	Parameters  map[string]any
}

// astraAgentToolRegistry 是 Agent 工具定义的单一来源（借鉴 Codex tools registry）。
// 工具 Schema、权限判断和系统提示都从这里派生，避免两处定义漂移。
var astraAgentToolRegistry = []astraAgentToolSpec{
	{
		Name:        "web_search",
		Description: "搜索互联网并返回标题、链接和摘要。关键词要具体。",
		Permission:  "read",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{"type": "string", "description": "搜索关键词"},
			},
			"required": []string{"query"},
		},
	},
	{
		Name:        "fetch_url",
		Description: "抓取一个公开 http(s) 网页并返回正文文本，仅允许公网 80/443，禁止内网地址。",
		Permission:  "read",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"url": map[string]any{"type": "string", "description": "完整 http(s) 网址"},
			},
			"required": []string{"url"},
		},
	},
	{
		Name:        "browser_open",
		Description: "用受控真实 Chromium 打开公网网页（仅 http/https，禁止内网/本机地址），返回页面标题、可见文本和带数字 ref 编号的可交互元素快照。适合需要点击、登录、表单、动态渲染的网页；一般信息检索优先用 web_search/fetch_url。可用 session 区分多个标签页（默认 default）。",
		Permission:  "read",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"url":     map[string]any{"type": "string", "description": "完整 http(s) 网址"},
				"session": map[string]any{"type": "string", "description": "可选，会话名称 1-24 个字母数字/下划线/连字符，默认 default"},
			},
			"required": []string{"url"},
		},
	},
	{
		Name:        "browser_snapshot",
		Description: "重新读取当前浏览器页面的可见文本与带 ref 编号的可交互元素快照（编号每次快照刷新）。",
		Permission:  "read",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"session": map[string]any{"type": "string", "description": "可选，会话名称，默认 default"},
			},
		},
	},
	{
		Name:        "browser_click",
		Description: "点击当前页面快照中 ref 编号对应的元素，等待加载后返回新快照。ref 必须来自最近一次 browser_open/browser_snapshot/操作返回的快照。",
		Permission:  "exec",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"ref":     map[string]any{"type": "string", "description": "快照里的数字编号，例如 3"},
				"session": map[string]any{"type": "string", "description": "可选，会话名称，默认 default"},
			},
			"required": []string{"ref"},
		},
	},
	{
		Name:        "browser_fill",
		Description: "向当前页面快照中 ref 编号对应的输入框/文本域填写文本；submit=true 时按回车提交，随后返回新快照。",
		Permission:  "exec",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"ref":     map[string]any{"type": "string", "description": "输入框在快照里的数字编号"},
				"text":    map[string]any{"type": "string", "description": "要填写的文本"},
				"submit":  map[string]any{"type": "boolean", "description": "填完后是否按回车提交，默认 false"},
				"session": map[string]any{"type": "string", "description": "可选，会话名称，默认 default"},
			},
			"required": []string{"ref", "text"},
		},
	},
	{
		Name:        "browser_scroll",
		Description: "滚动当前浏览器页面并返回新快照，direction 可选 down/up/top/bottom，pages 为滚动屏数 1-3。",
		Permission:  "read",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"direction": map[string]any{"type": "string", "enum": []string{"down", "up", "top", "bottom"}, "description": "滚动方向，默认 down"},
				"pages":     map[string]any{"type": "integer", "description": "滚动屏数 1-3，默认 1"},
				"session":   map[string]any{"type": "string", "description": "可选，会话名称，默认 default"},
			},
		},
	},
	{
		Name:        "browser_screenshot",
		Description: "截取当前浏览器页面为 PNG 并保存为可下载任务产物，返回产物名。",
		Permission:  "read",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"full_page": map[string]any{"type": "boolean", "description": "是否整页截图，默认 false（仅视口）"},
				"session":   map[string]any{"type": "string", "description": "可选，会话名称，默认 default"},
			},
		},
	},
	{
		Name:        "browser_close",
		Description: "关闭当前任务的浏览器会话，释放浏览器资源；任务结束系统也会自动关闭。",
		Permission:  "exec",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"session": map[string]any{"type": "string", "description": "可选，会话名称，默认 default"},
			},
		},
	},
	{
		Name:        "load_skill",
		Description: "读取指定技能的正文（SKILL.md）与参考文件清单。系统提示会列出可用技能名称；需要按某技能流程执行时先调用它，再按需用 read_skill_file 读取参考文件。",
		Permission:  "read",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name": map[string]any{"type": "string", "description": "技能名称"},
			},
			"required": []string{"name"},
		},
	},
	{
		Name:        "read_skill_file",
		Description: "读取技能包里的单个参考文件（文档、模板或代码片段），避免一次加载全部资料。先调用 load_skill 查看参考文件清单，再用这里的 name + path 按需读取。",
		Permission:  "read",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name": map[string]any{"type": "string", "description": "技能名称"},
				"path": map[string]any{"type": "string", "description": "技能包内的参考文件路径，例如 references/style.md"},
			},
			"required": []string{"name", "path"},
		},
	},
	{
		Name:        "list_files",
		Description: "列出当前任务工作区的文件与目录树（默认深度 2、最多 120 项）。修改已有代码前先用它了解目录结构；跳过隐藏文件和临时 main.py。",
		Permission:  "read",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":  map[string]any{"type": "string", "description": "工作区内的相对目录，默认根目录"},
				"depth": map[string]any{"type": "integer", "description": "递归深度 1-4，默认 2"},
				"limit": map[string]any{"type": "integer", "description": "最多返回条目数 1-300，默认 120"},
			},
		},
	},
	{
		Name:        "read_file",
		Description: "读取当前任务工作区里的文本文件并返回带行号的内容。修改文件前先读取确认原文；大文件用 start_line/max_lines 分段读取。",
		Permission:  "read",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":       map[string]any{"type": "string", "description": "工作区内的相对文件路径"},
				"start_line": map[string]any{"type": "integer", "description": "起始行号（从 1 开始），默认 1"},
				"max_lines":  map[string]any{"type": "integer", "description": "最多读取行数 1-300，默认 120"},
			},
			"required": []string{"path"},
		},
	},
	{
		Name:        "search_files",
		Description: "在当前任务工作区里按正则表达式搜索文本文件，返回 相对路径:行号: 内容。可用 path 限定目录、glob 限定文件名（如 *.py）、case_sensitive 控制大小写。",
		Permission:  "read",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query":          map[string]any{"type": "string", "description": "正则表达式或要查找的文本"},
				"path":           map[string]any{"type": "string", "description": "可选，限定搜索的工作区相对目录"},
				"glob":           map[string]any{"type": "string", "description": "可选，文件名通配符，例如 *.go 或 src/*.py"},
				"case_sensitive": map[string]any{"type": "boolean", "description": "是否区分大小写，默认 true"},
				"max_matches":    map[string]any{"type": "integer", "description": "最多返回匹配数 1-80，默认 40"},
			},
			"required": []string{"query"},
		},
	},
	{
		Name:        "repo_map",
		Description: "生成当前任务工作区的仓库地图：列出源码/配置文件并提取关键符号（Go/Python/JS/TS/Rust/Ruby 等函数、类、类型及行号）。大仓库先调用它了解结构，再 read_file/search_files 精确阅读。",
		Permission:  "read",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":        map[string]any{"type": "string", "description": "工作区内的相对目录，默认根目录"},
				"max_files":   map[string]any{"type": "integer", "description": "最多扫描文件数 1-1000，默认 300"},
				"max_symbols": map[string]any{"type": "integer", "description": "最多返回符号数 1-500，默认 120"},
			},
		},
	},
	{
		Name:        "find_symbol",
		Description: "按名称跨文件查找符号定义（Go/Python/JS/TS/Rust/Ruby 等函数、类、类型、方法），返回 path:line: 符号；支持 path、kind、exact、case_sensitive 与 max_results。先用它定位定义，再配合 read_file / find_references 精确阅读。",
		Permission:  "read",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query":          map[string]any{"type": "string", "description": "符号名或名称片段，例如 AgentTask 或 handle"},
				"path":           map[string]any{"type": "string", "description": "可选，限定搜索的工作区相对目录"},
				"kind":           map[string]any{"type": "string", "description": "可选，限定符号类型，例如 func / class / type / def / fn"},
				"exact":          map[string]any{"type": "boolean", "description": "是否精确匹配符号名，默认 false（子串匹配）"},
				"case_sensitive": map[string]any{"type": "boolean", "description": "是否区分大小写，默认 false"},
				"max_results":    map[string]any{"type": "integer", "description": "最多返回结果数 1-200，默认 80"},
			},
			"required": []string{"query"},
		},
	},
	{
		Name:        "find_references",
		Description: "按标识符查找工作区内的引用位置（按完整单词边界匹配，避免 find 命中 finder），返回 path:line: 代码片段；支持 path、glob、case_sensitive 与 max_results。",
		Permission:  "read",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query":          map[string]any{"type": "string", "description": "要查找引用的标识符，例如 AstraAgentTask"},
				"path":           map[string]any{"type": "string", "description": "可选，限定搜索的工作区相对目录"},
				"glob":           map[string]any{"type": "string", "description": "可选，文件名通配符，例如 *.go 或 src/*.ts"},
				"case_sensitive": map[string]any{"type": "boolean", "description": "是否区分大小写，默认 true"},
				"max_results":    map[string]any{"type": "integer", "description": "最多返回条数 1-300，默认 100"},
			},
			"required": []string{"query"},
		},
	},
	{
		Name:        "remember_project",
		Description: "把跨任务可复用的项目知识追加到当前项目长期记忆（例如测试命令、代码约定、架构要点、踩过的坑）。只记录稳定结论，不记录临时状态或密钥；单条最多 500 字，重复内容自动去重。",
		Permission:  "meta",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"note":     map[string]any{"type": "string", "description": "要记住的项目知识，简洁明确，最多 500 字"},
				"category": map[string]any{"type": "string", "description": "分类：convention / architecture / command / gotcha / decision / note"},
			},
			"required": []string{"note"},
		},
	},
	{
		Name:        "blackboard_write",
		Description: "写入任务级共享黑板（key 幂等覆盖，单条最多 4000 字）。记录关键结论、已改文件清单、接口约定或待办，供主 Agent 后续步骤与并行子 Agent 读取；适合多 Agent 协作避免信息割裂。",
		Permission:  "meta",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"key":     map[string]any{"type": "string", "description": "条目键，如 plan / files / api-contract"},
				"content": map[string]any{"type": "string", "description": "条目内容，简洁可执行"},
				"author":  map[string]any{"type": "string", "description": "可选作者标识，如 researcher / coder"},
			},
			"required": []string{"key", "content"},
		},
	},
	{
		Name:        "blackboard_read",
		Description: "读取任务级共享黑板。不传 key 时列出全部条目（按更新时间倒序），传 key 时精确读取该条。开始子任务或需要其他 Agent 结论时先读黑板。",
		Permission:  "meta",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"key": map[string]any{"type": "string", "description": "可选，精确读取某个条目"},
			},
		},
	},
	{
		Name:        "diagnostics",
		Description: "对当前工作区做静态诊断：Go 语法解析、JSON 校验、Python ast 语法检查、Shell bash -n、JS 在 node 可用时 node --check。修改代码后、finish 前调用它确认没有语法/JSON 错误。",
		Permission:  "read",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":      map[string]any{"type": "string", "description": "工作区内的相对目录，默认整个工作区"},
				"max_files": map[string]any{"type": "integer", "description": "最多扫描文件数 1-1000，默认 200"},
			},
		},
	},
	{
		Name:        "read_pdf",
		Description: "在工作区读取 PDF 文件文本（对标 read-pdf）：在无网络沙箱中用 pypdf 提取文本层，支持 start_page/end_page 分段与 max_chars 限制。扫描版 PDF 没有文本层时会提示。",
		Permission:  "read",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":       map[string]any{"type": "string", "description": "工作区内的 PDF 相对路径，例如 docs/report.pdf"},
				"start_page": map[string]any{"type": "integer", "description": "起始页 1 开始，默认 1"},
				"end_page":   map[string]any{"type": "integer", "description": "结束页（含），默认读完"},
				"max_chars":  map[string]any{"type": "integer", "description": "最多返回字符数 500-20000，默认 8000"},
			},
			"required": []string{"path"},
		},
	},
	{
		Name:        "read_image",
		Description: "读取一张图片并交给视觉模型真正“看见”画面：支持工作区内的 png/jpg/jpeg/webp/gif，或任务产物名（例如 browser_screenshot 保存的 browser-default-3.png）。读取后会返回文字说明，并在下一步上下文中附带图片，让你能检查截图布局、文案、颜色或商品图细节并继续迭代。",
		Permission:  "read",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name": map[string]any{"type": "string", "description": "工作区图片相对路径（如 assets/shot.png）或任务产物名（如 browser-default-3.png）"},
			},
			"required": []string{"name"},
		},
	},
	{
		Name:        "run_python",
		Description: "在隔离沙箱中运行 Python 3 代码（无网络、不能读宿主文件、只能读写当前任务工作区，单步 45 秒超时）。工作区跨步骤保留；可用 numpy/scipy/pandas/matplotlib/openpyxl/python-docx/python-pptx/Pillow/scikit-learn/seaborn/statsmodels。",
		Permission:  "exec",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"code": map[string]any{"type": "string", "description": "完整可运行的 Python 3 代码"},
			},
			"required": []string{"code"},
		},
	},
	{
		Name:        "run_command",
		Description: "在隔离沙箱中运行 Shell 命令（相当于 Codex shell 工具）：当前目录就是任务工作区，无网络、不能读宿主文件、只能读写工作区。默认 45 秒超时，可用 timeout_sec 延长到最多 180 秒；也可设 background=true 后台运行（最长 15 分钟），立刻返回 bg_id，之后用 task_output 轮询输出、task_stop 停止。可运行 ls/grep/find/cat/git/python3/pytest 等命令做文件检查、测试与脚本执行；每次命令是独立 Shell，不会保留 cd 或环境变量，跨步骤状态请写入文件。",
		Permission:  "exec",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"command":     map[string]any{"type": "string", "description": "要执行的完整 Shell 命令"},
				"timeout_sec": map[string]any{"type": "integer", "description": "可选，前台执行超时秒数 1-180，默认 45"},
				"background":  map[string]any{"type": "boolean", "description": "可选，true 时后台运行并立刻返回 bg_id，最长 15 分钟"},
			},
			"required": []string{"command"},
		},
	},
	{
		Name:        "run_tests",
		Description: "自动识别并运行项目测试：支持 go（go test -count=1 ./...）、npm（package.json 的 test 脚本）、pytest、unittest。在沙箱中执行，最长 180 秒；改动代码后优先用它做整仓验证，失败会返回完整输出。",
		Permission:  "exec",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"framework": map[string]any{"type": "string", "description": "可选 auto / go / npm / pytest / unittest，默认 auto 自动识别"},
				"target":    map[string]any{"type": "string", "description": "可选测试目标，如 go 的 ./controller 或 ./...，pytest/unittest 的相对目录"},
			},
		},
	},
	{
		Name:        "task_output",
		Description: "查看 run_command(background=true) 后台任务的运行状态与输出（日志尾部）。用 bg_id 指定任务；可多次调用轮询，任务结束后会把工作区新增/更新文件保存为产物。",
		Permission:  "read",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"bg_id":     map[string]any{"type": "string", "description": "run_command 后台返回的 bg_id，例如 12-1"},
				"max_chars": map[string]any{"type": "integer", "description": "最多返回的日志字符数 500-16000，默认 6000"},
			},
			"required": []string{"bg_id"},
		},
	},
	{
		Name:        "task_stop",
		Description: "停止由 run_command(background=true) 启动的后台任务。",
		Permission:  "exec",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"bg_id": map[string]any{"type": "string", "description": "要停止的后台任务 bg_id"},
			},
			"required": []string{"bg_id"},
		},
	},
	{
		Name:        "write_file",
		Description: "把文本内容保存为可下载产物，同时写入当前任务工作区，下一步 Python 可直接读取。适合生成报告、文档、代码等。",
		Permission:  "write",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name":    map[string]any{"type": "string", "description": "文件名，例如 report.md"},
				"content": map[string]any{"type": "string", "description": "完整文件内容"},
			},
			"required": []string{"name", "content"},
		},
	},
	{
		Name:        "apply_patch",
		Description: "使用 Codex 风格的 apply_patch 补丁一次性新增/更新/删除/移动任务工作区内的文本文件。补丁必须使用 *** Begin Patch / *** End Patch 包裹，文件段落支持 *** Add File:、*** Update File:（可选 *** Move to:）、*** Delete File:；更新块以 @@ 开头，行前缀用空格表示上下文、- 表示删除、+ 表示新增。任一文件失败会整体回滚。修改后的文件会自动保存为可下载产物。",
		Permission:  "write",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"patch": map[string]any{"type": "string", "description": "完整补丁文本（*** Begin Patch ... *** End Patch）"},
			},
			"required": []string{"patch"},
		},
	},
	{
		Name:        "update_plan",
		Description: "更新当前任务的执行计划清单（checklist）。任务有 3 个以上步骤或需要多阶段处理时，先列出计划，并在每完成一步后更新状态。仅更新计划，不会执行其他操作。",
		Permission:  "meta",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"explanation": map[string]any{"type": "string", "description": "可选的简短说明，例如为什么调整计划"},
				"plan": map[string]any{
					"type":        "array",
					"description": "按顺序排列的计划步骤",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"step":   map[string]any{"type": "string", "description": "步骤说明"},
							"status": map[string]any{"type": "string", "enum": []string{"pending", "in_progress", "completed"}, "description": "步骤状态"},
						},
						"required": []string{"step", "status"},
					},
				},
			},
			"required": []string{"plan"},
		},
	},
	{
		Name:        "spawn_subagent",
		Description: "派一个子 Agent 处理独立子任务（最多 12 步，默认 6）。role=researcher（只读研究）、reviewer（只读审查）、coder（写代码/文件）、tester（编写并运行测试）、general（默认，按 mode 决定）。写类角色在隔离工作区副本中工作，完成后自动合并回主工作区并检测冲突；每任务最多 4 个并发、总量 8 个。可用 context 传必要背景；可在同一次回复里并行发出多个 spawn_subagent。设置 background=true 后异步后台执行并立即返回 subtask_id，之后用 subagent_wait 等待结果、subagent_output 查看、subagent_stop 停止；后台子 Agent 结束前 finish 会被阻止。需要多角色协作与结果汇总时优先用 run_workflow。",
		Permission:  "exec",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"task":       map[string]any{"type": "string", "description": "交给子 Agent 的具体子任务"},
				"role":       map[string]any{"type": "string", "enum": []string{"general", "researcher", "reviewer", "coder", "tester"}, "description": "子 Agent 角色：researcher/reviewer 只读，coder/tester 可写，general 按 mode 决定；默认 general"},
				"context":    map[string]any{"type": "string", "description": "可选，主 Agent 提供的必要背景信息（最多约 4000 字）"},
				"max_steps":  map[string]any{"type": "integer", "description": "最多步数，1-12，默认 6"},
				"mode":       map[string]any{"type": "string", "description": "read（只读）或 write（可写，受主任务权限模式约束），默认 read；指定 role 时由角色决定"},
				"background": map[string]any{"type": "boolean", "description": "可选，true 表示后台异步执行并立即返回 subtask_id；默认 false 同步等待并返回结果"},
			},
			"required": []string{"task"},
		},
	},
	{
		Name:        "subagent_output",
		Description: "查看子 Agent 的状态与结果。传 {\"subtask_id\":ID} 返回该子任务完整状态/结果/合并文件；不传则列出当前任务全部子任务摘要（含后台、工作流标记）。",
		Permission:  "read",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"subtask_id": map[string]any{"type": "integer", "description": "可选，子任务 ID；省略则列出全部子任务摘要"},
				"max_chars":  map[string]any{"type": "integer", "description": "可选，结果最大字符数，默认 6000"},
			},
		},
	},
	{
		Name:        "subagent_wait",
		Description: "等待后台子 Agent 完成并返回结果。传 {\"subtask_id\":ID,\"timeout_sec\":120} 等待指定子任务；不传 subtask_id 则等待当前任务全部后台子 Agent 结束（timeout_sec 默认 120，最大 300）。超时会返回仍在运行的任务状态，可再次调用等待。",
		Permission:  "read",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"subtask_id":  map[string]any{"type": "integer", "description": "可选，指定等待的后台子任务 ID；省略等待全部后台子 Agent"},
				"timeout_sec": map[string]any{"type": "integer", "description": "最长等待秒数，默认 120，最大 300"},
			},
		},
	},
	{
		Name:        "subagent_stop",
		Description: "停止一个仍在运行的后台子 Agent（subtask_id 必填）。同步子 Agent 无法中途停止；停止后其部分结果和错误会保留在子任务记录中。",
		Permission:  "meta",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"subtask_id": map[string]any{"type": "integer", "description": "要停止的后台子任务 ID"},
			},
			"required": []string{"subtask_id"},
		},
	},
	{
		Name:        "run_workflow",
		Description: "运行多 Agent 工作流并自动汇总各步骤结果：可由 template 选择内置模板：research_report（researcher 调研 → reviewer 核查）、implement_test（coder 实现 → reviewer 审查 + tester 测试并发）、dual_review（正确性/安全审查 + 可维护性/测试审查并发）；也可传 steps 自定义最多 6 步的 DAG 工作流，每步 {id, role, task, context?, depends_on?}，无依赖步骤并发执行，下游自动注入上游结果。子任务会显示在前端并受每任务总量 8 个限制。",
		Permission:  "exec",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"template":  map[string]any{"type": "string", "enum": []string{"research_report", "implement_test", "dual_review", "custom"}, "description": "内置工作流模板；使用 steps 自定义时可不填"},
				"task":      map[string]any{"type": "string", "description": "使用内置模板时的总任务描述/目标"},
				"context":   map[string]any{"type": "string", "description": "可选，整体背景上下文，会传给所有步骤"},
				"max_steps": map[string]any{"type": "integer", "description": "可选，每个子 Agent 的最大步数，1-12，默认 6"},
				"steps": map[string]any{
					"type":        "array",
					"description": "自定义工作流步骤（最多 6 个）；提供 steps 时忽略 template/task",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"id":         map[string]any{"type": "string", "description": "步骤唯一 id，例如 research"},
							"role":       map[string]any{"type": "string", "enum": []string{"general", "researcher", "reviewer", "coder", "tester"}, "description": "子 Agent 角色"},
							"task":       map[string]any{"type": "string", "description": "该步骤的子任务说明"},
							"context":    map[string]any{"type": "string", "description": "可选，该步骤额外背景"},
							"depends_on": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "依赖的上游步骤 id 列表，可省略"},
							"max_steps":  map[string]any{"type": "integer", "description": "可选，该步骤子 Agent 最大步数"},
						},
						"required": []string{"id", "role", "task"},
					},
				},
			},
		},
	},
	{
		Name:        "search_knowledge",
		Description: "在工作区文档/代码知识库中做词法检索（Markdown、文本、配置与源码），返回最相关片段及 文件:路径/行号。适合回答“项目里关于 X 的说明/约定/配置在哪里”。",
		Permission:  "read",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query":       map[string]any{"type": "string", "description": "关键词或问题"},
				"path":        map[string]any{"type": "string", "description": "可选，限定工作区内的子目录"},
				"max_results": map[string]any{"type": "integer", "description": "最多返回片段数 1-20，默认 5"},
			},
			"required": []string{"query"},
		},
	},
	{
		Name:        "plugin_list",
		Description: "列出工作区 .astra/plugins/ 下定义的外部工具插件（JSON 清单：name/description/command/args/timeout_sec）。",
		Permission:  "read",
		Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
	},
	{
		Name:        "plugin_call",
		Description: "调用工作区 .astra/plugins/ 下的外部工具插件：参数 JSON 通过 stdin 和 ASTRA_PLUGIN_ARGS 传入，stdout 作为结果返回；超时 1-120 秒。",
		Permission:  "exec",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name":      map[string]any{"type": "string", "description": "插件名（对应 .astra/plugins/<name>.json）"},
				"arguments": map[string]any{"type": "object", "description": "传给插件的 JSON 参数"},
			},
			"required": []string{"name"},
		},
	},
	{
		Name:        "lsp",
		Description: "调用工作区 .astra/lsp.json 配置的语言服务器（stdio LSP）：action=diagnostics 获取类型/语法诊断，或 hover/definition/references 查询符号（需提供 file 或 language，line/character 从 1 开始）。",
		Permission:  "read",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"action":     map[string]any{"type": "string", "enum": []string{"diagnostics", "hover", "definition", "references"}, "description": "操作，默认 diagnostics"},
				"language":   map[string]any{"type": "string", "description": "语言键（如 go/python/typescript/rust），缺省按文件扩展名推断"},
				"file":       map[string]any{"type": "string", "description": "工作区相对文件路径"},
				"line":       map[string]any{"type": "integer", "description": "行号（从 1 开始）"},
				"character":  map[string]any{"type": "integer", "description": "列号（从 1 开始）"},
				"timeout_ms": map[string]any{"type": "integer", "description": "超时毫秒，默认 4000，最大 15000"},
			},
		},
	},
	{
		Name:        "ask_user_question",
		Description: "当你缺少关键信息、需要在多个方案中做选择、或执行前不确定用户意图时，暂停任务向用户提出一个关键问题并等待回答。不要用它询问你能自行查证或无关紧要的细节；一次只问一个问题，可附 2-6 个简短选项。任务会暂停，用户回答后自动继续下一步。",
		Permission:  "meta",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"question": map[string]any{"type": "string", "description": "要问用户的问题，尽量简洁明确"},
				"options": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "可选，2-6 个简短的候选项，用户也可以自由输入",
				},
			},
			"required": []string{"question"},
		},
	},
	{
		Name:        "verify_goal",
		Description: "Goal 目标模式下提交验收结果。必须先实际执行验证（测试/构建/命令/文件或页面检查），逐项给出 criterion、passed 和 evidence；任一项未通过时 passed 必须为 false。只有本工具返回通过后才能调用 finish。",
		Permission:  "finish",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"passed":  map[string]any{"type": "boolean", "description": "是否全部验收项通过；任一项未通过时必须为 false"},
				"summary": map[string]any{"type": "string", "description": "验收总结，说明运行了什么验证以及结果"},
				"checks": map[string]any{
					"type": "array",
					"items": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"criterion": map[string]any{"type": "string", "description": "验收标准/检查项"},
							"passed":    map[string]any{"type": "boolean", "description": "该项是否通过"},
							"evidence":  map[string]any{"type": "string", "description": "实际验证证据（命令输出、文件路径、页面观察结果），不能为空"},
						},
						"required": []string{"criterion", "passed", "evidence"},
					},
				},
			},
			"required": []string{"passed", "summary", "checks"},
		},
	},
	{
		Name:        "finish",
		Description: "任务完成时调用，给用户的最终答复（Markdown，可说明生成了哪些文件）。",
		Permission:  "finish",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"answer": map[string]any{"type": "string", "description": "给用户的最终答复（Markdown）"},
			},
			"required": []string{"answer"},
		},
	},
}

func astraAgentToolSpecByName(name string) (astraAgentToolSpec, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, spec := range astraAgentToolRegistry {
		if spec.Name == name {
			return spec, true
		}
	}
	return astraAgentDynamicToolSpecByName(name)
}

// astraAgentNormalizePermissionMode 参考 ZCode 权限模式：
// plan 只读分析；edit 可写文件但不能执行代码；build 完整执行（沙箱内自动）；
// guarded 写文件/代码执行逐次审批；yolo 自动批准所有工具（等同 build 的放行，但显式标记）。
// 空值默认 build，兼容旧任务和历史客户端。
func astraAgentNormalizePermissionMode(mode string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", astraAgentModeBuild:
		return astraAgentModeBuild, true
	case astraAgentModePlan:
		return astraAgentModePlan, true
	case astraAgentModeEdit:
		return astraAgentModeEdit, true
	case astraAgentModeGuarded:
		return astraAgentModeGuarded, true
	case astraAgentModeYolo:
		return astraAgentModeYolo, true
	default:
		return "", false
	}
}

func astraAgentTaskPermissionMode(task *model.AstraAgentTask) string {
	if task == nil {
		return astraAgentModeBuild
	}
	if mode, ok := astraAgentNormalizePermissionMode(task.PermissionMode); ok {
		return mode
	}
	return astraAgentModeBuild
}

func astraAgentGoalInvalidatesVerification(action string) bool {
	switch action {
	case "write_file", "apply_patch", "run_python", "run_command", "browser_click", "browser_fill", "run_workflow", "spawn_subagent":
		return true
	}
	return false
}

func astraAgentModeAllowsTool(mode, tool string) bool {
	mode, _ = astraAgentNormalizePermissionMode(mode)
	spec, ok := astraAgentToolSpecByName(tool)
	if !ok {
		return false
	}
	if spec.Permission == "meta" {
		return true
	}
	switch mode {
	case astraAgentModePlan:
		return spec.Permission == "read" || spec.Permission == "finish"
	case astraAgentModeEdit:
		return spec.Permission == "read" || spec.Permission == "write" || spec.Permission == "finish"
	default:
		return true
	}
}

// astraAgentModeRequiresApproval 在 guarded 模式下，写文件与代码/外部执行需逐次人工批准。
func astraAgentModeRequiresApproval(mode, tool string) bool {
	mode, _ = astraAgentNormalizePermissionMode(mode)
	if mode != astraAgentModeGuarded {
		return false
	}
	spec, ok := astraAgentToolSpecByName(tool)
	if !ok {
		return false
	}
	return spec.Permission == "write" || spec.Permission == "exec"
}

func astraAgentModeAllowedToolNames(mode string) []string {
	mode, _ = astraAgentNormalizePermissionMode(mode)
	all := astraAgentAllToolSpecs()
	names := make([]string, 0, len(all))
	for _, spec := range all {
		if astraAgentModeAllowsTool(mode, spec.Name) {
			names = append(names, spec.Name)
		}
	}
	return names
}

func astraAgentToolDefinitionsForMode(mode string) []map[string]any {
	mode, _ = astraAgentNormalizePermissionMode(mode)
	all := astraAgentAllToolSpecs()
	defs := make([]map[string]any, 0, len(all))
	for _, spec := range all {
		if !astraAgentModeAllowsTool(mode, spec.Name) {
			continue
		}
		defs = append(defs, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        spec.Name,
				"description": spec.Description,
				"parameters":  spec.Parameters,
			},
		})
	}
	return defs
}

// astraAgentToolDefinitions 返回 build 模式的全量工具 Schema（保留给旧调用与测试）。
func astraAgentToolDefinitions() []map[string]any {
	return astraAgentToolDefinitionsForMode(astraAgentModeBuild)
}
