# Higress / Envoy AI Gateway 差距清单

| 级别 | 差距 | 状态 |
| --- | --- | --- |
| P2 | 按 token 的窗口配额（RPM/TPM 全局计数） | 暂不做：Astra 已有额度计费与请求级限流；保留「预占 + 响应结算」设计口径 |
| P2 | `x-ratelimit-*` 完整响应头 | 记录：当前只返回 `Retry-After`，后续统一补齐 |
| P2 | Prometheus 指标导出与低基数标签规范 | 记录口径（total/prompt/completion/reasoning/cached tokens + model/provider/streaming），不引依赖 |
