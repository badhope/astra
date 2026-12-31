# 开源对标改造路线（累计 · 全部完成）

> 完整待办、执行与验收记录见 [MASTER_PLAN.md](MASTER_PLAN.md)。截至 2026-12-31，Wave 0–5 与 v1.27.x 全部条目已勾选完成；版本线 v1.20.1 → v1.27.2（v1.24.0 收口剩余 20 项，v1.25.0–v1.26.0 持续做代码重构/清理，v1.27.0–v1.27.2 补齐剩余协议/运行时项）。

## Wave 0 — 模型目录 / 价目 / 重试路由（v1.20.1–v1.22.7，完成）
- [x] models.dev → 模型目录元数据（9 列 + `/api/pricing` + 同步脚本 + 12h 调度，v1.20.1）
- [x] models.dev → provider 覆盖层能力合并（structured_output/caching，v1.21.2）
- [x] models.dev → 最小缓存 token（`cache_min_tokens`，v1.22.1）
- [x] models.dev → 周期刷新 `refresh_modelsdev.py` + dispatch 每周任务（v1.22.7，覆盖 182/206）；参数量/benchmark 无源留空决议
- [x] bifrost → 失败分类 11 类 + 重试决策（v1.21.2）、请求内多 Key 排除（v1.21.2）、多 Key 加权（v1.22.1）、key 级会话粘性 + 健康度动态权重/熔断（v1.22.5）、冷却配置化 + 可观测接口（v1.22.6）、提示缓存前缀亲和（v1.22.7）、MCP 对照 + 转发基准（v1.22.7）
- [x] litellm → 冷却分级（v1.22.1）、LiteLLM 上下文兜底（v1.22.7）、成本/延迟择优策略 `ChannelSelectStrategy`（v1.22.7）、任务链路失败分类回归（v1.22.7）；生命周期字段暂缓记录
- [x] Wave 0 交付物：三项目 `inventory.csv` + `README.md`（v1.22.7）

## Wave 1 — 网关补充（v1.22.8，完成）
- [x] Portkey Gateway 对照 + 请求级重试预算 `X-Astra-Max-Retries`（v1.22.8）
- [x] GPT-Load 对照 + 多 Key 跨请求冷却/被动探活 + Retry-After 限流头延长冷却（v1.22.8）
- [x] Higress / Envoy AI Gateway 只读 token 限流/指标设计（v1.22.8）

## Wave 2 — Agent Harness / CLI（v1.22.9，完成）
- [x] OpenCode / Codex CLI / OpenHands / Goose / Cline / Aider / DeepSeek Harness 只读对照与 5 件套
- [x] `AGENT_MATRIX.md` 15 项能力矩阵：多端、权限模式/审批、沙箱、AGENTS.md、MCP、子 Agent/工作流、轨迹/检查点、repo map/diff、插件市场、浏览器/LSP、hooks、定时任务均已覆盖

## Wave 3 — 前端工作台与组件（v1.23.0，完成）
- [x] LibreChat / Open WebUI / assistant-ui 5 件套：会话/预设/Agent 抽屉/Artifact/模型切换/MCP 市场/流式与审批卡片对照覆盖；不迁外部前端框架

## Wave 4 — 可观测、计费、调度（v1.23.0，完成）
- [x] Langfuse + OpenLLMetry、Lago + OpenMeter 5 件套：trace/日志/用量/额度/计费主链路覆盖，不引重型服务（OTel GenAI 字段口径记录）
- [x] Windmill / Temporal 只读设计：dispatch + agent 任务/检查点覆盖 durable execution 口径

## Wave 5 — 认证、备份、沙箱（v1.23.0，完成）
- [x] Casdoor / Zitadel、microsandbox / E2B 5 件套对照：认证/绑定/沙箱/回收已覆盖，不引外部 IdP/微虚拟机/云沙箱
- [x] Litestream + restic：HK2 安装 restic 0.18.0，`scripts/ops/restic_backup.py` + 每日 03:05 UTC 备份/恢复演练 timer（首轮 integrity ok，仓库去重 25M）；原 vault 每日异地加密备份保留


> 状态同步（v1.24.0，2026-12-31）：剩余 20 项已按 `REMAINING_PLAN.md` 一次性收口，含代码/单测/明确不采纳决议；以 `MASTER_PLAN.md` 复选框与证据为准。

