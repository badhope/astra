# GPT-Load 差距清单

| 级别 | 差距 | 状态 |
| --- | --- | --- |
| P0 | 多 Key 渠道失败 key 跨请求冷却与自动恢复 | ✅ v1.22.8：`model/channel_health.go` 新增 `MarkKeyCooldown / KeyCoolingDown / filterCoolingDownKeys`，`model/channel.go` 选 key 跳过冷却项并在全部冷却时回退；成功 `RecordKeySuccess` 清零；`service.ProcessChannelError` 按 `KeyCooldownDuration` 标记；单测 `model/channel_key_cooldown_test.go` |
| P0 | 上游限流恢复头（Retry-After/reset） | ✅ v1.22.8：`service/rate_limit_reset.go` + `RelayErrorHandler` 写入 `NewAPIError.RetryAfterSeconds`，`MarkChannelCooldownWithHint` 取较长者；单测 `service/rate_limit_reset_test.go` |
| P1 | 显式单 key 探活恢复 API | 暂缓（被动探活已覆盖自动恢复）；需要管理端入口时再加 |
| P2 | 管理台/多协议/检查点 | 不照搬 |

> v1.27.0 状态：单 key 主动探活 API 已在 v1.24.0 落地（`POST /api/channel/:id/keys/probe`），被动探活保持。
