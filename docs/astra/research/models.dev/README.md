# models.dev 参考结论（Wave 0 收尾）

- 规模：14,513 文件 / 21.8MB；`providers/` 12,925 个 TOML、`models/` 1,192 个 canonical TOML、`packages/` 242 文件。见 `inventory.csv`。
- 已吸收：`models` 表 8 个目录元数据列与 `/api/pricing` 输出（P0）；canonical+provider 能力合并（P1）；`refresh_modelsdev.py` 每周从 `api.json` 归并刷新并调用 `sync_model_meta.py`（MD-01，新增 ~6 个匹配、快照 1,594 模型）；`sync_model_meta.py` 叠加 LiteLLM 上下文兜底（LT-01）。
- 不采纳：`parameter_count` / benchmark 字段（MD-02，无可靠数据源，留空不造假）；前端仅按已有字段展示，不引入 models.dev 站点依赖。
