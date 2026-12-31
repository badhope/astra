# LiteLLM 差距清单

| 级别 | 差距 | 说明 / 建议 |
| --- | --- | --- |
| P1 | 模型目录缺生命周期信息（deprecation / successor） | ❌ 经核查暂不同步：litellm 1660 条生命周期记录绝大多数是 Azure/Vertex/第三方转售商各自的退休计划（同名模型各家日期不同），直接套到本站通用模型会误导；等有厂商级官方退役源再做 |
| P1 | 最小缓存 token 口径 | ✅ 本轮已补：`models.dev` 生成器提取 `cache_min`（explicit/implicit 最小值，共 157 个模型），`models`/`/api/pricing` 新增 `cache_min_tokens`，模型详情页展示「Prompt caching ≥ N tokens」 |
| P2 | 渠道冷却时长未分级（固定或手动） | ✅ 已实现：`service/channel_cooldown.go` 单 Key 渠道 rate_limit 30s / transient 10s / quota 2min 临时冷却，`FilterExcludedChannels` 软过滤优先避开，全部冷却回退原选择；多 Key 渠道按请求内 key 排除 + 现有 key 禁用处理；时长已配置化（`ChannelCooldownSeconds`）并提供 `GET /api/option/channel_cooldown` 可观测快照（v1.22.6） |
| P2 | 同优先级多渠道选择缺少成本/延迟维度 | 我们已有渠道优先级，暂不引入完整策略矩阵；等失败分类落地后再评估 |
| — | 不采用 | 7940 条美元价目表、Rust Router 核心、复杂 adaptive/complexity 路由策略 |

> v1.27.0 更新：生命周期字段 `deprecation_date/deprecation_source/successor_model` 已落地（后端字段 + `sync_model_lifecycle.py` + `/api/pricing` + 模型详情展示 + 7 locale）。
