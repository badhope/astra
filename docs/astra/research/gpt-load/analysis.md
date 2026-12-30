# GPT-Load 分析（Wave 1 W1-02）

快照：`refs/gpt-load` @ `fe9cc5d9`（2026-12-29，MIT，Go + 前端管理台）。

## 核心结构

- `internal/health/`：失败分类（`classification.go`，10 类：rate_limited/model_unavailable/invalid_key/upstream_host_error/client_error/authentication_required…）、决策（`decision.go`）、错误规则、限流恢复头解析（`ratelimit.go` 的 `ParseRateLimitReset`，覆盖 `Retry-After`、`anthropic-ratelimit-*-reset`、`x-ratelimit-reset*`，封顶 1 小时）、统计与运行检查点。
- `internal/control/credential_probe.go`：显式凭证探活 API（passed/failed/inconclusive + reason + 延迟 + restore proof），探测成功后可恢复冷却中的 key。
- `internal/affinity/key.go`：按租户/协议隔离的提示前缀与 prompt cache key 派生（HMAC 域分离），与 v1.22.7 的提示缓存亲和思路一致。
- `internal/control/*`：Group/Key 池管理、批量恢复、健康页、权重配置；`internal/execution/*`：多协议适配；`internal/state`/`runtime_checkpoint.go`：持久化与检查点。

## 对照 Astra

| GPT-Load 能力 | Astra 现状 | 决策 |
| --- | --- | --- |
| Key 池跨请求故障轮换 | 仅有请求内失败排除 + 健康权重下调，下一请求仍可能先撞坏 key | ✅ v1.22.8：`model.MarkKeyCooldown` 让多 key 渠道失败 key 在后续请求中临时跳过，到期自动重新参与（被动探活恢复），成功立即清零；全部冷却时回退原候选 |
| 上游限流恢复头解析 | 只按配置静态冷却，未读 `Retry-After`/reset | ✅ v1.22.8：`service.ParseRateLimitReset` 解析 retry-after（秒/HTTP-date）、anthropic reset（RFC3339/秒）、x-ratelimit-reset，封顶 1h；`RelayErrorHandler` 写入 `NewAPIError.RetryAfterSeconds`，渠道冷却取配置与提示的较长者 |
| 失败分类 | 已有 11 类 `FailureClass`（v1.21.2） | 已覆盖，不重复 |
| 提示缓存亲和 | v1.22.7 前缀亲和 | 已覆盖 |
| 显式凭证探活 API + restore proof | 管理端有渠道测试；无单 key 探活恢复接口 | 🟡 P2 暂缓：现有被动探活（冷却到期自动尝试、成功清零）已满足轮换；后续按需加管理端单 key 探活 |
| 管理台/多协议/检查点 | Astra 已有管理后台与 SQLite 持久化 | 不照搬前端与存储层 |

## 结论

吸收两个缺口：key 级跨请求冷却 + 被动探活恢复、上游限流恢复头解析延长冷却；其余已有等价实现或属于其管理台生态，不复制。
