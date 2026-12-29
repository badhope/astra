# Bifrost 分析（Wave 0）

快照：`refs/bifrost` @ `74ee83a`（2026-12-28，Apache-2.0）。

## 核心机制一：失败分类驱动重试（`core/failureclass.go`）
- `ClassifyFailure(err *schemas.BifrostError) schemas.FailureClass`（`core/failureclass.go:224`）按 HTTP 状态码、错误 `type/code/message` 逐级判定失败类别，覆盖：
  - `timeout` / `cancelled`（调用方取消，不重试）
  - `transient`：500/502/503/504/529 等上游临时错误
  - `rate_limit`：429/限流
  - `quota`：402、`insufficient_quota`、`credit balance` 等余额/配额问题
  - `credential`：401、`authentication_error`、key 失效
  - `model_access`：无权访问该模型；`model_gone`：模型已下线
  - `region_blocked`：地区封锁；`caller_fault`：请求本身非法（400/422 参数错）
- 重试循环（`core/bifrost.go:7526,7578,8249` 及 ~8225-8400 主循环）：
  - `transient` → 同一 key 退避重试；
  - `rate_limit/quota/credential/model_access/model_gone/region_blocked` → 轮换/剔除该 key，per-key 类失败会额外授予重试次数，避免一次失败就直接放弃；
  - 永久类（credential/model_access/model_gone）把 key 从本次请求排除；
  - `caller_fault` → 不重试；`core/bifrost.go:6110` 在推断 fallback 时遇到 caller_fault 直接停止，避免把参数错误当上游故障四处重放。
  - 每次尝试记录 attempt trail 及 FailureClass（`core/schemas/failureclass.go`）。

## 核心机制二：多 key 选择
- `core/keyselectors/weightedrandom.go`：按权重加权随机选 key，对 NaN/Inf/溢出做防御。
- `core/sessionaffinity.go`：会话粘性，让同一会话固定落到同一 key（提升上游提示缓存命中）。
- `core/promptcache*.go`：提示缓存相关处理。

## 与 Astra 的对照
- `service/relay_error.go` 的 `DecideRelayRetry` 目前靠状态码白名单（`operation_setting.ShouldRetryByStatusCode`）+ 跳过列表 + 渠道固定/亲和约束，没有失败类别概念：401/402/429/400 与 500 走同一条“重试/换渠道”路径，表达力和日志可读性都不如分类驱动。
- `ProcessChannelError`/`ShouldDisableChannel` 按状态码+关键词禁渠道，缺少“本次请求排除该 key、但不永久禁用”的中间态。
- `model/channel.go` 多 key 仅 random/polling 两种模式，没有权重与 key 级失败记忆。
- `service/request_policy.go` 已有 `PolicyEvent`/`RequestPolicyState` 和 `RelayErrorSource`（channel/transport/local/upstream），有承接失败分类的天然位置。

## 结论
Wave 1 优先落“失败分类 + 重试/换 key/停止语义 + attempt trail 字段”，直接替换 `DecideRelayRetry` 的状态码分支；多 key 加权与会话粘性是第二梯队。
