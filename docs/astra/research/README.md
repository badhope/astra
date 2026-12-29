# Astra 开源对标研究（Wave 0：模型目录 / 价目 / 重试路由）

工作方式：克隆参考仓到 `refs/`（只读，不入库）→ 读核心文件 → 写 `analysis.md` / `gap.md` / `meta.json` → 差距落 P0/P1/P2 → 在自研仓按我们的命名与架构补缺，**不照搬代码**。

| 项目 | 许可证 | 本轮结论 | 本轮落地 |
| --- | --- | --- | --- |
| [models.dev](models.dev/analysis.md) | MIT | 模型目录元数据标准（上下文/模态/能力/知识截止），前端已预留但后端无数据 | ✅ P0 已实现：`models` 表 8 列 + `/api/pricing` 字段 + `scripts/ops/sync_model_meta.py` 离线同步（206 个模型命中 176） |
| [litellm](litellm/analysis.md) | MIT（不看 enterprise） | 价目表字段口径、生命周期字段、部署冷却；策略矩阵不引入 | 记录 P1/P2（生命周期、冷却分级） |
| [bifrost](bifrost/analysis.md) | Apache-2.0 | 失败分类驱动的重试/换 key/停止语义 + 多 key 加权/会话粘性 | 记录 P0（失败分类、排除 key + attempt trail），Wave 1 实施 |

后续波次见 [ROADMAP.md](ROADMAP.md)。
