# codex-cli 分析（Wave 2）

Codex CLI（openai/codex）Apache-2.0，Rust 为主（`codex-rs/` 含 app-server、apply-patch、execpolicy、sandbox 等），文档含 `docs/agents_md.md`、`docs/execpolicy.md`、`config.md`。

## 与 Astra 能力对照

| 参考能力 | Astra 现状 | 决策 |
| --- | --- | --- |
| sandbox + approval 分级 | Astra `astra_agent_worker.go` 权限模式（plan/build/edit/guarded/yolo）+ `astra_agent_container_sandbox.go`/checkpoints + 审批流 | 已覆盖 |
| AGENTS.md 约定 | Astra `astra_agent_projects.go`/`astra_agent_workspace.go` 加载 AGENTS.md（既有测试 `astra_agent_module12_test.go`） | 已覆盖 |
| exec/MCP 协议 | Astra `cmd/astra-agent` + `controller/astra_agent_mcp.go`/integrations HTTP | 已覆盖 |
| apply-patch 差异编辑 | Astra 工具 `apply_patch` + `astra_agent_artifacts`/`p10_review` diff 解析 | 已覆盖 |

## 结论

核心能力（沙箱、审批分级、AGENTS.md、MCP、补丁）Astra 已有等价实现；不引入 Rust 运行时。
