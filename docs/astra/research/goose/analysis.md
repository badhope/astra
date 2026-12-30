# goose 分析（Wave 2）

Goose（block/goose）Apache-2.0，Rust workspace（`crates/goose/src` 含 agents/recipe/permission/plugins/providers/hooks/otel/acp 等，`crates/goose-mcp`）。

## 与 Astra 能力对照

| 参考能力 | Astra 现状 | 决策 |
| --- | --- | --- |
| MCP-native 扩展 | Astra `controller/astra_agent_mcp.go`/`mcp_oauth_http.go` + MCP 管理 API（CRUD/test/reload/OAuth，2025-03-26） | 已覆盖 |
| recipes 可复用工作流 | Astra `astra_agent_orchestration.go` 的 workflow 模板/步骤 + `agent_skills` + 定时任务 | 已覆盖（采用 Astra workflow 结构，不引 recipe YAML 格式） |
| 权限与 hooks | Astra permission modes、approval、`astra_agent_hooks_cwd_test.go`/hook_output | 已覆盖 |
| 多 provider/模型 | Astra 中转站多模型渠道与 Agent 模型配置 | 已覆盖 |

## 结论

核心 MCP/工作流/权限能力已覆盖；不照搬 Rust 插件与 recipe 生态。
