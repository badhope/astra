# openhands 分析（Wave 2）

OpenHands（All-Hands-AI/OpenHands）MIT，TypeScript/React + 后端服务；`src/api/*` 含 conversation/event/git/bash/automation-service、acp-service、agent-profiles-service、backend-registry 等。

## 与 Astra 能力对照

| 参考能力 | Astra 现状 | 决策 |
| --- | --- | --- |
| 运行时抽象（容器/本地） | Astra `astra_agent_container_sandbox`、systemd+bwrap+egress-proxy 工作区隔离 | 已覆盖 |
| 任务分解/子 Agent 委派 | Astra `astra_agent_orchestration.go`/`astra_agent_subagents.go`（spawn_subagent + 工作流） | 已覆盖 |
| 事件流/轨迹回放 | Astra trace events、checkpoints/resume、`astra_agent_comments`/blackboard | 已覆盖 |
| checkpoint/resume | Astra `astra_agent_checkpoints.go` + 任务断点续跑 | 已覆盖 |
| 自动化服务/并发会话 | Astra `astra_agent_tasks` 队列、autoscaler、cron 任务 | 已覆盖 |

## 结论

OpenHands 的 Web 组件与服务拆分较细，Astra 以单体 Go 控制面 + worker 已覆盖会话、运行、轨迹、checkpoint 与容器抽象；只记录映射，不引入其前端/服务栈。
