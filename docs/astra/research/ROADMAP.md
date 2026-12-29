# 开源对标改造路线（累计）

## Wave 0 — 模型目录 / 价目 / 重试路由（进行中）
- [x] models.dev → 模型目录元数据 P0：后端字段 + Pricing 输出 + 同步脚本 + 单测（v1.20.1 已上线，线上 152 个可见模型带元数据）
- [x] models.dev → provider 覆盖层能力合并（P1：`build_modelsdev_metadata.py`）
- [x] bifrost → 失败分类 + 重试决策改造（P0：`failure_class.go`、`DecideRelayRetry`、PolicyEvent 失败类别、caller_fault 不再误停渠道）
- [x] bifrost → 本次请求内多 Key 失败排除（P0：`MarkFailedKey` + `GetNextEnabledKeyExcluding`）
- [ ] bifrost → 多 key 加权选择 / key 级会话粘性（P1）
- [ ] litellm → 渠道冷却分级（P2）、生命周期字段（P1）

## 后续波次（待启动）
- 参考项目清单与 SOP 见 `/home/user/Doubao/chats/38462573281265154/open-source-learning-plan.md`（Codex CLI / OpenCode / LiteLLM Router / Langfuse / Casdoor / Litestream 等）。
