# openllmetry 差距清单

| 级别 | 差距 | 状态 |
| --- | --- | --- |
| P0 | 核心可观测/计费事件缺口 | 无：trace/日志/用量/额度已有等价实现（见 `analysis.md`） |
| P1 | 独立服务/事件总线/OTel 导出 | 不采纳或记录 P2 设计：不引重型外部依赖（Langfuse/OpenLLMetry/ClickHouse/Redis/Kafka） |
