# langfuse 分析（Wave 4）

Langfuse（langfuse/langfuse，MIT，ee/ 商业目录不看）：LLM 可观测平台，trace/span/generation 数据模型、成本归集、评测集与数据集、OTel GenAI 语义。

## 与 Astra 能力对照

| 参考能力 | Astra 现状 | 决策 |
| --- | --- | --- |
| trace/span 数据模型 | Astra `astra_agent_trace_events`（task_id/kind/payload_json/duration_ms）+ `logs` + `perf_metrics` | 已覆盖内部 trace；不引 Langfuse 服务 |
| token/成本归集 | Astra 日志记录 prompt/completion/cached/reasoning tokens 与 quota/组倍率，财务/用量页已有聚合 | 已覆盖 |
| 评测集/数据集 | Astra `astra_agent_eval` 命令与任务审查/回归流程 | 已覆盖基础 |
| OTel GenAI 字段命名 | 记录口径：gen_ai.system/model、usage.input_tokens/output_tokens/cached_tokens 与现有 usage 字段映射；不引 OTel/Prometheus 重型依赖 | 已记录，未加导出适配器 |

## 结论

Astra 已有任务轨迹、日志、用量/成本与评测基础，不引入 Langfuse（ClickHouse/PG/Redis）重型服务；OTel 字段口径记录为后续导出设计依据。
