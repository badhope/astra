# Bifrost 差距清单

| 级别 | 差距 | 建议改造 |
| --- | --- | --- |
| P0 | 重试决策无失败分类，400 等 caller_fault 可能重复打上游、配额/凭证问题与临时 5xx 同等处理 | ✅ 本轮已实现：`service/failure_class.go`（11 类 FailureClass + IsPerKey/IsPermanentPerKey/CoversAllModels/FailReason/Retryable，含英文与国内上游文案）；`DecideRelayRetry` 按类别决策并保留状态码配置兜底；`PolicyEvent.FailureClass` + `PolicyDecision.FailureClass` 写入尝试轨迹；`ShouldDisableChannel` 对 caller_fault/cancelled/timeout 不再误停渠道 |
| P0 | 无“本次请求排除 key”的中间态，失败只能禁渠道或继续用同 key | ✅ 本轮已实现：`ProcessChannelError` 对多 Key 渠道的 per-key 失败记录 `MarkFailedKey`；`middleware.SetupContextForSelectedChannel` 用 `GetNextEnabledKeyExcluding` 在请求内优先换 key（全部排除后回退原有选择），`FailedKeyIndexes` 仅作用于当前请求 |
| P1 | 多 key 选择只有 random/polling，无权重、无健康度记忆 | 待做：引入加权随机 + 失败计数临时降权（参考 `core/keyselectors/weightedrandom.go`） |
| P1 | 无 key 级会话粘性（现有 `channel_affinity` 只粘渠道） | 待做：在 key 选择层按会话标识做粘性（参考 `core/sessionaffinity.go`） |
| P2 | 上游冷却无分级 | 与 LiteLLM cooldown 一起做：rate_limit 短冷却、quota/credential 长冷却+告警 |
