# librechat 分析（Wave 3）

LibreChat（danny-avila/LibreChat）MIT，React + Node API；`client/src/components` 含 Chat/Agents/Artifacts/Bookmarks/Conversations 等，支持会话/消息树、Presets、Agents、Artifacts、移动端布局。

## 与 Astra 能力对照

| 参考能力 | Astra 现状 | 决策 |
| --- | --- | --- |
| 会话/消息模型（分支、书签） | Astra `web/src/features/astra-chat/{threads,branches}.tsx` + 后端会话表 | 已覆盖 |
| Presets 预设 | Astra `astra-chat/scenarios.ts`、`prompts.tsx`、`tiers.ts` 提供场景/提示词/档位模板 | 已覆盖（等价模板机制，不引 LibreChat preset schema） |
| Agent 抽屉/工具卡片 | Astra `astra-chat/agent.tsx`、`agent-inline.tsx`、`features/agent-tasks/` | 已覆盖 |
| Artifacts 卡片 | Astra 消息内 artifact/附件/代码块渲染（agent-inline + 既有代码审查/产物组件） | 已覆盖 |
| 移动端布局 | Astra 已有移动底部导航/抽屉与移动端截图巡检流程 | 已覆盖 |

## 结论

核心聊天/预设/Agent 抽屉/Artifact 展示能力已有等价实现；不迁移 LibreChat 的 Node 前端组件。
