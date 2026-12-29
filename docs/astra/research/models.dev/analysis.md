# models.dev 分析（Wave 0）

快照：`refs/models.dev` @ `ec593eac`（2026-12-29，MIT）。

## 它是什么
- 一个跨厂商的**模型目录标准**：340 个 provider、`models/<lab>/<model>.toml` 共 1192 个 canonical 模型、`providers/<p>/models/<m>.toml` 12577 个 provider 特化条目。
- Schema v2 定义在 `packages/core/src/schema-v2.ts`：`ModelTypeV2`（chat/image/embedding…）、`LimitV2`（context/input/output/image/pdf）、`modalities.input/output`（MIME 粒度，如 `image/png`、`application/pdf`）、`AuthoredCapabilitiesV2`（tools/reasoning/cache/structured_output/temperature/batch/stream_usage 等，authored 形态为 `{supported: bool}`）、`knowledge`、`release_date`、`family`、`open_weights`。
- 对外提供 `https://models.dev/api.json`、`catalog.json`、`model-schema.json`。

## 字段采集口径
从 1192 个 canonical toml 提取：`ctx/out`、`knowledge`、`release`、输入输出模态（MIME 归并为 text/image/audio/video/file）、能力（tools→tools、reasoning→reasoning、structured_output、cache→caching、视觉→vision、embedding→embeddings）、`open_weights`。结构化输出/缓存等细项多写在 provider 覆盖层，canonical 层默认不含，因此首批只落 canonical 能确认的值。

## 与 Astra 的对照
- 前端 `web/src/features/pricing/types.ts:100-112` 已预留 `context_length / max_output_tokens / knowledge_cutoff / release_date / parameter_count / input_modalities / output_modalities / capabilities`，`model-details.tsx:400-405,502-525,607-610` 已有对应展示位；但后端 `model.Model` 与 `model.Pricing` 完全没有这些列/字段 → `/api/pricing` 永不返回，页面永远空白。
- 名称匹配：Astra 模型名带转售线路后缀（`-TOG03/-DRG08/-OLG12/-AG/-KL…`）。按“小写+`_`/`.`/空格→`-`，逐级从右侧剥后缀”匹配 canonical 模型：**206 个模型命中 176 个（85%）**；未命中 30 个为自建/免费/小众别名（`agnes-*`、`codex-auto-review-*`、`hy4-*`、`plugsky-*`、`u2-*` 等），保持原样不硬凑。
- 价目：provider 覆盖层有美元成本价，但本站是 CNY 折扣站且已有 `official-price.ts` 官方价表，本轮不引入美元价，避免双口径冲突。

## 结论
字段模型对 Astra 是**零冲突增量**：新增 8 列 + Pricing 输出字段 + 离线快照同步脚本即可让模型广场已有的详情区真正有数据。该改造已完成代码与单测，待部署上线后写入线上库并回读 `/api/pricing`。
