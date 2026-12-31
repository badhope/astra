# Astra 开源对标研究（Wave 0–5 全部完成）

工作方式：克隆参考仓到 `refs/`（只读，不入库）→ 读核心文件 → 写 `analysis.md` / `gap.md` / `meta.json` → 差距落 P0/P1/P2 → 在自研仓按我们的命名与架构补缺，**不照搬代码**。

| 项目 | 许可证 | 本轮结论 | 本轮落地 |
| --- | --- | --- | --- |
| [models.dev](models.dev/analysis.md) | MIT | 模型目录元数据标准（上下文/模态/能力/知识截止），前端已预留但后端无数据 | ✅ P0 已实现：`models` 表 8 列 + `/api/pricing` 字段 + `scripts/ops/sync_model_meta.py` 离线同步（206 个模型命中 176） |
| [litellm](litellm/analysis.md) | MIT（不看 enterprise） | 价目表字段口径、生命周期字段、部署冷却；策略矩阵不引入 | 记录 P1/P2（生命周期、冷却分级） |
| [bifrost](bifrost/analysis.md) | Apache-2.0 | 失败分类驱动的重试/换 key/停止语义 + 多 key 加权/会话粘性 | 记录 P0（失败分类、排除 key + attempt trail），Wave 1 实施 |

## 后续波次结论（v1.22.8–v1.23.0）

- **Wave 1 网关补充**：Portkey 请求级重试预算（`X-Astra-Max-Retries`）、GPT-Load 多 Key 跨请求冷却/被动探活 + `Retry-After` 冷却延长、Higress/Envoy token 限流设计对照，详见 `portkey-gateway/`、`gpt-load/`、`higress-envoy-ai-gateway/`。
- **Wave 2 Agent**：opencode / codex-cli / openhands / goose / cline / aider / deepseek-harness 全部 5 件套对照，`AGENT_MATRIX.md` 15 项能力矩阵确认已覆盖。
- **Wave 3 前端**：librechat / open-webui / assistant-ui 对照，现有聊天/预设/Agent 抽屉/流式/审批组件已覆盖，不迁外部框架。
- **Wave 4 可观测计费**：langfuse / openllmetry / lago-api / openmeter 对照 + windmill-temporal 只读设计，现有 trace/日志/用量/额度链路覆盖。
- **Wave 5 认证备份沙箱**：casdoor / zitadel / microsandbox / e2b 对照；Litestream + restic 落地为 HK2 每日 restic 加密去重备份 + 恢复演练（`scripts/ops/restic_backup.py`，首轮通过）。

后续波次见 [ROADMAP.md](ROADMAP.md)；完整待办计划书见 [MASTER_PLAN.md](MASTER_PLAN.md)。

## 能力覆盖矩阵（Wave 0/1 累计）

| 参考项目 | 参考核心能力 | 自有对应能力（本轮后） | 超出项 |
| --- | --- | --- | --- |
| models.dev | 目录元数据（上下文/输出/模态/能力/知识截止/发布日）、provider 能力覆盖层、cache min tokens | `models` 8+1 列 + `/api/pricing` + 快照生成器 + 每 12h 同步 + 详情页展示 | 国内上游文案例外、业务标签/供应商分组、CNY 官方价与缓存真实命中数据 |
| bifrost | 11 类失败分类、按类别重试/换 key/停止、请求内 key 排除、加权 key 选择、错误尝试轨迹 | `failure_class.go` 11 类 + 中文文案；`DecideRelayRetry` 分类优先；`PolicyEvent.FailureClass`；`MarkFailedKey` + `GetNextEnabledKeyExcluding`；`MultiKeyModeWeighted` + `MultiKeyWeights` | 会话级渠道亲和（channel_affinity）、管理后台全链路策略日志、多渠道优先级/分组/自动禁用 |
| litellm | 价目/上下文大表、生命周期、冷却分级、部署路由策略 | 渠道优先级+权重已内置；本轮补分级临时冷却（rate_limit/transient/quota）+ 冷却软过滤 + cache_min_tokens | 多协议适配、自动启用/禁用渠道、用量计费与真实日志缓存统计；生命周期暂不采用（转售商口径不可靠） |


> 状态同步（v1.24.0，2026-12-31）：剩余 20 项已按 `REMAINING_PLAN.md` 一次性收口，含代码/单测/明确不采纳决议；以 `MASTER_PLAN.md` 复选框与证据为准。

> 状态同步（v1.25.0，2026-12-31）：完成代码结构重构、死代码/旧接口清理、前端依赖瘦身与 Redis 活跃指标合并，回归与线上验收记录见 `MASTER_PLAN.md` 进度记录。

> 状态同步（v1.26.0，2026-12-31）：第二轮模块化收口——前端聊天页纯函数/展示组件分离、后端 Worker 计费与调度拆分、重复导出与旧注释清理，回归与线上验收记录见 `MASTER_PLAN.md` 进度记录。


> 状态同步（v1.27.0，2026-12-31）：补充 LiteLLM 生命周期字段与前端展示、SCIM 2.0、LDAP/AD 目录登录、多租户组织 RBAC、账号合并与移动端导航裁剪修复；此前“不采纳”中的企业认证/生命周期项已落地。

> 状态同步（v1.27.2，2026-12-31）：剩余 7 项（跨模型 fallback、ACP、远程 Docker、tree-sitter、microVM/运行时快照、Litestream WAL、MCP Code Mode/健康检查/discovery store）已全部落地并完成本地单测/构建与线上验收，证据见 `MASTER_PLAN.md` 第 8 节。
