# Bifrost 差距清单

| 级别 | 差距 | 建议改造 |
| --- | --- | --- |
| P0 | 重试决策无失败分类，400 等 caller_fault 可能重复打上游、配额/凭证问题与临时 5xx 同等处理 | ✅ 本轮已实现：`service/failure_class.go`（11 类 FailureClass + IsPerKey/IsPermanentPerKey/CoversAllModels/FailReason/Retryable，含英文与国内上游文案）；`DecideRelayRetry` 按类别决策并保留状态码配置兜底；`PolicyEvent.FailureClass` + `PolicyDecision.FailureClass` 写入尝试轨迹；`ShouldDisableChannel` 对 caller_fault/cancelled/timeout 不再误停渠道 |
| P0 | 无“本次请求排除 key”的中间态，失败只能禁渠道或继续用同 key | ✅ 本轮已实现：`ProcessChannelError` 对多 Key 渠道的 per-key 失败记录 `MarkFailedKey`；`middleware.SetupContextForSelectedChannel` 用 `GetNextEnabledKeyExcluding` 在请求内优先换 key（全部排除后回退原有选择），`FailedKeyIndexes` 仅作用于当前请求 |
| P1 | 多 key 选择只有 random/polling，无权重、无健康度记忆 | 🟡 部分完成：新增 `MultiKeyModeWeighted` + `MultiKeyWeights`（`ChannelInfo`、新增/更新渠道 API 支持 `multi_key_weights`），`pickWeightedKeyIndex` 按权重随机并与请求内失败 key 排除联动，<=0 权重按 1；健康度动态降权待做 |
| P1 | 无 key 级会话粘性（现有 `channel_affinity` 只粘渠道） | 待做：在 key 选择层按会话标识做粘性（参考 `core/sessionaffinity.go`） |
| P2 | 上游冷却无分级 | ✅ 已与 LiteLLM 一起落地：`service/channel_cooldown.go` 单 Key 渠道 rate_limit 30s / transient 10s / quota 2min 冷却，选择器用 `FilterExcludedChannels` 优先避开冷却渠道（全部冷却时回退正常选择） |
