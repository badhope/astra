# cline 分析（Wave 2）

Cline（cline/cline）Apache-2.0，TypeScript；`apps/vscode`、`apps/cli`、`apps/cline-hub`、`sdk`，支持 VSCode/CLI 客户端与 Plan/Act、检查点等工作流。

## 与 Astra 能力对照

| 参考能力 | Astra 现状 | 决策 |
| --- | --- | --- |
| Plan/Act 模式 | Astra `astraAgentModePlan` / `astraAgentModeBuild`（plan 只读、build 执行） | 已覆盖 |
| 自动批准白名单（逐工具记住） | Astra `astra_agent_approval.go` 的 Remember/Scope=task + `granted_tools_json` | 已覆盖 |
| checkpoint 机制 | Astra `astra_agent_checkpoints.go`（任务快照/恢复） | 已覆盖 |
| VSCode/CLI 多端 | Astra `vscode-extension/` 与 `cmd/astra-agent` TUI | 已覆盖（Astra 自有扩展/CLI，不移植 Cline VSCode 插件） |

## 结论

核心工作流（Plan/Act、自动批准、检查点、多端）已覆盖；不引入 Cline 的 VSCode 前端与 hub。
