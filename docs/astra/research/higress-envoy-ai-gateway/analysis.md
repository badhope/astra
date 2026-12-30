# Higress / Envoy AI Gateway 设计对照（Wave 1 W1-03，可选只读）

外部资料：Envoy AI Gateway token 配额文档（Alauda AI 2.6 转载）、Envoy/Gloo AI Gateway observability 文档、Envoy ratelimit 实践文章（2026-08）。

## 吸收的设计点

1. **Token 计费限流在响应侧结算**：请求阶段用 `input_tokens + max_output_tokens` 预占，响应后按实际 usage 扣减/结算；流式请求不中途截断，下一请求才 429。Astra 已有基于额度（quota）的扣费与分组/令牌限流；若后续加按 token 的窗口配额，采用同样的「预占 + 响应结算」，不引 Redis/Envoy 依赖，沿用本地/SQLite 计数即可。
2. **限流响应头**：超限返回 429 并带 `x-ratelimit-*` 提示；Astra 的 middleware/rate-limit.go 已返回 `Retry-After`，可在后续统一补齐 `x-ratelimit-*` 头（记录，不在本轮改）。
3. **指标命名**：沿用 `total_tokens / prompt_tokens / completion_tokens / reasoning_tokens / prompt_cached_tokens` 口径与 `model/provider/streaming` 低基数标签；避免把用户/租户 ID 直接做 Prometheus label（高基数）。Astra 日志已记录 usage 各字段，暂不引入 Prometheus 依赖。
4. **限流后端失败 open**：限流服务不可用时不阻断模型服务；Astra 本地限流天然无外部依赖。

## 结论

只读设计对照，不引入 Envoy/Higress/Redis 依赖，不改代码；以上口径记录为后续 token 窗口配额与指标导出的设计依据。`gap.md` 记不采纳项。
