# Bifrost 差距清单

| 级别 | 差距 | 建议改造 |
| --- | --- | --- |
| P0 | 重试决策无失败分类，400 等 caller_fault 可能重复打上游、配额/凭证问题与临时 5xx 同等处理 | ✅ 本轮已实现：`service/failure_class.go`（11 类 FailureClass + IsPerKey/IsPermanentPerKey/CoversAllModels/FailReason/Retryable，含英文与国内上游文案）；`DecideRelayRetry` 按类别决策并保留状态码配置兜底；`PolicyEvent.FailureClass` + `PolicyDecision.FailureClass` 写入尝试轨迹；`ShouldDisableChannel` 对 caller_fault/cancelled/timeout 不再误停渠道 |
| P0 | 无“本次请求排除 key”的中间态，失败只能禁渠道或继续用同 key | ✅ 本轮已实现：`ProcessChannelError` 对多 Key 渠道的 per-key 失败记录 `MarkFailedKey`；`middleware.SetupContextForSelectedChannel` 用 `GetNextEnabledKeyExcluding` 在请求内优先换 key（全部排除后回退原有选择），`FailedKeyIndexes` 仅作用于当前请求 |
| P1 | 多 key 选择只有 random/polling，无权重、无健康度记忆 | ✅ 完成：`MultiKeyModeWeighted` + `MultiKeyWeights`；`model/channel_health.go` 按失败指数衰减/成功渐进恢复计算 key 与渠道健康系数并乘进有效权重；单 Key 渠道连续 3 次可重试失败触发 60s 熔断冷却、成功清零（v1.22.5） |
| P1 | 无 key 级会话粘性（现有 `channel_affinity` 只粘渠道） | ✅ 完成：`service.KeyAffinitySessionKey` 按渠道亲和值/会话 Header/conversation_id/token 指纹生成会话键，random/weighted 模式下 `GetNextEnabledKeyForSession` 稳定映射同一 key，排除失败 key 后自动切换，polling 语义不变（v1.22.5） |
| P2 | 上游冷却无分级 | ✅ 已与 LiteLLM 一起落地：`service/channel_cooldown.go` 单 Key 渠道 rate_limit 30s / transient 10s / quota 2min 冷却，选择器用 `FilterExcludedChannels` 优先避开冷却渠道（全部冷却时回退正常选择） |
| P1 | MCP Code Mode / 连接健康检查 / discovery store | ✅ v1.27.2：`mcp_code_mode`（受限 goja，5s/32KB/8 次调用/禁嵌套）、`astra_agent_mcp_discoveries` 缓存表、`/api/astra/agent/mcp/health` 与 `/health/check`、后台定时探活（默认 300s，0 关闭） |
