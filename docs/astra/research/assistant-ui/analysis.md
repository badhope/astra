# assistant-ui 分析（Wave 3）

assistant-ui（assistant-ui/assistant-ui）MIT，React/TS monorepo；`packages/*` 含 core/react/assistant-stream/markdown/generative-ui/mcp-docs-server 等，提供流式消息协议、工具调用卡片、生成式 UI 抽象。

## 与 Astra 能力对照

| 参考能力 | Astra 现状 | 决策 |
| --- | --- | --- |
| 流式消息协议 | Astra `astra-chat/stream.ts` + SSE 解析（已有单测 `stream.test.ts`）与后端流式响应 | 已覆盖 |
| 工具调用/审批卡片 | Astra `astra-chat/agent-inline.tsx` + 审批流 `astra_agent_approval.go` + 前端审批组件 | 已覆盖 |
| Markdown/代码渲染 | Astra 已用 Streamdown + Shiki/Mermaid（v1.20.0–v1.22.3 UI 线） | 已覆盖 |
| 生成式 UI 抽象 | Astra 消息渲染以业务组件为主，换库需重写全部聊天组件 | 不采纳：收益低、回归风险高（记录决策） |

## 结论

现有 React 聊天/流式/审批组件已覆盖需求；不替换为 assistant-ui，仅保留协议/卡片分层思路。
