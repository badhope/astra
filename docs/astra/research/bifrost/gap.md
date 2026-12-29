# Bifrost 差距清单

| 级别 | 差距 | 建议改造 |
| --- | --- | --- |
| P0 | 重试决策无失败分类，400 等 caller_fault 可能重复打上游、配额/凭证问题与临时 5xx 同等处理 | 新增 `service/failure_class.go`：把上游错误归一为 transient/rate_limit/quota/credential/model_access/model_gone/region_blocked/caller_fault/timeout/cancelled；`DecideRelayRetry` 改为按类别决策：caller_fault/cancelled 不重试，transient 同渠道重试，per-key 类换 key/渠道，permanent 类永久禁用 key 或渠道 |
| P0 | 无“本次请求排除 key”的中间态，失败只能禁渠道或继续用同 key | 在重试上下文中维护 excludedKeys / attempt trail（写入 `RequestPolicyState` PolicyEvent），与 `channel` 多 key 选择打通 |
| P1 | 多 key 选择只有 random/polling，无权重、无健康度记忆 | 引入加权随机 + 失败计数临时降权（参考 `core/keyselectors/weightedrandom.go`） |
| P1 | 无会话粘性 → 同会话在多 key 间漂移，上游提示缓存命中下降 | 参考 `core/sessionaffinity.go`，在 key 选择层按会话标识做粘性（结合我们已有的缓存优化） |
| P2 | 上游冷却无分级 | 与 LiteLLM cooldown 一起做：rate_limit 短冷却、quota/credential 长冷却+告警 |
