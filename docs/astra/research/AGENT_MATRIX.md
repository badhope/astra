# Agent 能力覆盖矩阵（Wave 2 验收，2026-12-30）

| 能力 | 参考项目 | Astra 实现（主文件） | 状态 |
| --- | --- | --- | --- |
| 多端客户端（Web/TUI/VSCode/CLI） | OpenCode、Cline | `controller/astra_agent*.go`、`cmd/astra-agent/tui.go`、`vscode-extension/` | ✅ |
| 单一后台任务队列/worker/多端共享状态 | OpenCode、OpenHands | `controller/astra_agent_worker.go`、`astra_agent_tasks` 表、`cmd/astra-agent-autoscaler` | ✅ |
| 权限模式/审批（Plan/Build/Edit/Guarded/Yolo + Remember） | Codex CLI、Cline、Cline | `astra_agent_worker.go:2199+`、`astra_agent_approval.go`、`granted_tools_json` | ✅ |
| 沙箱/容器隔离 | Codex CLI、OpenHands、DeepSeek Harness | `astra_agent_sandbox_container.go`、`astra_agent_sandbox_docker.go`（docker/remote-docker）、systemd+bwrap+egress-proxy | ✅ v1.27.2 |
| AGENTS.md 项目约定 | Codex CLI | `astra_agent_projects.go`、`astra_agent_workspace.go`、`astra_agent_module12_test.go` | ✅ |
| MCP 服务器管理/OAuth/工具扩展 | Goose、Codex CLI | `astra_agent_mcp.go`、`astra_agent_mcp_oauth_http.go`、协议 2025-03-26 | ✅ |
| MCP Code Mode / 健康检查 / discovery store | Bifrost | `astra_agent_mcp_code_mode.go`（goja 沙箱，`mcp_code_mode`）、`astra_agent_mcp_health.go`（`/api/astra/agent/mcp/health`、`health/check`、后台探活）、`astra_agent_mcp_discoveries` 表 | ✅ v1.27.2 |
| 编辑器协议 ACP（stdio JSON-RPC 2.0） | OpenCode、Goose | `cmd/astra-agent/acp.go`（`astra-agent acp`，initialize/session/new/prompt/cancel、session/update 流式推送）；Zed 配置见下文 | ✅ v1.27.2 |
| 远程 Docker 沙箱后端 | OpenHands | `astra_agent_sandbox_docker.go`（`docker`/`remote-docker` 后端、参数与 egress 白名单 fail-closed） | ✅ v1.27.2（HK2 无 docker daemon，协议级单测验收） |
| tree-sitter AST 符号/引用 | Aider | `astra_agent_tree_sitter_cgo.go` + `_stub.go`（Go/JS/TS/Python/Rust，CGO 关闭自动回退正则） | ✅ v1.27.2 |
| 运行时快照（CRIU / Firecracker） | microsandbox、E2B | `astra_agent_snapshot.go`、检查点联动、runtime-snapshots API（CRIU 进程快照 / Firecracker Unix socket 驱动） | ✅ v1.27.2（HK2 无 criu/firecracker，协议级单测验收） |
| SQLite 秒级 WAL 复制与恢复演练 | Litestream | `scripts/ops/litestream/`、`/api/astra/agent/backup/litestream`、HK2 `astra-litestream.service` 与 `/opt/astra/litestream-drill.json` | ✅ v1.27.2 |
| 子 Agent/任务分解/工作流（recipes） | OpenHands、Goose、DeepSeek Harness | `astra_agent_orchestration.go`、`astra_agent_subagents.go`、`astra_agent_ext.go` workflow 模板 | ✅ |
| 轨迹/事件流/回放 | OpenHands、DeepSeek Harness | `astra_agent_trace_events`、`astra_agent_blackboard.go`、`astra_agent_checkpoints.go` | ✅ |
| 检查点/断点续跑 | OpenHands、Cline | `astra_agent_checkpoints.go`、worker resume | ✅ |
| 仓库地图 repo map | Aider | `astra_agent_repo_map.go` + tree-sitter AST（`astra_agent_tree_sitter_cgo.go`）+ 单测 | ✅ v1.27.2 |
| diff 应用/审查 | Aider、Codex CLI | `apply_patch` 工具、`astra_agent_artifacts_diff_test.go`、`astra_agent_p10_review.go` | ✅ |
| 插件体系/插件市场/skills | OpenCode、DeepSeek Harness | `pluginkit/`、`astra_agent_marketplace.go`、`astra_agent_ext.go` | ✅ |
| 浏览器/诊断（LSP） | DeepSeek Harness | `astra_agent_browser.go`、`astra_agent_diagnostics.go`；`lsp` 工具（`.astra/lsp.json`：诊断/悬停/定义/引用，`astra_agent_ext_ecosystem.go`） | ✅ |
| hooks/审批回调 | Goose、Codex CLI | `astra_agent_hooks_cwd_test.go`、`hook_output.go`、requestplugin | ✅ |
| 定时任务/自动化服务 | OpenHands、Goose | cron 调度 + autoscaler + agent tasks | ✅ |
| 工作区自动批准/命令策略 | Codex CLI、Cline | `.astra/policy.json`（auto_approve_tools / command_allowlist / command_denylist）+ 命令级授权（`astra_agent_policy.go`） | ✅ |
| 可复用 recipes | Goose | 工作区 `.astra/recipes/<name>.json` 参数化工作流（`astra_agent_orchestration.go`） | ✅ |
| 外部工具插件 | DeepSeek Harness | `.astra/plugins/<name>.json` + `plugin_list`/`plugin_call`（`astra_agent_ext_ecosystem.go`） | ✅ |
| 文档知识检索 | Open WebUI | `search_knowledge` 词法检索（`astra_agent_ext_ecosystem.go`） | ✅ |

