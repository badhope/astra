# opencode 分析（Wave 2）

OpenCode（sst/opencode）MIT，TypeScript/Bun。包包含 `core`（agent/会话/工具）、`server` + `client`（单后台多端）、`tui`/`desktop`/`cli`、`codemode`（代码模式）、`plugin`/`plugins`、`schema`/`protocol`。

## 与 Astra 能力对照

| 参考能力 | Astra 现状 | 决策 |
| --- | --- | --- |
| 单一后台 + 多端（server/client/TUI/desktop） | Astra 已有 `cmd/astra-agent` TUI、Web 工作台、worker 队列与 HTTP API（`controller/astra_agent*.go`） | 已覆盖 |
| 工具权限/审批与模式 | Astra `astra_agent_worker.go` 的 build/edit/plan/guarded/yolo 五模式 + `astra_agent_approval.go` 逐次/记住批准 | 已覆盖 |
| Code Mode / 代码执行工具 | Astra 工具集含 `run_python`/`run_command`/`apply_patch` 与插件扩展 | 已覆盖（不引 OpenCode codemode 实现） |
| models.dev 模型目录 | Astra v1.20.1–v1.22.7 已接入 models.dev 元数据与周期刷新 | 已覆盖 |
| 会话/工具事件流与插件 | Astra `astra_agent_trace_events`、`astra_agent_blackboard`、`pluginkit`、requestplugin | 已覆盖 |

## 结论

未发现必须移植的核心缺口；OpenCode 的 Bun/TS 包结构与 Astra Go/React 架构不同，按规则只读对照、不照搬代码。