> 状态同步（v1.25.0，2026-12-31）：`astra_agent_worker.go` 拆分为生命周期/IO/工具/模型/上下文 5 个同包文件；删除废弃日志搜索接口与 25 个无引用私有函数；`perf_metrics` 接入 Redis 活跃桶合并（避免本地重复计数）；前端 Cookie 改原生实现并清理未用依赖；补充 i18n 未初始化兜底。

> 状态同步（v1.26.0，2026-12-31）：继续拆分 `astra-chat/index.tsx`（3988→2803 行）为 `chat-utils.ts`（纯函数/消息构造）与 `chat-parts.tsx`（展示组件）；`astra_agent_worker.go` 再拆出费用预估/免费熔断/任务令牌与调度器两文件（主文件降至 1319 行）；清除两处重复 default export 与 `model/main.go` 废弃 MySQL 迁移注释；新增 `chat-utils.test.ts`。


## v1.27.0 — 严格零缺口补充（2026-12-31）
- [x] LiteLLM 模型生命周期字段（弃用日期/来源/继任模型）+ `sync_model_lifecycle.py` + 模型详情展示（7 locale）
- [x] SCIM 2.0 用户供应（独立 Bearer Token、ServiceProviderConfig、Users CRUD/PATCH/过滤/分页）
- [x] LDAP / AD 目录直连登录（TLS、绑定搜索、自动开通/同步、管理员组映射、后台配置与登录页切换）
- [x] 多租户组织 RBAC（组织/成员/owner-admin-member 权限/最后 owner 保护）与管理员账号合并（资产汇聚+冲突保护）
- [x] 移动端前端审计修复：tab 横向滚动渐隐提示、回复模型名溢出收紧
- [x] 原仍待后续 7 项已在 v1.27.2 全部落地（见下方 v1.27.2 小节）


## v1.27.1 — 全仓安全修复与依赖替代（2026-12-31）
- [x] Go 1.26.12 + x/* 与压缩/SAML 依赖升级，清理 govulncheck 漏洞
- [x] Redis 限流替换为 redis_rate（删除自维护 Lua），TOTP 随机数与 URI 改走 crypto/rand + pquerna/otp
- [x] 插件/LSP/项目 hooks 统一 systemd/bwrap 非特权无网沙箱，知识检索与配置拒绝 symlink 逃逸
- [x] SCIM/LDAP/组织 RBAC/账号合并边界修复与回归测试；计费/中继/HTTP 超时/上下文键修复
- [x] 前端 lint 0 error + tsc/vitest/build 通过；清理死代码与忽略错误
- [x] 原仍待后续 7 项已在 v1.27.2 全部落地（见下方 v1.27.2 小节）


## v1.27.2 — 剩余 P1 收口（2026-12-31）
- [x] Portkey 跨模型 fallback 链：`X-Astra-Fallback-Models` / `X-Astra-Fallback-On`，按实际服务模型计费并输出 `X-Astra-Fallback-Used`（`service/fallback_chain.go`、`controller/relay_fallback.go`、HTTP 端到端测试）
- [x] ACP 协议：`astra-agent acp`（stdio JSON-RPC 2.0，CLI 1.3.0；文档见 `AGENT_MATRIX.md`）
- [x] 远程 Docker runtime：`ASTRA_AGENT_SANDBOX_BACKEND=docker|remote-docker`（`astra_agent_sandbox_docker.go`；HK2 无 daemon，协议级单测验收）
- [x] tree-sitter CGO AST：Go/JS/TS/Python/Rust + 无 CGO 正则回退（`astra_agent_tree_sitter_cgo.go` / `_stub.go`）
- [x] microVM/运行时快照：CRIU + Firecracker 驱动与 runtime-snapshots API（`astra_agent_snapshot.go`；HK2 无 criu/firecracker，协议级单测验收）
- [x] Litestream 秒级 WAL：HK2 安装 0.3.13、1s 同步、恢复演练 `ok`，状态接口 `/api/astra/agent/backup/litestream`
- [x] MCP Code Mode / 健康检查 / discovery store：`mcp_code_mode`（goja）、`astra_agent_mcp_discoveries`、健康检查 API 与后台探活
