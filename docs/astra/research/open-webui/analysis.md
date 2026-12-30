# open-webui 分析（Wave 3）

Open WebUI（open-webui/open-webui）MIT，Svelte 前端 + Python(FastAPI) 后端；`backend/open_webui` 含 models/routers/tools/functions/retrieval/socket 等，提供模型切换、工具/MCP、知识库、多用户会话。

## 与 Astra 能力对照

| 参考能力 | Astra 现状 | 决策 |
| --- | --- | --- |
| 模型切换器 | Astra 聊天模型选择 + `/api/pricing` 目录（v1.22.7 含 159 条上下文元数据） | 已覆盖 |
| 插件/MCP 市场 | Astra `astra_agent_marketplace.go` + `astra_agent_mcp.go` + 前端 marketplace.tsx | 已覆盖 |
| 会话管理/记忆 | Astra `astra-chat/threads.tsx`、`memory.tsx`、`astra_agent_blackboard.go` | 已覆盖 |
| 多用户/工具/知识检索 | Astra 多用户体系、pluginkit 工具、附件/上下文压缩 | 已覆盖（不迁 FastAPI/Svelte 栈） |

## 结论

模型切换、会话管理、MCP/插件市场 Astra 已覆盖；不引入 Open WebUI 后端与 Svelte 前端。
