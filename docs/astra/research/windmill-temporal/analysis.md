# Windmill / Temporal 只读设计对照（Wave 4 W4-02）

外部设计要点（官方文档口径）：durable execution 将工作流状态持久化，失败后从检查点重放；Temporal 用 workflow/task queue/lease 与幂等去重；Windmill 以脚本步骤 + 调度队列 + 运行历史为核心。

## 对照 Astra

| 设计点 | Astra 现状 | 决策 |
| --- | --- | --- |
| 持久化任务与检查点 | `astra_agent_tasks` + `astra_agent_trace_events` + `astra_agent_checkpoints.go`；worker 队列续跑 | 已有等价基础 |
| 定时调度状态 | `scripts/ops/dispatch.py` 维护各任务 last/state 与超时，`ops` 统一调度 | 已有等价实现 |
| 幂等键/去重 | Agent 任务按任务 ID 状态机推进、审批/续跑幂等；调度任务按 last 时间避免重复 | 已覆盖主要场景；无独立 workflow_id 幂等 API（记录 P2） |
| 租约/心跳 | worker 任务状态 + 运行中检查与失效恢复（既有 worker/autoscaler 逻辑） | 已覆盖，不引 Temporal/Windmill 服务 |

## 结论

不引入 Temporal/Windmill（外部服务/AGPL 约束），保留其检查点重放与幂等键口径为后续调度增强参考。
