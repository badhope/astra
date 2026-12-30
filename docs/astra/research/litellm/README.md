# LiteLLM 参考结论（Wave 0 收尾）

- 规模：18,487 文件 / 321MB；核心 `litellm/` 11,194 文件、约 226.8 万行文本代码，测试 7,141 文件。见 `inventory.csv`。
- 已吸收：失败分类 11 类（v1.21.2）、多 Key 排除与渠道冷却（v1.22.1/v1.22.6）、同优先级成本/延迟择优 `ChannelSelectStrategy`（LT-02）、LiteLLM 上下文兜底 `litellm_context_fallback.json`（LT-01，2,417 模型，不取美元价）、任务链路失败分类回归（LT-03）。
- 不采纳：LiteLLM 的 USD 价格字段（计费以 Astra 自有倍率为准）、生命周期字段（LT-04 结论：第三方转售计划不能当厂商事实，暂缓）。
- 本地兜底文件由 `scripts/ops/build_litellm_context_fallback.py` 从参考仓价格表生成，随 `sync_model_meta.py` 自动应用。
