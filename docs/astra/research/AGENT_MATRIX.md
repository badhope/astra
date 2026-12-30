# Agent 能力覆盖矩阵（Wave 2 验收，2026-12-30）

| 能力 | 参考项目 | Astra 实现（主文件） | 状态 |
| --- | --- | --- | --- |
| 多端客户端（Web/TUI/VSCode/CLI） | OpenCode、Cline | `controller/astra_agent*.go`、`cmd/astra-agent/tui.go`、`vscode-extension/` | ✅ |
| 单一后台任务队列/worker/多端共享状态 | OpenCode、OpenHands | `controller/astra_agent_worker.go`、`astra_agent_tasks` 表、`cmd/astra-agent-autoscaler` | ✅ |
| 权限模式/审批（Plan/Build/Edit/Guarded/Yolo + Remember） | Codex CLI、Cline、Cline | `astra_agent_worker.go:2199+`、`astra_agent_approval.go`、`granted_tools_json` | ✅ |
| 沙箱/容器隔离 | Codex CLI、OpenHands、DeepSeek Harness | `astra_agent_container_sandbox.go`、systemd+bwrap+egress-proxy | ✅ |
| AGENTS.md 项目约定 | Codex CLI | `astra_agent_projects.go`、`astra_agent_workspace.go`、`astra_agent_module12_test.go` | ✅ |
| MCP 服务器管理/OAuth/工具扩展 | Goose、Codex CLI | `astra_agent_mcp.go`、`astra_agent_mcp_oauth_http.go`、协议 2025-03-26 | ✅ |
| 子 Agent/任务分解/工作流（recipes） | OpenHands、Goose、DeepSeek Harness | `astra_agent_orchestration.go`、`astra_agent_subagents.go`、`astra_agent_ext.go` workflow 模板 | ✅ |
| 轨迹/事件流/回放 | OpenHands、DeepSeek Harness | `astra_agent_trace_events`、`astra_agent_blackboard.go`、`astra_agent_checkpoints.go` | ✅ |
| 检查点/断点续跑 | OpenHands、Cline | `astra_agent_checkpoints.go`、worker resume | ✅ |
| 仓库地图 repo map | Aider | `astra_agent_repo_map.go` + 单测 | ✅ |
| diff 应用/审查 | Aider、Codex CLI | `apply_patch` 工具、`astra_agent_artifacts_diff_test.go`、`astra_agent_p10_review.go` | ✅ |
| 插件体系/插件市场/skills | OpenCode、DeepSeek Harness | `pluginkit/`、`astra_agent_marketplace.go`、`astra_agent_ext.go` | ✅ |
| 浏览器/诊断（LSP） | DeepSeek Harness | `astra_agent_browser.go`、`astra_agent_diagnostics.go`；`lsp` 工具（`.astra/lsp.json`：诊断/悬停/定义/引用，`astra_agent_ext_ecosystem.go`） | ✅ |
| hooks/审批回调 | Goose、Codex CLI | `astra_agent_hooks_cwd_test.go`、`hook_output.go`、requestplugin | ✅ |
| 定时任务/自动化服务 | OpenHands、Goose | cron 调度 + autoscaler + agent tasks | ✅ |
| 工作区自动批准/命令策略 | Codex CLI、Cline | `.astra/policy.json`（auto_approve_tools / command_allowlist / command_denylist）+ 命令级授权（`astra_agent_policy.go`） | ✅ |
| 可复用 recipes | Goose | 工作区 `.astra/recipes/<name>.json` 参数化工作流（`astra_agent_orchestration.go`） | ✅ |
| 外部工具插件 | DeepSeek Harness | `.astra/plugins/<name>.json` + `plugin_list`/`plugin_call`（`astra_agent_ext_ecosystem.go`） | ✅ |
| 文档知识检索 | Open WebUI | `search_knowledge` 词法检索（`astra_agent_ext_ecosystem.go`） | ✅ |

说明：以上逐项来自各项目 5 件套（`docs/astra/research/<project>/`）的只读对照；Astra 的核心 Agent 能力已覆盖 Wave 2 各项目，不移植其非 Go 运行时/前端代码。回归执行现有 `go test ./controller -run 'TestAstraAgent'` 与 `go test ./controller`（全量通过后记录）。
