# Portkey Gateway 分析（Wave 1 W1-01）

快照：`refs/portkey-gateway` @ `669825cb`（2026-05-25，MIT）。

## 核心结构

- 入口/处理器：`src/handlers/*Handler.ts`（chat/messages/embeddings/responses 等），统一经 `handlerUtils.ts` 管理 hooks 与重试循环。
- 请求级重试：`src/handlers/services/requestContext.ts:148-159` 的 `normalizeRetryConfig` 接受 `attempts / onStatusCodes / useRetryAfterHeader`；`src/handlers/retryHandler.ts:57-220` 实现请求超时（AbortController→408）、状态码重试白名单、429 `Retry-After` 头对齐、全局重试时长上限 `MAX_RETRY_LIMIT_MS`。
- 路由策略：`src/services/conditionalRouter.ts`、配置 schema `src/middlewares/requestValidator/schema/config.ts`（条件路由、targets fallback/loadbalance 权重）。
- 横切能力：`src/middlewares/hooks`（guardrails 输入/输出检查）、`src/middlewares/cache`、日志/APM；`src/providers/*` 是各厂商协议适配（数十家）。
- 规模：以 TypeScript 为主，完整统计见 `inventory.csv`。

## 对照 Astra

| Portkey 能力 | Astra 现状 | 决策 |
| --- | --- | --- |
| 请求级重试预算 `retry.attempts` | 只有全局 `common.RetryTimes`，单请求无法收紧 | ✅ v1.22.8 新增 `X-Astra-Max-Retries` 请求头（0..全局上限，非法值回退默认），中继与任务链路统一生效 |
| 请求级 fallback 链 | 同模型多渠道优先级 + 失败分类换渠道换 key + 渠道亲和 | ✅ v1.27.2 已落地跨模型 fallback：请求头声明有序模型链，按最终服务模型重新预扣/结算并写 `X-Astra-Fallback-Used` |
| loadbalance 权重 | 渠道权重 + 健康度 + 冷却 + 可选 latency/cost/balanced（v1.22.7） | 已覆盖，不重复造 |
| 条件路由 | 渠道分组/标签/模型 + 渠道亲和规则/会话规则 | 已覆盖主要场景，不引配置 DSL |
| hooks/guardrails | requestplugin 请求前后插件、任务插件 | 已覆盖，不引外部服务 |
| 缓存 | 渠道亲和 shared-cache 与提示缓存前缀亲和（v1.22.7） | 已覆盖 |
| providers 适配器 | relay/channel 适配器体系 | 已覆盖国内为主模型，不逐个照搬 |

## 结论

只吸收“请求级重试预算”这一缺失项并已落地；其余与 Astra 既有机制等价或语义冲突，记录不采纳理由，不新增页面/配置 DSL。
