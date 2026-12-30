# openllmetry 分析（Wave 4）

OpenLLMetry（traceloop/openllmetry，Apache-2.0）：基于 OpenTelemetry 的 LLM 可观测 SDK/插桩（Python/TS 等），自动采集模型调用 span 与 token 指标。

## 与 Astra 能力对照

| 参考能力 | Astra 现状 | 决策 |
| --- | --- | --- |
| 模型调用自动埋点 | Astra 在中继统一层（controller/relay、service/error、日志/用量记录）天然集中采集，无需 SDK 注入业务代码 | 已覆盖 |
| token/缓存/延迟指标 | Astra `logs` + `perf_metrics` 已有延迟、usage 明细与缓存 token 字段 | 已覆盖 |
| 外部 OTel exporter | 不引入：保持无外部 APM 依赖，按需可用日志/脚本导出 | 不采纳（记录决策） |

## 结论

集中式中继埋点优于 SDK 逐服务注入；不引入 OpenLLMetry 依赖。
