# models.dev 差距清单

| 级别 | 差距 | 状态 |
| --- | --- | --- |
| P0 | `models` 表与 `/api/pricing` 缺模型目录元数据（前端已预留字段但无数据） | ✅ 本轮已补：`model/model_meta.go` 8 列、`model/pricing.go` 输出字段与 JSON 列表解析、`scripts/ops/sync_model_meta.py`、`scripts/ops/modelsdev_metadata.json`、`model/pricing_meta_test.go` |
| P1 | 仅用 canonical 层能力，provider 覆盖层里的 `structured_output/cache` 未合并 | ✅ 本轮已实现：新增 `scripts/ops/build_modelsdev_metadata.py`，按 `base_model` 合并 12,577 个 provider 覆盖层能力，快照重生成（structured_output 424、caching 331，共 227KB），同步脚本原样兼容 |
| P2 | 参数规模 `parameter_count` 无数据源（models.dev v2 不提供） | 暂缓，字段留空不造假 |
| P2 | 未接 `api.json` 实时更新，目前用仓库快照离线生成 | ✅ v1.22.7 已补：`refresh_modelsdev.py` 每周拉取 `api.json` 刷新并接入 `dispatch.py`（失败回退旧快照） |
| P2 | 参数量/benchmark | ✅ v1.22.7 决议：无可靠数据源，留空不造假 |

> v1.27.0 状态：`parameter_count` 仍无数据源，保持留空不造假。
