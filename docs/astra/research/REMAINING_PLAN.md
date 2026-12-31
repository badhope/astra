# 剩余未完成项一次性收口计划（v1.24.0）

> 后续状态（v1.27.2，2026-12-31）：本文件为 v1.24.0 收口快照；其中当时“不采纳/记录”的跨模型 fallback、ACP、远程 Docker runtime、tree-sitter、microVM/运行时快照已在 v1.27.2 全部落地，Litestream WAL 与 MCP Code Mode 也已完成，以 `MASTER_PLAN.md` 第 8 节为准。

> 用户要求：把尚未完成的全部列成一份计划，一次性把计划做完，不再一项项分轮。
> 本文件是唯一执行清单；每项列实现/决议与验证证据，完成后同步 `MASTER_PLAN.md` 复选框。

## 执行项（共 20 项）

| # | 编号 | 事项 | 收口实现 / 决议 | 验证证据 |
| --- | --- | --- | --- | --- |
| 1 | BF-04b | 提示缓存亲和命中率对比验证 | 新增 `scripts/ops/cache_affinity_bench.py`：支持线上固定前缀请求 + usage 缓存 token 统计；`--simulate` 可复现多线路命中率对比（8 线路/20 次）：随机分散请求命中率 65%、token 缓存占比 55.47%；前缀亲和 95%、81.07% | 脚本实跑输出；`go test ./service -run TestChannelAffinityPromptCache`（BF-04 路由单测） |
| 2 | BF-06 | 转发开销与性能基准 | `relay_benchmark.py` 升级 v2：新增 `chat`/`compare` 模式（POST chat completions、SSE 首字延迟、Astra vs 直连上游 p50/p95 差、`--pid` RSS 采样）；实测公网元数据基线写入 `bifrost/benchmark.md`；转发对比需真实 Key 运行 `--mode compare` | 公网 `/api/status`、`/api/pricing` 实测输出；脚本 --help 自检 |
| 3 | W1-01 | Portkey Gateway | 保留并强化既有实现：请求级重试预算 `X-Astra-Max-Retries`；跨模型 fallback 链原记录不采纳（会改变模型计费归属），v1.27.2 已按请求头 `X-Astra-Fallback-Models` 落地并改为按实际服务模型计费；Loadbalance/条件路由/guardrails 已有分组+渠道优先级+失败分类覆盖 | 既有 `service/retry_budget.go` 单测；决议写入 `portkey-gateway/analysis.md` |
| 4 | W1-02 | GPT-Load | 新增主动探活接口 `POST /api/channel/:id/keys/probe`（RootAuth）：按 key 逐个请求上游 `/models`，输出 passed/failed/inconclusive、HTTP 状态、延迟、key 提示；passed 时调用 `RecordKeySuccess` 恢复 Key 冷却；支持 `key_indices`、`timeout_sec`；已有被动到期探活与 Retry-After 冷却保留 | `TestAstraProbeChannelKey`（httptest 200/401/多 key） |
| 5 | W1-03 | Higress / Envoy AI Gateway | 新增 `TokenTPMWindowLimit` 选项（默认 0 关闭）与 `TokenTPMRateLimit` 中间件（挂载在 TokenAuth 后 5 个 relay 分组）：按 API Token 近 60 秒日志 token 用量限流，超限返回 429 + `Retry-After`，响应统一带 `x-ratelimit-limit-tokens` / `remaining-tokens` / `reset-tokens` | `TestParseTokenTPMWindowLimit`；`go test ./controller` 编译通过 |
| 6 | W2-01 | OpenCode | 新增通用 stdio `lsp` 工具（`.astra/lsp.json`，支持 diagnostics/hover/definition/references，JSON-RPC Content-Length 帧、超时回收）；单后台多端/权限模式/事件流/Code Mode 既有；ACP 协议 v1.27.2 已落地 `astra-agent acp`（见 `AGENT_MATRIX.md`） | `TestAstraAgentLSPClientWithFakeServer`（fake LSP 诊断/悬停/定义/引用） |
| 7 | W2-02 | Codex CLI | guarded 模式已有 run_command 命令级指纹授权；新增工作区策略文件 `.astra/policy.json`：`auto_approve_tools`、`command_allowlist`、`command_denylist`（正则，deny 优先），接入三处审批判定 | `TestAstraAgentWorkspacePolicy`、`TestRunCommandGrantIsScopedToExactCommand` |
| 8 | W2-03 | OpenHands | 核查确认已有 `bwrap` 容器级隔离与 `systemd` 双后端自动/强制切换（`ASTRA_AGENT_SANDBOX_BACKEND`）、子 Agent 委派、轨迹事件与 checkpoint/resume；远程 docker runtime v1.27.2 已落地 `docker|remote-docker` 后端（`astra_agent_sandbox_docker.go`） | `astra_agent_sandbox_container.go` 既有单测；`gap.md` 同步 |
| 9 | W2-04 | Goose | 新增可持久化参数化 recipes：工作区 `.astra/recipes/<name>.json`（title/description/parameters/max_steps/steps），`run_workflow` 非内置模板时加载并把 `{{param}}` 注入 task/context，缺必填参数/非法名称报错 | `TestAstraAgentWorkspaceRecipeLoading` |
| 10 | W2-05 | Cline | 同 W2-02：工作区级自动批准策略 + 命令白名单/黑名单 + 命令级 Remember，补齐 Plan/Act 已有模式与 checkpoint | `TestAstraAgentWorkspacePolicy`、`TestRunCommandGrantIsScopedToExactCommand` |
| 11 | W2-06 | Aider | repo map 在引用评分排序 + `max_chars` 预算基础上升级为文件引用图 + 12 轮迭代排名（PageRank 近似）；v1.27.2 已引入 tree-sitter CGO（Go/JS/TS/Python/Rust）并保留正则回退 | `TestAstraAgentRepoMapRanksReferencedFiles`、`go test ./controller -run TestAstraAgentRepoMap` |
| 12 | W2-07 | DeepSeek Harness | 新增外部工具插件体系：工作区 `.astra/plugins/<name>.json`（name/description/command/args/timeout_sec），注册 `plugin_list`（read）与 `plugin_call`（exec，stdin/ASTRA_PLUGIN_ARGS 传参、超时、输出截断）；配合 MCP 动态工具/审批/hooks/记忆，模型与 loop 保持内置 | `TestAstraAgentToolPluginListAndCall` |
| 13 | W2-08 | 统一 Agent 验收 | 能力矩阵更新（LSP、工具插件、策略文件、recipes、知识检索）；`go test ./controller` 全量回归通过后记录 | `AGENT_MATRIX.md` 更新；全量测试日志 |
| 14 | W3-01 | LibreChat | 新增用户会话预设：`web/src/features/astra-chat/presets.ts` + 输入框预设下拉/保存/删除，持久化 localStorage（提示词/模型/档位/场景/深度思考/联网）；单测 `presets.test.ts`；前端 typecheck/build 通过 | vitest + `tsc -b` + `npm run build` |
| 15 | W3-02 | LobeChat / Open WebUI | 新增轻量知识库工具 `search_knowledge`（read）：遍历工作区 Markdown/文本/配置/源码，12 行分块、中文二元切分、词法打分返回 path:line 片段；不引外部 embedding/向量库（自托管轻量口径） | `TestAstraAgentKnowledgeSearch` |
| 16 | W4-01 | Langfuse + OpenLLMetry | `astra_agent_trace_events` 新增 `trace_id/span_id/parent_span_id/status/level` 列（AutoMigrate），trace 事件自动写入；新增 `GET /api/astra/agent/tasks/:id/trace/export?format=otlp` 输出 OTLP JSON（GenAI 语义属性 `gen_ai.*`、resource/scope/span）；原 trace 接口透传新字段 | `TestAstraTraceSpanFieldsAndOTLPExport` |
| 17 | W4-02 | Windmill / Temporal | Agent 任务创建支持 `idempotency_key`（用户+键重放返回原任务，校验字符集/128 长度）；新增 `POST /api/astra/agent/tasks/:id/retry` 别名复用断点续跑；dispatch 状态机/检查点/租约既有 | `TestAstraAgentIdempotencyLookup` |
| 18 | W4-03 | Lago / OpenMeter | 新增 `GET /api/log/usage-events`（AdminAuth，按 start/end/cursor/limit 分页，`event_id=idempotency_key=log:<id>`，支持 `format=csv`）与 `GET /api/log/usage-reconcile?date=YYYY-MM-DD`（北京时间日聚合用户/模型/分组 requests/tokens/quota、重复 request_id 统计）；不引独立事件总线 | `TestAstraUsageEventCSV`；`go test ./controller` 编译通过 |
| 19 | W5-01 | Casdoor / Zitadel | OAuth 客户端/SAML SP/Passkey/TOTP/绑定解绑既有；v1.27.0 已落地 SCIM 2.0、LDAP/AD 直连登录、多租户组织 RBAC 与管理员账号合并；仍不引入外部 IdP 服务，保留 2FA/Passkey 强制策略与绑定页 | 决议写入 `casdoor/gap.md`、`zitadel/gap.md`；`controller/scim_test.go`、`astra_ldap_test.go`、`organization_test.go` |
| 20 | W5-03 | microsandbox / E2B | 沙箱生命周期已有 systemd/bwrap 隔离、egress-proxy 网络白名单、超时回收、文件级 checkpoint/恢复；microVM/内存快照 v1.27.2 已落地 CRIU/Firecracker 协议驱动与 API（`astra_agent_snapshot.go`） | 既有 `astra_agent_sandbox_test.go`/checkpoint 单测；gap 决议 |

## 验证与发布

- 后端全量：`go test ./model ./service ./controller ./setting/operation_setting`（controller 全量约 90s）
- 前端：`npx tsc -b`、`npx vitest run src/features/astra-chat/presets.test.ts`、`npm run build`
- 新增工具脚本自检：`python3 -m py_compile scripts/ops/relay_benchmark.py scripts/ops/cache_affinity_bench.py`
- 部署：版本 v1.24.0，三端 main/tag 同步，蓝绿部署后回读版本、新接口 401/路由与迁移列。
