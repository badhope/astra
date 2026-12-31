# opencode 差距清单

| 级别 | 差距 | 状态 |
| --- | --- | --- |
| P0 | 核心能力缺口 | 无：逐项对照后 Astra 已有等价或更全实现（见 `analysis.md` 能力映射） |
| P1 | 参考项目前端/运行时/协议包 | 不采纳：架构与 Astra Go/React/TUI 栈不同，按规则只读对照、不照搬代码 |

## v1.24.0 收口决议

见 `docs/astra/research/REMAINING_PLAN.md` 与 v1.24.0 代码/单测证据；未引入外部服务/运行时/协议的项已在该文件写明不采纳理由。

> v1.27.2 状态：ACP 协议已落地 `astra-agent acp`（JSON-RPC 2.0 over stdio、initialize/session/new/prompt/cancel、session/update 推送；文档见 `docs/astra/research/AGENT_MATRIX.md`）。
