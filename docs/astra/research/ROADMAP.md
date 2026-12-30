# 开源对标改造路线（累计）

> 完整待办、执行顺序与验收标准见 [MASTER_PLAN.md](MASTER_PLAN.md)。

## Wave 0 — 模型目录 / 价目 / 重试路由（进行中）
- [x] models.dev → 模型目录元数据 P0：后端字段 + Pricing 输出 + 同步脚本 + 单测（v1.20.1 已上线，线上 152 个可见模型带元数据）
- [x] models.dev → provider 覆盖层能力合并（P1：`build_modelsdev_metadata.py`）
- [x] bifrost → 失败分类 + 重试决策改造（P0：`failure_class.go`、`DecideRelayRetry`、PolicyEvent 失败类别、caller_fault 不再误停渠道）
- [x] bifrost → 本次请求内多 Key 失败排除（P0：`MarkFailedKey` + `GetNextEnabledKeyExcluding`）
- [x] bifrost → 多 Key 加权随机选择（P1：`MultiKeyModeWeighted` + `MultiKeyWeights` + 权重选择单测）
- [x] bifrost → key 级会话粘性（v1.22.5：`KeyAffinitySessionKey` + `GetNextEnabledKeyForSession`）
- [x] bifrost → 健康度动态权重与连续失败熔断恢复（v1.22.5：`model/channel_health.go` + 60s 熔断）
- [x] litellm → 渠道临时冷却分级（P2：rate_limit 30s / transient 10s / quota 2min + 冷却渠道软过滤）
- [x] litellm → 冷却配置化与可观测（v1.22.6：`ChannelCooldownSeconds` 配置项 + `GET /api/option/channel_cooldown` 快照接口）
- [x] litellm → 最小缓存 token 口径（`cache_min_tokens`：同步 157 个模型，API 与详情页展示）
- [ ] litellm → 生命周期字段（P1：核查后暂不同步——litellm 数据是各转售商自己的退役计划，非厂商通用口径）

## 后续波次（待启动）
- 参考项目清单与 SOP 见 `/home/user/Doubao/chats/38462573281265154/open-source-learning-plan.md`（Codex CLI / OpenCode / LiteLLM Router / Langfuse / Casdoor / Litestream 等）。