## ACP 协议接入（v1.27.2）

`astra-agent acp` 通过 stdin/stdout 换行分隔 JSON-RPC 2.0 与编辑器通信，后端复用现有 REST API 创建/轮询/停止 Astra Agent 任务：

```bash
astra-agent login --base https://astra.badhope.top
astra-agent acp --project 1 --mode build --model gpt-4o --timeout 1800
```

- 支持方法：`initialize`（protocolVersion=1，`loadSession=false`，`embeddedContext=true`）、`authenticate`（无操作，使用 CLI 已保存令牌）、`session/new`（需 `cwd`，返回 `sessionId`）、`session/prompt`（文本块合并为任务 prompt，推送 `session/update` 的 `agent_message_chunk` / `tool_call` / `tool_call_update`，结束返回 `end_turn` / `cancelled` / `error`）、`session/cancel`（调用 `/stop` 并取消等待）。
- `session/load` 返回 `-32601`；未知方法返回 `-32601`，参数/会话错误返回 `-32602`；单会话同时只允许一个 prompt。
- 常用参数：`--project ID` 绑定项目工作区、`--mode plan|edit|build|guarded|yolo`、`--model`、`--group`、`--max-cost`、`--timeout`（单次 prompt 秒数，默认 1800）。
- 环境变量：`ASTRA_AGENT_BASE` 覆盖服务地址，`ASTRA_AGENT_TOKEN` 覆盖登录令牌（也可由 `astra-agent login` 写入本地配置）。

Zed `settings.json` 示例：

```json
{
  "agent_servers": {
    "Astra Agent": {
      "command": "astra-agent",
      "args": ["acp", "--project", "1", "--mode", "build"],
      "env": {
        "ASTRA_AGENT_BASE": "https://astra.badhope.top"
      }
    }
  }
}
```

其它支持 ACP 的编辑器（如支持自定义 agent command 的客户端）填同样的 command/args/env 即可。

说明：以上逐项来自各项目 5 件套（`docs/astra/research/<project>/`）的只读对照；Astra 的核心 Agent 能力已覆盖 Wave 2 各项目，不移植其非 Go 运行时/前端代码。回归执行现有 `go test ./controller -run 'TestAstraAgent'` 与 `go test ./controller`（全量通过后记录）。

## A2A 协议接入（v1.28.0）

- Agent Card：`GET https://astra.badhope.top/.well-known/agent-card.json`（同时提供 `/api/astra/agent/.well-known/agent-card.json`），声明 protocolVersion `0.3.0`、JSONRPC transport、Bearer 安全方案与 `astra-agent-task` skill。
- JSON-RPC endpoint：`POST https://astra.badhope.top/api/astra/agent/a2a`，支持 `message/send`、`tasks/get`、`tasks/cancel`；`streaming=false`，不支持流式/追加消息。
- 鉴权：支持 Astra 会话、PAT 与 CI 令牌；CI 令牌绑定项目，PAT 需 `agent:write`（发送/取消）或 `agent:read`（查询）。
- 任务语义：复用 Agent 任务队列、项目权限、权限模式、成本护栏与计费；非 CI 调用可通过 `params.metadata.project_id` 指定项目，否则自动选择最近一个可写项目；无任何可写项目时自动创建个人默认工作区「A2A 工作区」。未指定模型时按定价目录解析默认分组内可用模型。
- 实现与测试：`controller/astra_agent_a2a.go`、`controller/astra_agent_a2a_test.go`。

