# LiteLLM 差距清单

| 级别 | 差距 | 说明 / 建议 |
| --- | --- | --- |
| P1 | 模型目录缺生命周期信息（deprecation / successor） | 可在后续元数据同步中加 `deprecated_at`/`successor_model`，模型广场对已弃用模型打标 |
| P1 | 缓存计费口径只有读缓存价格，缺缓存写入分项与最小缓存 token | 若上游账单出现缓存写费用再补字段，先记录在案 |
| P2 | 渠道冷却时长未分级（固定或手动） | 借鉴 `cooldown_handlers.py`：按失败类别（rate_limit 短冷却、quota/credential 长冷却至人工）分级；与 Bifrost 失败分类一并做 |
| P2 | 同优先级多渠道选择缺少成本/延迟维度 | 我们已有渠道优先级，暂不引入完整策略矩阵；等失败分类落地后再评估 |
| — | 不采用 | 7940 条美元价目表、Rust Router 核心、复杂 adaptive/complexity 路由策略 |
