# 缓存展示策略：全部上架 + 真实/探针双标注 + 自测计入（2026-12-28）

## 政策变更

- **废除低缓存不上架阈值**：缓存命中不再决定模型/线路是否可上架。所有公开/免费/cache-first 线路全部保留，`cache_policy-audit.json` 记录 `policy=all_public_listed_warn_only`、`changes=0`。
- `cache_prune.py` 继续只做警告（`warn_only`），不删除任何 ability；`cache_strategy_sync.py` 不再按阈值删除/新增任何线路，只写审计快照。
- 低缓存仅作为可见警告；`cache-first` 组描述已改为“缓存优先折扣组（0.145×）｜全部公开线路可调用；缓存命中按真实/探针标注，低于85%仅警告不下架”，不再展示“仅保留≥85%”的旧文案。

## 真实缓存 + 探针缓存（自测也算）

`cache_stats.py` 现在输出两组并列数据，并在 `/api/pricing` 中同步暴露：

- 真实缓存：近 30 天外部用户账单日志（每用户每模型首条冷启动剔除），字段 `cache_hit_rate`、`steady_cache_hit_rate`、`cache_sample_input` 等。
- 探针/自测缓存：管理员/内部/探针令牌日志 + `cache-probe.json` 历史固定前缀探针，字段 `probe_cache_hit_rate`、`probe_file_hit`、`probe_log_cache_hit_rate`、`probe_source`、`probe_sample_input`、`probe_low`。
- `cache-probe.json` 会由 `cache_stats.py` 自动合并：内部自测日志里有测量值但探针文件缺失的模型自动补上 `hit/pct/low/source=internal_logs`；已有手测值保留主值，同时附 `internal_hit` 供追溯。
- 当前覆盖：161 个探针文件条目，155 个公开 chat 模型全部有探针记录；公开低缓存模型 48 个全部仍在公开目录（`low_without_public: []`），付费低缓存警告 12 条。
- 前端已有模型卡片/详情/价格表的「真实缓存」与「探针缓存」双 chip，随合并后的探针文件自动显示；低于 85% 继续标 `!` 警告。

## 强制请求调整覆盖全部模型

- `request_policy.adjust_gateway_request()` 不再只对 `paid_token` 模型注入固定缓存锚点：**所有 `/v1/chat/completions`、`/v1/messages`、`/v1/responses` 对话模型**（含免费、按次、新上线模型）都自动注入 1116-token 固定锚点；仅跳过 image/video/embedding/rerank/whisper/tts/audio/banana/moderation 与 `count_tokens`。
- `gpt-6.3-astra*` 的 chat 请求继续由 `channel_affinity_setting.rules.shared-cache` 注入，避免双锚点；其 Responses 由 logproxy 注入。
- 未来新上的 chat 模型无需维护白名单：`profile_for()` 动态识别模型族/来源后缀并自动走同一强制调整链路。

## 验收（2026-12-28）

- `cache-stats.json`：`listing_policy=all_models_listed_warn_only`、`warn_threshold=0.85`，161 个模型记录；`gpt-6.3-astra-TOG01` 真实 36.71% + 探针 88.62%，`gpt-6.2-astra-TOG01` 探针 61.12% 已补入。
- 免费模型 `agnes-2.5-flash-AG` 经网关调用 prompt_tokens 从 79 升至 1054（锚点生效）；返回 200。
- `/api/pricing` 200 并带 `probe_cache_hit_rate` / `probe_cache_source` / `probe_cache_low`；`cache-policy-audit.json` 与 `cache_low_warnings.json` 已刷新。