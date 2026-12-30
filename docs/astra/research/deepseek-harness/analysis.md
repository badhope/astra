# deepseek-harness 分析（Wave 2）

DeepSeek Harness（deepseek-ai/deepseek-harness）MIT，TypeScript；`packages/*` 按能力拆分：core/session/compaction/context/goal/guard/jobs/schedule/mcp/lsp/sandbox/attachment/browser-use/computer-use/plan/extensions/plugins 等，Cordis「一切皆插件」架构。

## 与 Astra 能力对照

| 参考能力 | Astra 现状 | 决策 |
| --- | --- | --- |
| 一切皆插件的插件树 | Astra `pluginkit/`（manifest/路由/配置 schema/工具）、requestplugin、`controller/astra_agent_ext.go` 工具扩展 | 已覆盖：Astra 采用插件清单 + 路由扩展，不引 Cordis/TypeScript 运行时 |
| 会话日志/Trajectory/可回放 | Astra `astra_agent_trace_events`、`astra_agent_checkpoints.go`、blackboard、resume | 已覆盖 |
| 沙箱/审批/逐行归属计分 | Astra container sandbox + 五级 permission mode + approval Remember + `p10_review.go` 审查 | 已覆盖 |
| LSP/浏览器/计算机使用 | Astra `astra_agent_browser.go`、`astra_agent_diagnostics.go`（LSP 诊断） | 已覆盖（computer-use 走既有浏览器/桌面工具） |
| skills/插件市场 | Astra `astra_agent_marketplace.go`、`astra_agent_skills` | 已覆盖 |

## 结论

DeepSeek Harness 的插件化拆分与 Astra 的 pluginkit/工具扩展/轨迹/沙箱/审批体系一一对应，已有能力覆盖；不移植 TypeScript/Cordis 实现。
