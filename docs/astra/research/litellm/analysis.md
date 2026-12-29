# LiteLLM 分析（Wave 0）

快照：`refs/litellm` @ `3218e8d5`（2026-12-29，MIT；`litellm/enterprise/` 为单独授权，不纳入参考）。

## 它是什么
- `model_prices_and_context_window.json`：7940 条目、6.8MB 的模型价目/能力大表。
- Router 层：`litellm/router.py`（Router，类型层在 `router_rust` 有 Rust 核心实现）、`litellm/router_strategy/` 下 20+ 路由策略（simple_shuffle、lowest_cost、lowest_latency、least_busy、lowest_tpm_rpm、adaptive_router、complexity_router、tag_based_routing 等）、`litellm/router_utils/cooldown_handlers.py` + `cooldown_cache.py` 部署冷却/熔断。

## 价目表字段口径（样例 claude-sonnet-4-5）
- 成本：`input_cost_per_token`、`output_cost_per_token`、`cache_creation_input_token_cost`、`cache_read_input_token_cost`、`cache_read_input_token_cost_above_1hr`/`_batches`、按模态/批量分项。
- 限额与形态：`max_input_tokens`、`max_output_tokens`、`mode`、`supported_endpoints`、`supported_modalities`、`supported_output_modalities`、`prompt_cache_min_tokens`。
- 能力布尔：`supports_function_calling`、`supports_prompt_caching`、`supports_reasoning`、`supports_response_schema`、`supports_native_structured_output`、`supports_tool_choice`、`supports_vision`。
- 生命周期：`deprecation_date`、`deprecation_source`、`successor_model`、`source`。
- 键名是“provider 前缀 + 变体”（如 `anthropic/claude-sonnet-4-5`、`openrouter/...`、`azure/...`），同一模型多行别名，由 LiteLLM 自行映射。

## 与 Astra 的对照
- 价目：Astra 已有 `OfficialPrice`/`official-price.ts` 的 CNY 官方价，且实际售价按分组倍率计算，不需要引入 LiteLLM 的美元表；可借鉴的是**字段口径**：缓存写/读分项、批量价、生命周期（deprecation/successor）、`prompt_cache_min_tokens`、声明式能力布尔。
- 路由/冷却：LiteLLM 的部署级冷却、按成本/延迟/负载的策略选择，对应 Astra 的渠道优先级 + `service/channel_health`/冷却逻辑。需要注意别照搬其庞大的策略矩阵（用户要求不堆边缘功能），只取“失败后冷却时长分级”和“同优先级内按成本/健康度挑渠道”两个点。
- 重试语义：LiteLLM 依赖 Router 的 cooldown + fallback，和 Bifrost 的失败分类思路可互补；Astra 目前是 `DecideRelayRetry` 状态码白名单 + 渠道禁用。

## 结论
LiteLLM 对本项目最大的价值是**价目表字段口径与生命周期字段**（可补到模型目录/价格展示的二期），以及冷却策略参考；路由策略矩阵不引入。
