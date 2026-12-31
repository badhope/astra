# Portkey Gateway 差距清单

| 级别 | 差距 | 状态 |
| --- | --- | --- |
| P0 | 请求级重试预算 | ✅ v1.22.8：`service/retry_budget.go` 新增 `X-Astra-Max-Retries`（0..`common.RetryTimes` 收紧），`controller/relay.go` 中继循环与任务循环均使用 `RequestMaxRetries(c)`，单测 `service/retry_budget_test.go` |
| P1 | 请求级 fallback 链（跨模型） | ✅ v1.27.2：`X-Astra-Fallback-Models` / `X-Astra-Fallback-On`，`service/fallback_chain.go` + `controller/relay_fallback.go`；按实际服务模型预扣/结算并标记 `X-Astra-Fallback-Used`，HTTP 端到端测试 `TestRelayHTTPFallbackAcrossModelsBillsServingModel` |
| P1 | loadbalance 权重/条件路由 | ✅ 已由渠道权重、健康度、冷却、`ChannelSelectStrategy`、渠道亲和/分组覆盖 |
| P2 | providers 适配器清单 | 不照搬；Astra 已有国内主流适配器与自定义渠道 |

## v1.24.0 收口决议

见 `docs/astra/research/REMAINING_PLAN.md` 与 v1.24.0 代码/单测证据；未引入外部服务/运行时/协议的项已在该文件写明不采纳理由。

> v1.27.2 状态：跨模型 fallback 链已落地；请求级重试预算与渠道级 fallback 保留。
