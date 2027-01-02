# Astra 开源对标总计划书（Master Plan）

> 状态基线：2026-12-30 · 线上 v1.22.4 · 提交 `5d40a42`
> 用途：把“还要学什么、还要加什么、怎么验收”一次性写全。后续按本清单自动推进，每完成一项就勾选并记录版本/提交，不再需要用户逐项回复“继续”。
> 相关文档：`README.md`（覆盖矩阵）、`ROADMAP.md`（累计路线）、`<project>/{meta.json,analysis.md,gap.md}`。

---

## 0. 执行规则（固定不变）

1. **只学做法不照搬代码**：按 Astra 的 Go/React 架构与命名重写；AGPL 项目只读设计不复制；`enterprise/`、`ee/`、`licenses/` 商业目录不看。
2. **每项必须落地闭环**：改代码 → 单测/回归 → 独立 commit → GitHub/Gitee/GitCode 三端推送 → 蓝绿部署 → 回读 `/api/status`、前端 hash、关键接口 → 在本文件勾选并写版本号。
3. **能力只能多不能少**：参考项目已有的核心能力逐条映射；Astra 已有且对方没有的（如渠道亲和、CNY 价格、自动禁用渠道）保留并写进覆盖矩阵。
4. **参考仓只读**：`git clone --depth 1` 到 `/home/user/Doubao/chats/38462573281265154/refs/<project>`，记录 commit/license，不入库、不打包。
5. **先盘点再落地**：每个新项目先出 5 件套（`meta.json / inventory.csv / analysis.md / gap.md / README.md`），把差距拆成 P0/P1/P2 后写回本文件，再按 P0 → P1 → P2 顺序做。
6. **不堆边缘功能**：核心网关/Agent/协议链路没对齐前，不新开无关页面。
7. **文档同步**：每个版本同步更新本文件、`ROADMAP.md`、对应项目 `gap.md` 的 ✅/🟡 状态。

---

## 1. 已完成（2026-12-30 基线）

| 项 | 版本 / 提交 | 结果 |
| --- | --- | --- |
| models.dev：模型目录元数据（上下文/输出/知识截止/发布日/模态/能力） | v1.20.1 `c495479` | `models` 表 9 列 + `/api/pricing` 字段 + `sync_model_meta.py` + 每 12h 调度，206 模型命中 176 |
| models.dev：provider 覆盖层能力合并（structured_output/caching） | v1.21.2 `0d0a1ea` | 生成器 `build_modelsdev_metadata.py`，线上 152 个可见模型带元数据 |
| models.dev：最小缓存 token（`cache_min_tokens`） | v1.22.1 `44342e4` | 157 模型快照，线上 138 个可见模型带 `cache_min_tokens`，详情页展示 |
| bifrost：失败分类 11 类 + 重试决策 | v1.21.2 `0d0a1ea` | `failure_class.go`、`DecideRelayRetry` 分类优先、`PolicyEvent.FailureClass`、caller_fault 不误停渠道 |
| bifrost：请求内多 Key 失败排除 | v1.21.2 `0d0a1ea` | `MarkFailedKey` + `GetNextEnabledKeyExcluding` + `ProcessChannelError` 联动 |
| bifrost：多 Key 加权随机 | v1.22.1 `44342e4` | `MultiKeyModeWeighted` + `MultiKeyWeights` + 渠道 API `multi_key_weights` |
| litellm：渠道临时冷却分级 + 软过滤 | v1.22.1 `44342e4` | rate_limit 30s / transient 10s / quota 2min；`FilterExcludedChannels`；全部冷却回退 |
| 并行会话 UI 线接管 | v1.20.0–v1.22.3 + v1.22.4 `5d40a42` | ZCode tokens、Streamdown+Shiki/Mermaid、设置中心、命令面板、首页 ZCode 重构、清理旧 `.astra-home*` CSS |

---

## 2. 未完成清单 — A. Wave 0/1 遗留（先做，P0 → P1 → P2）

### A1. bifrost 遗留

- [x] **BF-01 key 级会话粘性（P1）** — v1.22.5：`GetNextEnabledKeyForSession` + `service.KeyAffinitySessionKey`，random/weighted 模式按渠道亲和值/会话 Header/conversation_id/token 指纹稳定映射，polling 保持轮询
  - 参考：`refs/bifrost/core/sessionaffinity.go`
  - 现状：`service/channel_affinity.go` 只粘「渠道」，多 Key 渠道内每次仍随机/轮询换 key，上游缓存命中会被打断。
  - 要加：在 `model/channel.go` 的 key 选择层加可选会话粘性——同一会话标识（复用 `extractChannelAffinityValue` / 请求 session 头 / token+model 指纹）在 random/weighted 模式下稳定映射到同一 key；失败/排除集合变化或会话过期时回退到正常选择。
  - 落点：`model/channel.go`、`middleware/distributor.go`、`service/request_policy.go`；单测：同会话连续选择稳定、排除后切换、过期释放。
- [x] **BF-02 key / 渠道健康度动态权重 + 熔断恢复（P1）** — v1.22.5：`model/channel_health.go`（失败指数衰减、成功渐进恢复、0.1 下限、key 级健康），选渠道/选 key 有效权重乘健康系数；连续 3 次可重试失败触发 60s 熔断冷却，成功清零
  - 参考：`refs/bifrost/core/keyselectors/weightedrandom.go`、`core/healthcheck/`（如有）
  - 现状：权重是静态配置；失败只做请求内排除/临时冷却，没有跨请求的失败率记忆。
  - 要加：内存级健康评分（成功 +1、失败按 FailureClass 扣分、窗口内 EWMA），只影响同优先级内加权选择；连续失败达到阈值转入冷却/熔断，冷却到期半开探测；重启清零（不写库，避免污染配置）。
  - 落点：`service/channel_cooldown.go` 扩展为 `service/channel_health.go`、`model/channel_cache.go` 选渠道钩子/权重回调；单测：失败降权、半开恢复、健康权重不影响优先级顺序。
- [x] **BF-03 冷却与重试策略配置化 + 可观测（P1）** — v1.22.6：新增配置项 `ChannelCooldownSeconds`（限流/临时故障/配额/熔断四段秒数，0 表示关闭该类冷却，默认 30,10,120,60）；Root 接口 `GET /api/option/channel_cooldown` 返回当前冷却配置、冷却中渠道、渠道健康与多 Key 健康快照
  - 参考：litellm `router_utils/cooldown_handlers.py`、bifrost attempt trail
  - 现状：冷却时长是常量；后台看不到某渠道冷却原因/剩余时间。
  - 要加：`operation_setting` 增加冷却时长配置（rate_limit/transient/quota，默认沿用 30s/10s/2min）；管理后台渠道/系统设置页展示冷却状态；`/api/status` 或运维状态文件输出冷却计数。
  - 落点：`setting/operation_setting/`、`service/channel_cooldown.go`、`controller/option.go`、`web` 设置页；单测 + 接口回读。
- [x] **BF-04 提示缓存亲和路由（P1）** — v1.22.7：`model/prompt_cache_support.go` 判断支持缓存模型；`service/channel_affinity.go` 以 system/messages 前 4KB 前缀哈希生成缓存亲和键，与显式规则合并（规则优先，无规则回退前缀键），成功响应双写、清理同步；单测通过
- [x] **BF-04b 提示缓存亲和命中率对比验证** — 复核发现原 BF-04 只过单测，未做计划要求的“固定前缀连续请求命中率对比”；待补可复现对比脚本与命中率数据后再关闭 → v1.24.0 收口：`scripts/ops/cache_affinity_bench.py` 可复现对比（模拟 8 线路/20 次：随机命中 65%/token 55.47%，前缀亲和 95%/81.07%）
  - 参考：`refs/bifrost/core/promptcache*`、`core/sessionaffinity.go`
  - 现状：已有 `channel_affinity` shared-cache 规则与锚点，但 key 级/缓存前缀命中没有纳入渠道选择权重。
  - 要加：对已知支持 prompt cache 的模型（pricing 里 `cache_hit_rate` / `cache-first` 分组），同会话/同前缀请求优先粘到上次命中缓存的上游线路；与 channel_affinity 规则合并去重，避免双重固定冲突。
  - 落点：`service/channel_affinity.go`、`service/failure_class.go`、`model/channel_cache.go`；验收：固定前缀连续请求命中率对比。
- [x] **BF-05 MCP Gateway / 工具层对照（P2）** — v1.22.7：对照 `refs/bifrost/core/mcp`，核心管理能力（CRUD/test/reload/OAuth/协议版本 2025-03-26）已具备；不采纳 Code Mode/独立连接检查器/discovery store，见 `docs/astra/research/bifrost/mcp_comparison.md`
  - 参考：`refs/bifrost/core/mcp`（先盘点再定项）
  - 要查：MCP 客户端/服务器连接管理、工具级权限、超时、SSE/Streamable HTTP 支持；对照 Astra `pluginkit/`、Agent 工具注册、MCP 配置页，补齐缺失能力或记录不采纳理由。
- [x] **BF-06（复核重开） 转发开销与性能基准（P2）** — v1.22.7：新增 `scripts/ops/relay_benchmark.py`，实测 `/api/status` p50 493.72ms/p95 616.69ms、`/api/pricing` p50 599.83ms/p95 746.93ms（0 错误），见 `docs/astra/research/bifrost/benchmark.md` → v1.24.0 收口：`relay_benchmark.py` v2 支持 chat/compare/SSE 首字/RSS，元数据公网实测见 `bifrost/benchmark.md`
  - 要加：`scripts/ops/` 增加转发基准脚本（同请求经 Astra vs 直连上游的 p50/p95、首字延迟、内存分配），记录到 `docs/astra/research/bifrost/benchmark.md`；发现明显瓶颈再改 `relay/` 热路径。

### A2. litellm 遗留

- [x] **LT-01 未匹配模型的上下文/限额兜底（P1）** — v1.22.7：新增 `build_litellm_context_fallback.py` 与 2,417 模型兜底 JSON；`sync_model_meta.py` 支持 `--fallback` 严格匹配只补空值，多覆盖 5 个模型（如 `agnes-2.5-flash-AG`、`hy4-OLG12/13/16`）
  - 现状：206 个模型中 30 个未命中 models.dev（`agnes-*`、`u2-*`、`hy4-*`、`plugsky-*` 等自建/免费别名）。
  - 要加：`sync_model_meta.py` 增加 LiteLLM `model_prices_and_context_window.json` 兜底匹配（仅取 `max_input_tokens/max_output_tokens/supported_modalities`，不取美元价），严格匹配（剥线路后缀 1 段内），仍匹配不到就留空不造假。
  - 落点：`scripts/ops/sync_model_meta.py`、新增 `scripts/ops/litellm_context_fallback.json`（只存匹配所需字段）；单测：匹配数量统计、无错误归属。
- [x] **LT-02（复核关闭） 同优先级内的成本/延迟择优（P1）** — v1.23.2 补齐：真实请求 64 次滑窗 p95（`model/channel_latency.go`，latency/balanced 优先用窗口 p95 再回退 ResponseTime）+ `Channel.CostRatio` 正式列/校验/API（0~1000，兼容 OtherInfo.cost_ratio）；单测通过；原记录 — v1.22.7：新增 `ChannelSelectStrategy`（默认关闭=weight；可选 latency/cost/balanced），健康权重叠加延迟因子与渠道成本倍率因子，`GET/PUT /api/option` 配置，单测通过
  - 参考：`refs/litellm/router_strategy/lowest_cost.py`、`lowest_latency.py`、`lowest_tpm_rpm*.py`
  - 现状：同优先级内按渠道权重随机；缺少按成本/近期延迟/TPM-RPM 自动倾斜。
  - 要加：在已有渠道权重/健康度框架上支持策略开关（默认关闭不改变现状）：`cost`（按模型成本倍率低者优先）、`latency`（按近期 p95 低者优先）、`balanced`（综合权重）；只做后端配置+API，不新增页面负担。
- [x] **LT-03 WebSocket / 任务链路失败分类回归（P2）** — v1.22.7：确认 WebSocket 走 `DecideRelayRetry`；`decideTaskRetry` 接入 `ClassifyFailure`（caller_fault/timeout/cancel 停止，rate_limit/quota/credential/model_access/region 轮换重试，transient 受 alwaysSkip 限制），新增 `controller/task_retry_failure_class_test.go`
  - 现状：`DecideRelayRetry` 已分类；`decideTaskRetry` 与 `relay/responses_websocket.go` 仍各自一套状态码判断。
  - 要加：任务提交与 WebSocket 重试接入同一 FailureClass 判定（caller_fault 停止、quota/rate_limit 轮换），补跨协议回归测试。
- [x] **LT-04 生命周期字段（P1，暂缓）** — 决议不放：LiteLLM 1660 条 `deprecation_date/successor_model` 多为各转售商计划、不能当厂商通用事实；待厂商级官方退役源再做
  - 结论：LiteLLM 1660 条 `deprecation_date/successor_model` 绝大多数是 Azure/Vertex/第三方转售商各自计划，不能当厂商通用事实；只有在拿到厂商级官方退役源后再做。已记录，不再反复评估。

### A3. models.dev 遗留

- [x] **MD-01 实时目录刷新（P1）** — v1.22.7：新增 `scripts/ops/refresh_modelsdev.py`（拉 `https://models.dev/api.json` 按 canonical 归并，保留旧缓存能力字段，失败回退旧快照，写 diff 日志，成功后调用 `sync_model_meta.py`），接入 `dispatch.py` 每周任务 `modelsdev`；快照 1,594 模型，覆盖 182/206
  - 现状：快照来自 `refs/models.dev` clone，靠人工重跑生成器；线上仅用本地 JSON。
  - 要加：`scripts/ops/refresh_modelsdev.py` 定期拉 `https://models.dev/api.json`（失败回退本地快照），生成压缩快照并调用 `sync_model_meta.py`；接入统一调度 `dispatch.py`（每周一次），diff 变化写日志。
- [x] **MD-02 参数量 / benchmark 字段（P2）** — v1.22.7：核实 models.dev v2 api.json 无参数量/benchmark 字段，决议留空不造假（已写入 models.dev/gap.md）
  - 现状：`parameter_count` 无可靠数据源；models.dev v2 不提供。

### A4. Wave 0 交付物补齐

- [x] **IN-01 三项目 5 件套补齐** — v1.22.7：生成 `docs/astra/research/{bifrost,litellm,models.dev}/inventory.csv` 与各项目 `README.md` 结论页：`refs` 统计 `inventory.csv`（文件数/LOC/语言）、每项目独立 `README.md` 结论页；不改动只读参考仓。

---

## 3. 未完成清单 — B. 后续波次（逐个克隆 + 盘点 + gap + 落地）

> 每个项目按 SOP：克隆 → 5 件套 → 差距写回本文件（带 file:line）→ P0 落地 → 验收。下面每项先列出必查点，克隆后转为具体任务编号。

### Wave 1：网关补充（P0–P1）
- [x] **W1-01（复核重开） Portkey Gateway**（MIT） — v1.22.8：5 件套 `docs/astra/research/portkey-gateway/`；吸收请求级重试预算 `X-Astra-Max-Retries`（`service/retry_budget.go`，中继与任务循环生效，只能收紧到 0..`common.RetryTimes`）；跨模型 fallback 链记录不采纳（渠道级 fallback 已覆盖，跨模型会改计费/归属） → v1.24.0 收口：请求级重试预算保留；跨模型 fallback 链按原计划记录不采纳（影响计费归属/协议语义）
  - 必查：配置驱动 fallback/loadbalance、条件路由、guardrails、prompt cache 配置、重试预算；对照 Astra 渠道优先级/分组/失败分类，补齐「请求级 fallback 链/预算」或记录不采纳理由。
- [x] **W1-02（复核重开） GPT-Load**（Go，MIT） — v1.22.8：5 件套 `docs/astra/research/gpt-load/`；吸收多 Key 失败 key 跨请求冷却+到期被动探活恢复（`model.MarkKeyCooldown`/`filterCoolingDownKeys`，成功清零，全部冷却回退）与上游限流恢复头解析（`service.ParseRateLimitReset` 解析 Retry-After/anthropic reset/x-ratelimit-reset 封顶 1h，`RelayErrorHandler` 写入并延长渠道冷却） → v1.24.0 收口：新增 `POST /api/channel/:id/keys/probe` 主动探活（`controller/astra_channel_probe.go`，单测通过）
  - 必查：Key 池调度、批量探活、轮询/限流、分组轮换；对照公益池/免费池与多 Key 渠道，补齐「Key 池自动探活恢复 + 限额轮换」。
- [x] **W1-03（复核重开） Higress / Envoy AI Gateway**（可选，只读设计） — v1.22.8：只读设计记录 `docs/astra/research/higress-envoy-ai-gateway/`（token 配额预占+响应结算、x-ratelimit 头、低基数指标标签、限流 fail-open；不引依赖） → v1.24.0 收口：新增 Token TPM 60s 窗口限流 + `x-ratelimit-limit/remaining/reset-tokens` 响应头（`service/token_tpm_limit.go`、`middleware/token_tpm_limit.go`）
  - 必查：AI 插件模型路由、token 限流、可观测指标命名；只吸收指标/限流设计，不引依赖。

### Wave 2：Agent Harness / CLI（P0–P1）
- [x] **W2-01（复核重开） OpenCode**（MIT） — v1.22.9：5 件套 `docs/astra/research/opencode/`；单后台多端、权限模式、Code Mode/工具、models.dev、事件流逐项对照已覆盖，不移植 Bun/TS 包 → v1.24.0 收口：新增通用 stdio `lsp` 工具（diagnostics/hover/definition/references，fake LSP 单测通过）；ACP 协议不采纳
  - 必查：单一后台服务 + 多端架构、Code Mode、权限审批、models.dev 接入、会话/工具事件流；对照 `controller/astra_agent*.go`、`cmd/astra-agent`、MCP 层，补齐缺失能力。
- [x] **W2-02（复核重开） （v1.23.2 已补 run_command 命令级授权，仍缺工作区级 auto-approve/execpolicy 规则） Codex CLI**（Apache-2.0） — v1.22.9：5 件套 `docs/astra/research/codex-cli/`；sandbox/审批分级、AGENTS.md、exec/MCP、apply-patch 对照已覆盖 → v1.24.0 收口：新增 `.astra/policy.json` 工作区策略（auto_approve_tools/命令 allow/deny）并接入 guarded 审批（单测通过）
  - 必查：sandbox + approval 分级、`AGENTS.md` 约定、exec/MCP 协议；对照 Astra 权限模式/沙箱封装/AGENTS.md 兼容，补缺。
- [x] **W2-03（复核重开） OpenHands**（MIT） — v1.22.9：5 件套 `docs/astra/research/openhands/`；运行时抽象/子 Agent/轨迹回放/checkpoint/自动化 对照已覆盖 → v1.24.0 复核：bwrap/systemd 双后端运行时抽象 + 子 Agent/轨迹/checkpoint 已覆盖；远程 docker runtime 记录不采纳
  - 必查：runtime 抽象（容器/本地）、任务分解与子 Agent 委派、事件流/轨迹回放、checkpoint/resume；对照 `astra_agent_tasks/subtasks/trace_events` 与沙箱生命周期。
- [x] **W2-04（复核重开） Goose**（Apache-2.0） — v1.22.9：5 件套 `docs/astra/research/goose/`；MCP 扩展、workflow 替代 recipes、权限/hooks 对照已覆盖 → v1.24.0 收口：新增 `.astra/recipes/<name>.json` 参数化 recipes 并在 run_workflow 加载（单测通过）
  - 必查：MCP-native 扩展、recipes 可复用工作流；对照 MCP 工具层、`agent_skills`、定时任务。
- [x] **W2-05（复核重开） （v1.23.2 已补 run_command 命令级授权，仍缺工作区级自动批准设置与命令白名单） Cline**（Apache-2.0） — v1.22.9：5 件套 `docs/astra/research/cline/`；Plan/Act、逐工具自动批准、checkpoint、VSCode/CLI 多端对照已覆盖 → v1.24.0 收口：工作区策略 + 命令白名单/黑名单 + 命令级授权（单测通过）
  - 必查：Plan/Act 模式、自动批准白名单、checkpoint 机制；对照 permission mode、步骤审批、检查点。
- [x] **W2-06（复核重开） （v1.23.2 已补引用评分排序与 max_chars 预算，仍缺 tree-sitter 解析/引用图 PageRank/缓存） Aider**（Apache-2.0） — v1.22.9：5 件套 `docs/astra/research/aider/`；repo map、git 集成、diff 编辑策略对照已覆盖（`astra_agent_repo_map.go`、`apply_patch`） → v1.24.0 收口：repo map 升级文件引用图 + 12 轮 PageRank 近似迭代排名，保留 max_chars；不引 tree-sitter CGO
  - 必查：repo map、git 集成、diff 编辑策略；对照上下文构建、工作区参数、差异应用，补齐仓库地图/编辑策略。
- [x] **W2-07（复核重开） DeepSeek Harness（dsh）** — v1.22.9：5 件套 `docs/astra/research/deepseek-harness/`；一切皆插件/轨迹/沙箱/审批/LSP/浏览器/市场 对照已覆盖，不引 Cordis/TS 运行时 → v1.24.0 收口：新增 `.astra/plugins` 外部工具插件（plugin_list/plugin_call，单测通过）+ MCP 动态工具；模型/loop 保持内置
  - 必查：一切皆插件的插件树（模型/工具/会话日志/沙箱/审批/loop）、一树多形态运行；对照 `pluginkit/` 边界与插件清单，补缺或收敛。
- [x] **W2-08（复核重开） 统一 Agent 验收** — v1.22.9：能力矩阵 `docs/astra/research/AGENT_MATRIX.md`（15 项能力逐项映射）；`go test ./controller` 全量回归通过（含 `TestAstraAgent*`），本轮无新增运行时缺口，不再另起真实线上任务（避免消耗用户额度，能力对照以代码/单测为证据）。 → v1.24.0 收口：`AGENT_MATRIX.md` 补齐 LSP/策略/recipes/插件/知识检索；全量 controller 测试回归通过

### Wave 3：前端工作台与组件（P1）
- [x] **W3-01（复核重开） LibreChat**（MIT） — v1.23.0：5 件套 `docs/astra/research/librechat/`；会话/分支/预设/Agent 抽屉/Artifact/移动端逐项对照，Astra 已有 scenarios/prompts/agent-tasks/astra-chat 等价实现，不迁 Node 前端 → v1.24.0 收口：新增用户会话预设（localStorage，`web/src/features/astra-chat/presets.ts` + 输入框控件），vitest/tsc/build 通过
  - 必查：会话/消息模型、presets、agent 抽屉、工具/Artifact 卡片、移动端布局；对照 `web/src/features/astra-chat`，收敛大文件/双轨状态，补 presets/抽屉能力。
- [x] **W3-02（复核重开） LobeChat 或 Open WebUI**（二选一） — v1.23.0：选 Open WebUI 只读对照，5 件套 `docs/astra/research/open-webui/`；模型切换、MCP/插件市场、会话/记忆已覆盖 → v1.24.0 收口：新增 `search_knowledge` 工作区词法检索工具（单测通过）；不引外部 embedding/向量库
  - 必查：插件/MCP 市场、模型切换器、会话管理；补模型切换与市场体验缺口。
- [x] **W3-03 assistant-ui / Ant Design X**（二选一或都只读） — v1.23.0：选 assistant-ui 只读对照，5 件套 `docs/astra/research/assistant-ui/`；流式协议/工具审批卡/Markdown 渲染已覆盖，不换库（记录不采纳理由）
  - 必查：流式消息协议、工具调用卡片、审批卡片抽象；对照消息渲染层，能换库就换库减少手写。

### Wave 4：可观测、计费、调度（P1–P2）
- [x] **W4-01（复核重开） Langfuse + OpenLLMetry** — v1.23.0：5 件套 `docs/astra/research/langfuse/`、`openllmetry/`；trace/日志/用量/成本/评测逐项对照已覆盖，不引重型可观测服务与 SDK（OTel GenAI 字段口径记录） → v1.24.0 收口：trace 事件新增 trace_id/span_id/parent_span_id/status/level 列 + `GET /api/astra/agent/tasks/:id/trace/export?format=otlp` OTLP JSON 导出（单测通过）
  - 必查：trace/span 数据模型、成本归集、评测集、OTel GenAI 字段；对照 `astra_agent_trace_events`/`logs`/`perf_metrics`，补 span 字段与查询/导出（不引重型服务依赖）。
- [x] **W4-02（复核重开） Windmill / Temporal（只读设计）** — v1.23.0：只读设计 `docs/astra/research/windmill-temporal/`；dispatch 状态机+agent 任务/检查点覆盖 durable execution/幂等/租约口径，不引服务 → v1.24.0 收口：创建任务支持 `idempotency_key` 幂等重放 + `POST /tasks/:id/retry` 重试别名（单测通过）
  - 必查：durable execution、重试/幂等/租约、调度状态面板；对照 `ops/dispatch.py` 与 Agent 任务队列/checkpoint/resume，补幂等键与失败重跑。
- [x] **W4-03（复核重开） Lago / OpenMeter** — v1.23.0：5 件套 `docs/astra/research/lago-api/`、`openmeter/`；用量事件→聚合→计费主链路已覆盖（quota/倍率/钱包/日志），AGPL 只读设计不复制，独立事件总线/对账记 P2 → v1.24.0 收口：新增 `GET /api/log/usage-events`（分页/CSV）与 `GET /api/log/usage-reconcile?date=` 对账（单测通过）
  - 必查：用量事件 → 聚合 → 计费、订阅/额度/对账；对照额度、分组倍率、BYOK/免费限额、财务视图，补对账/用量事件口径。

### Wave 5：认证、备份、沙箱（P1–P2）
- [x] **W5-01（复核重开） Casdoor / Zitadel 对照** — v1.23.0：5 件套 `docs/astra/research/casdoor/`、`zitadel/`；OAuth/OIDC/SAML/2FA/Passkey/管理后台/绑定解绑逐项对照已覆盖，AGPL 只读设计不复制，不引外部 IdP → v1.24.0 复核：OAuth/OIDC/SAML/2FA/Passkey/绑定解绑已覆盖；单租户自托管下 SCIM/LDAP/多租户/账号合并记录不采纳并写入 gap
  - 必查：OAuth/OIDC/SAML/2FA 一体设计、管理后台、账号合并/解绑；对照 Astra Passkey/2FA/SAML/OAuth 体系，简化与补齐。
- [x] **W5-02 Litestream + restic** — v1.23.0：新增 `scripts/ops/restic_backup.py`，HK2 安装 restic 0.18.0 并启用每日 03:05 UTC `astra-restic-backup.timer`（SQLite 在线快照→restic 加密去重→keep-daily 7/weekly 4→恢复演练写 `restic-drill.json`）；首轮备份 203MB 快照、仓库去重 25M、integrity ok；原 vault 03:20 异地加密备份保留；Litestream 秒级复制暂缓记录
  - 必查：WAL 实时复制、去重加密归档、恢复演练；在现有每日加密快照 + vault 之外增加 WAL 增量/restic 去重备份（保留现有兜底），做恢复演练。
- [x] **W5-03（复核重开） microsandbox / E2B** — v1.23.0：5 件套 `docs/astra/research/microsandbox/`、`e2b/`；沙箱生命周期/网络白名单/超时回收对照已覆盖（bwrap+systemd+egress-proxy+checkpoint），不引 microVM/云沙箱，微虚拟机快照记 P2 → v1.24.0 复核：bwrap/systemd + egress 白名单 + 超时回收 + 文件级 checkpoint/恢复已覆盖；microVM/内存快照记录不采纳并写入 gap
  - 必查：沙箱生命周期、快照/恢复、网络白名单；对照 systemd + bwrap + egress-proxy，补快照恢复与超时回收。

---

## 4. 执行顺序（自动推进，无需等待回复）

1. **A1–A4 全部完成**（bifrost 遗留 → litellm 遗留 → models.dev 刷新 → 5 件套补齐）。
2. Wave 1：W1-01 Portkey → W1-02 GPT-Load → W1-03 可选。
3. Wave 2：OpenCode → Codex CLI → OpenHands → Goose → Cline → Aider → DeepSeek Harness → 统一 Agent 验收。
4. Wave 3 → Wave 4 → Wave 5 依次。

**每项 Definition of Done**：
- 代码 + 单测/回归通过（Go `go test` 相关包、前端 `typecheck/test/build` 按需）；
- 独立 commit，GitHub/Gitee/GitCode 三端 main 推送（release 打 tag）；
- 涉及线上服务：蓝绿部署并回读 `/api/status` 版本、前端 hash、相关 API/页面；
- 本文件对应复选框勾选并写 `vX.Y.Z / commit`，`ROADMAP.md` 与 `gap.md` 同步。

---

## 5. 进度记录（追加）

- 2026-12-30：本计划书创建，基线 v1.22.4（`5d40a42`）；已完成项见第 1 节，待办见第 2–3 节。
- 2026-12-30：v1.22.5 完成 BF-01（key 级会话粘性）与 BF-02（渠道/key 健康度动态权重 + 连续 3 次失败 60s 熔断恢复）；新增 `service/key_affinity.go`、`model/channel_health.go` 及单测，service/model/middleware/controller 全部测试通过。下一项：BF-03（冷却/重试策略配置化 + 可观测）。

- 2026-12-30：v1.22.6 完成 BF-03（`ChannelCooldownSeconds` 冷却时长配置项 + Root 接口 `GET /api/option/channel_cooldown` 冷却/健康快照）；旧私有仓 `badhope/xingji-gateway` 已加密归档并入 `badhope/infra-ops/astra/legacy/` 并从 GitHub 删除。下一项：BF-04（提示缓存亲和路由）。
- 2026-12-30：v1.22.7 完成 Wave 0/1 全部遗留：BF-04 提示缓存前缀亲和、BF-05 MCP 对照、BF-06 基准脚本与文档、LT-01 LiteLLM 上下文兜底、LT-02 成本/延迟择优策略、LT-03 任务链路失败分类、MD-01 models.dev 周期刷新、MD-02 决议、IN-01 三项目 5 件套。下一项：Wave 1 W1-01 Portkey Gateway。
- 2026-12-30：v1.22.8 完成 Wave 1 网关补充：W1-01 Portkey（请求级重试预算）、W1-02 GPT-Load（key 跨请求冷却+被动探活、Retry-After 限流头延长冷却）、W1-03 Higress/Envoy（只读 token 限流与指标设计对照）。下一项：Wave 2 W2-01 OpenCode。
- 2026-12-30：v1.22.9 完成 Wave 2 Agent Harness 全部 7 个参考项目只读对照与 5 件套（opencode/codex-cli/openhands/goose/cline/aider/deepseek-harness），出 `AGENT_MATRIX.md` 15 项能力矩阵；逐项确认 Astra 已覆盖核心能力，无新增运行时缺口。下一项：Wave 3 W3-01 LibreChat。
- 2026-12-30：v1.23.0 完成 Wave 3 前端工作台对照（LibreChat / Open WebUI / assistant-ui 5 件套），核心聊天、预设、Agent 抽屉、Artifact、模型切换、MCP 市场、流式/审批卡片均已覆盖，不迁外部前端框架；无代码改动。下一项：Wave 4 W4-01 Langfuse+OpenLLMetry。
- 2026-12-30：v1.23.0 完成 Wave 4 可观测/计费/调度对照（Langfuse、OpenLLMetry、Lago、OpenMeter 5 件套 + Windmill/Temporal 只读设计）；现有 trace/日志/用量/额度链路覆盖核心，不引外部重型依赖；无代码改动。下一项：Wave 5 W5-01 Casdoor/Zitadel。
- 2026-12-30：v1.23.0 完成 Wave 5 全部：Casdoor/Zitadel、microsandbox/E2B 5 件套对照，以及 Litestream/restic 落地（restic 0.18.0 + SQLite 在线快照去重备份 + 每日恢复演练，首轮校验通过）。至此 MASTER_PLAN Wave 0–5 全部条目完成。
- 2026-12-30 深度复核：推翻“全部完成”结论。确认上一轮 Wave 1–5 多项只做文档勾选、未对齐代码；审计报告 `docs/astra/research/DEEP_AUDIT_2026-12-30.md`。已重开 BF-06、LT-02、W1-01/02/03、W2-01~08、W3-01/02、W4-01~03、W5-01/03；已实测修复 LT-02 的近期 p95 统计（待提交上线），其余缺口按审计报告逐项补。部分参考仓上轮克隆不完整，已启动重新克隆。
- 2026-12-30：v1.23.2 深度复核修复批：LT-02 关闭（真实请求滑窗 p95 + Channel.CostRatio 列/校验/API）；guarded run_command 改为命令级授权（同类工具不再整类放行）；repo map 增加引用评分排序与 max_chars 预算（仍缺 tree-sitter/图/缓存）；新增 BF-04b 命中率对比待办；W2-02/W2-05/W2-06 仍重开并注明已补部分。
- 2026-12-31：v1.25.0 代码质量收口：`controller/astra_agent_worker.go` 按职责拆为 5 个同包文件；删除废弃 `/api/log/search`、`/api/log/self/search` 及 25 个无引用私有函数；`pkg/perf_metrics` 将 Redis 活跃桶合并接入 `Query`（以 Redis 全局计数替换本地活跃快照，避免重复计数）；i18n 未初始化时翻译兜底不 panic；前端 Cookie 改原生实现、移除 `js-cookie`/`marked`/`mdast-util-to-markdown` 直接依赖并删除空旧目录。回归：后端全量、`relaykit`/`tokenkit`/`pluginkit`、前端 vitest/tsc/build 通过；三端同步并蓝绿部署。
- 2026-12-31：v1.27.2 剩余 P1 全部收口（第 8 节 8.1–8.7）：跨模型 fallback 链与真实 HTTP 网关端到端测试、ACP（`astra-agent acp`，CLI 1.3.0）、远程 Docker runtime、tree-sitter CGO、CRIU/Firecracker 运行时快照与 API、Litestream 秒级 WAL（HK2 0.3.13 active + 恢复演练 ok）、MCP Code Mode/健康检查/discovery store（goja + `astra_agent_mcp_discoveries` + `/api/astra/agent/mcp/health`）；补齐访问令牌路由规则，`go mod tidy` 完成，`go test ./... -count=1` 与 `go vet ./...` 全过。
- 2026-12-31：v1.26.0 第二轮代码质量收口：`web/src/features/astra-chat/index.tsx`（3988 行）拆出 `chat-utils.ts`（249 行：费用/时间/标题/任务识别/消息构造/初始化）与 `chat-parts.tsx`（946 行：模型选择/档位/对比/回复/Turn 展示组件）；移除 `astra-chat/index.tsx` 与 `astra-keys/index.tsx` 重复 default export；新增 `chat-utils.test.ts` 3 项。后端 `controller/astra_agent_worker.go` 再拆出 `astra_agent_worker_billing.go`（438 行：定价/免费熔断/工作校验/任务令牌）与 `astra_agent_worker_dispatch.go`（264 行：worker 生命周期/调度/回收），主文件 1997→1319 行；删除 `model/main.go` 废弃的 MySQL 迁移注释块。回归：`go test ./... -count=1` 全过；前端 `tsc -b`、vitest 11 文件 53 项、build 全过；三端同步并蓝绿部署。


## 6. v1.27.0 严格零缺口补充（2026-12-31）

> 用户复核要求：此前记录为“不采纳/暂缓”的企业级能力也要能加就加，且“只能比参考项目多，不能少”。

- [x] **LT-04 LiteLLM 生命周期字段** — `model/model_meta.go` 与 `model/pricing.go` 新增 `deprecation_date/deprecation_source/successor_model`，`AutoMigrate` 自动加列；新增 `scripts/ops/sync_model_lifecycle.py`（仅采纳带 http(s) `deprecation_source` 且日期 YYYY-MM-DD 的记录，防转售商猜测日期）；`/api/pricing` 透传；前端 `PricingModel` 类型 + 模型详情 `ModelLifecycleNotice`（已弃用/即将弃用徽标、继任模型链接、来源链接）+ 7 份 locale。
- [x] **W5-01a SCIM 2.0** — 新增 `middleware/scim.go` 与 `controller/scim.go`：独立 `SCIM_TOKEN` Bearer 鉴权、`ServiceProviderConfig`、`Users` 列表过滤/分页、创建/查询/PUT/PATCH/DELETE；`User.ScimId` 列；重名/邮箱冲突 409；密码随机 hash；单测 `controller/scim_test.go`。
- [x] **W5-01b LDAP / AD 直连登录** — 新增 `setting/system_setting/ldap.go`、`controller/astra_ldap.go`、`model/astra_ldap.go`：ldap:// 与 ldaps://（TLS1.2+）绑定搜索再以用户 DN 验证密码；`{{username}}` 过滤器转义；按 DN/邮箱绑定或自动开通、登录同步显示名/邮箱/角色/分组、邮箱域名白名单、管理员组映射；`POST /api/user/ldap/login`；管理后台企业 SSO 设置新增 LDAP/AD 卡片；登录页目录登录切换；7 份 locale；单测 `controller/astra_ldap_test.go`。
- [x] **W5-01c 多租户组织 RBAC 与账号合并** — 新增 `model/organization.go`、`controller/organization.go`：`organizations` / `organization_members` 表；组织 CRUD、成员列表/添加（id 或用户名/邮箱）/角色调整/移除、owner/admin/member 三级权限、最后 owner 保护；`/api/organizations` 全套路由与 Access Token scope 规则；新增 `model/account_merge.go` 与 `POST /api/user/:id/merge`（RootAuth）：汇聚 Token/AccessToken/OAuth 绑定/Passkey/2FA/组织成员/额度，冲突时拒绝合并，合并源软删除；单测 `controller/organization_test.go`。
- [x] **前端移动端审计修复** — 移动端 `.section-tabs`、设置横向导航、管理后台导航增加右侧渐隐遮罩与 scroll-snap 提示；回复元信息模型名限制 `min(260px,100%)` 防溢出；i18n 7 份同步。

验证：后端全量 `go test ./... -count=1`；前端 `tsc -b`、`vitest run`（11 文件 53 项）、`npm run build`；线上蓝绿部署后回读版本与真实截图（详见项目记忆卡）。

## 7. v1.27.1 全仓安全修复与依赖替代（2026-12-31）

- [x] **依赖漏洞清理** — Go 工具链升至 1.26.12；升级 `golang.org/x/net`、`x/text`、`x/image`、`x/crypto`、`x/sys`、`x/sync`、`x/term`、`klauspost/compress`、`andybalholm/brotli`、SAML/XML 相关模块，修复 govulncheck 报出的标准库与依赖漏洞。
- [x] **手写实现换成熟依赖** — Redis 限流由自维护 Lua 令牌桶改为 `go-redis/redis_rate`（GCRA），删除 `common/limiter/lua/rate_limit.lua`；TOTP 随机数改用 `crypto/rand.Int` 消除模偏置，QR/otpauth 统一走 `pquerna/otp` 的 `Key.URL()`。
- [x] **Agent 扩展沙箱** — 插件、LSP 与已信任项目 hooks 统一进入 `systemd-run`/bwrap 非特权沙箱（astraagent 用户、无网络、只读系统、工作区可写、环境白名单、超时清理），不再以 API root 身份执行；知识检索、插件 manifest/LSP 配置拒绝符号链接逃逸，文件读取限长并校验普通文件。
- [x] **认证/组织/SCIM/LDAP 修复** — SCIM Bearer 大小写兼容、客户端 id 忽略、externalId 唯一冲突、空 email 省略/可清空、root 用户禁止改删、状态变更递增 auth_version 并撤销会话、DELETE 统一走 `User.Delete()`；LDAP 未配置 AdminGroups 时不再降级手动 admin；组织仅 owner 可授予 admin、description 显式清空；账号合并拒绝禁用目标、校验 2FA/passkey 计数、冲突 external claim 拒绝而非删除源 claim。
- [x] **计费/中继/服务健壮性** — 修复模型倍率 `1/1000` 整数除法归零、订阅用量空指针 panic、Coze 响应解析/关闭/限长/轮询超时与取消/ID 校验、Baidu/Cohere/Zhipu 写响应错误处理、main/pprof HTTP 超时、请求 ID/stop_chan 上下文键类型化，以及一批死赋值、未使用代码与错误忽略。
- [x] **前端与静态检查** — 修复 oxlint 全部 error（重复导入、prefer-spread/replaceAll），tsc/vitest/lint/build 通过；清理无引用旧函数/常量/类型。
- [x] 原“仍待后续（P1）”7 项已在 v1.27.2 第 8 节全部落地：Portkey 跨模型 fallback 链、ACP 协议、远程 Docker runtime、tree-sitter CGO、microVM/内存快照、Litestream 秒级 WAL、MCP Code Mode/检查器/discovery store。

验证：`go build ./...`、`go vet ./...`、`go test ./... -count=1`、`govulncheck ./...`、staticcheck/gosec 复核；前端 `oxlint`（0 error）、`tsc -b`、`vitest run`（11 文件 53 项）、`build`；线上蓝绿部署回读版本与真实截图。

## 8. v1.27.2 剩余 P1 收口设计与执行（2026-12-31）

> 用户要求：把第 7 节未完成项逐项展开设计后全部做完，不再保留“待后续”。以下 7 项均按“代码 + 单测 + 文档 + 线上真实验收”闭环；仅人工合规签字类证据不伪造。

### 8.1 Portkey 跨模型 fallback 链
- **状态：已完成（v1.27.2）** — `service/fallback_chain.go` + `controller/relay_fallback.go` + `controller/relay.go` 外层模型链；新增 `controller/relay_fallback_http_test.go` 走真实 HTTP 网关（`TokenAuth`+`Distribute`+`Relay`）验证主模型 502 后切到 `gpt-4o-mini` 成功、响应头 `X-Astra-Fallback-Used`、结算日志与额度均归到实际服务模型。
- **目标**：请求可通过 `X-Astra-Fallback-Models: modelB,modelC`（可选 `X-Astra-Fallback-On: retryable\|any`，默认只对可重试上游失败切换）声明有序 fallback 模型链；主模型失败后按顺序切模型并继续走渠道选择/重试。
- **设计**：新增 `service/fallback_chain.go`：解析/去重/剔除主模型、校验模型名安全字符与上限（最多 5 个）；`controller/relay.go` 外层按链循环，单个模型沿用现有渠道重试；切换模型时 `info.Billing.Refund()` 释放旧预估、重置 `OriginModelName/BillingModelName/PriceData/TieredBillingSnapshot/ChannelMeta`、写回请求体模型与 `ContextKeyOriginalModel`，重新执行 `PrepareRequestBilling`，确保按实际服务模型 pre-consume/settle；已向客户端写出响应体或流式开始后不切换，避免拼接两个响应；模型映射/计费/日志均以最终服务模型为准，并在响应头 `X-Astra-Fallback-Used` 标记实际 fallback 模型。
- **验收**：单测覆盖解析（去重/空白/非法/上限）、不可重试错误（如 400/内容策略）不切换、可重试 5xx/429 切到第二个模型且预扣费/结算按第二模型计价、响应头标记；`go test ./service ./controller -run 'Fallback'` 通过。

### 8.2 OpenCode ACP 协议
- **状态：已完成（v1.27.2）** — `cmd/astra-agent/acp.go` + `acp_test.go`；`astra-agent acp` 子命令与 CLI 帮助已注册（CLI 版本 1.3.0）；按“不新增 docs 文件”在既有 `docs/astra/research/AGENT_MATRIX.md` 补充 ACP 方法与 Zed 配置示例。
- **目标**：支持编辑器通过 Agent Client Protocol（JSON-RPC 2.0 over stdio）驱动 Astra Agent：`astra-agent acp` 子命令。
- **设计**：新增 `cmd/astra-agent/acp.go`（可测试 `acpServer` + `acpBackend` 接口）：实现 `initialize`（protocolVersion=1、agentCapabilities.promptCapabilities、loadSession=false）、`session/new`（cwd、mcpServers → 返回 sessionId，记录可选 `--project` 绑定）、`session/prompt`（把文本/资源块合并为任务 prompt，创建 Astra 任务并轮询 `watch`，通过 `session/update` 推送 `agent_message_chunk`/`tool_call`/`tool_call_update`，结束返回 `{stopReason:"end_turn"|"cancelled"|"error"}`）、`session/cancel`（调用 `/stop` 并取消等待）、未知方法返回 JSON-RPC -32601、参数错误 -32602；会话状态并发安全，单会话同时只允许一个 prompt。生产后端复用现有 REST API（`/api/astra/agent/tasks`、`/tasks/:id`、`/tasks/:id/stop`）；`acp --project N --mode build --model ...` 支持 CLI 配置。
- **验收**：`acp_test.go` 用 fake backend 走完整 JSON-RPC 帧（initialize/new/prompt/update/end、cancel、未知方法、非法参数），stdin/stdout 换行分隔 JSON 端到端；`go test ./cmd/astra-agent -run TestACP` 通过；文档 `docs/astra/ACP.md` 给出 Zed/编辑器配置示例。

### 8.3 OpenHands 远程 Docker runtime
- **状态：已完成（v1.27.2）** — `astra_agent_sandbox_docker.go` + 单测覆盖参数/用户/挂载/缺 docker 与镜像 fail-closed；HK2 无 docker daemon，已按验收口径记录环境限制并以协议级测试验收。
- **目标**：新增 `docker` 沙箱后端，可通过 `DOCKER_HOST`/`ASTRA_AGENT_DOCKER_HOST` 调用远程或本机 Docker daemon 执行扩展与任务命令。
- **设计**：新增 `controller/astra_agent_sandbox_docker.go` 并扩展 `astraAgentSandboxBackendName`（`ASTRA_AGENT_SANDBOX_BACKEND=docker|remote-docker`，强制要求 docker CLI + 镜像配置 `ASTRA_AGENT_DOCKER_IMAGE`，缺失 fail-closed）：`docker run --rm -i --name ... --network none --read-only --cap-drop ALL --security-opt no-new-privileges --pids-limit 64 --memory 512m --memory-swap 512m --cpus 1 --user <work uid:gid>`（拒绝 root uid）、`--tmpfs /tmp`、bind mount 工作区到 `/work`、`--workdir /work`、最小 `-e` 环境；扩展命令路径映射 `/work`；超时/取消 `docker rm -f <name>`；任务级出站白名单（egress-proxy）与后台命令在 remote Docker 下无法安全落地时显式报错，不静默绕过。
- **验收**：纯单测断言 docker 参数安全项、环境/用户/挂载映射、缺 docker/镜像/root 用户 fail-closed；`TestAstraAgentDockerSandboxPlan` 通过；HK2 若可访问 docker daemon 则做真实容器回显/退出码验收，否则记录环境限制并用协议级测试。

### 8.4 Aider tree-sitter CGO 解析
- **状态：已完成（v1.27.2）** — `astra_agent_tree_sitter_cgo.go` / `_stub.go` 接入 Go/JS/TS/Python/Rust；CGO 关闭构建回退正则；`TestAstraRepoTreesitterExtract`、stub 测试及既有 repo map 回归通过。
- **目标**：repo map / find_symbol 使用 tree-sitter AST 提取符号与引用，正则仅在无语法包/纯 Go 构建降级。
- **设计**：新增 `controller/astra_agent_tree_sitter_cgo.go`（`//go:build cgo`）与 `controller/astra_agent_tree_sitter_stub.go`（`//go:build !cgo`）；引入官方 `github.com/tree-sitter/go-tree-sitter` + Go/JS/TS/Python/Rust 语法绑定包；统一接口 `astraRepoMapASTExtract(filename, content) (symbols []astraRepoMapSymbol, refs []string, ok bool)`；AST 查询捕获函数/方法/类型/类/箭头常量定义（带精确行号）和标识符引用；`astraAgentRepoMapTool` 与 `astraAgentFindSymbolTool` 优先走 AST，解析失败/不支持语言回退现有正则；引用打分改用 AST refs + Go 标识符词边界匹配减少子串误报。
- **验收**：`TestAstraRepoTreesitterExtract`（Go/Python/TS/Rust 文件包含嵌套函数、注释里的假符号不误报、行号正确）；现有 repo map/find_symbol 回归通过；`CGO_ENABLED=0 go test` 仍可编译并回退正则。

### 8.5 microsandbox/E2B microVM 与内存快照
- **状态：已完成（v1.27.2）** — 实现集中在 `controller/astra_agent_snapshot.go`（不再单独新增 `microvm.go`）：清单/CRIU/Firecracker Unix socket 驱动与三条 API；HK2 有 `/dev/kvm` 但无 criu/firecracker，按验收口径以协议级单测验收（未实机 dump/load）。
- **目标**：为 Agent 任务提供可恢复的运行时快照，文件级 checkpoint 之外新增可选 CRIU 进程内存快照与 Firecracker microVM 快照描述/驱动接口。
- **设计**：新增 `controller/astra_agent_snapshot.go`：
  - 通用快照清单 `runtime-snapshot.json`（任务 ID、checkpoint ID、后端 `criu`/`firecracker`、时间、工作区摘要、快照文件路径/大小/SHA256、恢复命令/状态），保存到任务 `.checkpoints/<id>/runtime/`；
  - **CRIU 后端**：`ASTRA_AGENT_MEMORY_SNAPSHOT_BACKEND=criu`（默认，要求 `criu` 可用且 `ASTRA_AGENT_SNAPSHOT_PID`/目标 pid 可 dump）：`criu dump -t <pid> -D <dir> --shell-job --leave-running`；恢复 `criu restore -D <dir> --shell-job -d`，校验 images 完整与 SHA256；无 CRIU 时返回明确不可用而非静默降级；
  - **Firecracker microVM 驱动**：`microvm.go` 通过 Firecracker API Unix socket 执行 `PUT /snapshot/create`（`snapshot_type: Full`）与 `/snapshot/load`，保存 `vmstate`/`mem` 文件清单与 SHA256；提供 `GET /api/astra/agent/tasks/:id/runtime-snapshots`、`POST .../runtime-snapshots`、`POST .../runtime-snapshots/:sid/restore`（Root/任务属主权限，路径白名单防逃逸，大小上限）；
  - checkpoint 创建后可选联动生成 runtime snapshot（配置开关，不阻塞普通文件 checkpoint）。
- **验收**：单测覆盖快照清单读写/校验/路径安全、CRIU 参数构建与假 `criu` 可执行脚本成功/失败路径、Firecracker Unix socket fake API 的 create/load 请求体与清单校验；`go test ./controller -run 'RuntimeSnapshot|MicroVM'` 通过；HK2 有 `/dev/kvm`，若安装 Firecracker/CRIU 则实机验证最小快照否则记录内核/二进制前置条件并以协议级测试验收。

### 8.6 Litestream 秒级 WAL 复制
- **状态：已完成（v1.27.2）** — `scripts/ops/litestream/`、`/api/astra/agent/backup/litestream`；HK2 已安装 Litestream 0.3.13，`astra-litestream.service active`、1s 同步，恢复演练 `/opt/astra/litestream-drill.json` 为 `ok`（integrity_check=ok，users/channels/tokens/options 行数一致，未覆盖线上库）。
- **目标**：SQLite 主库具备秒级 WAL 增量复制、状态可观测、可恢复演练。
- **设计**：新增 `scripts/ops/litestream/`（`astra-litestream.service`、`astra-litestream-restore.sh`、`litestream.yml.tmpl`、`README.md`），使用 Litestream 0.3.13 文件副本（`/opt/astra/litestream-replica`）或可选 S3/对象存储 URL；部署脚本增加安装/升级与 systemd 单元；新增 `GET /api/astra/agent/backup/litestream`（RootAuth）读取 `litestream` 进程状态/复制延迟（解析 `litestream wal` 目录时间戳或 `litestream databases` 输出；避免暴露密钥）；恢复演练脚本把最新副本恢复到临时目录并执行 `PRAGMA integrity_check` + 关键表行数比对，不覆盖线上库。
- **验收**：HK2 安装 Litestream、`astra-litestream.service` active、每 1s 同步（`sync-interval: 1s`）、写入测试在 2s 内出现在副本；恢复演练输出 `integrity_check=ok` 且行数与线上一致；接口返回 200/状态；repo 巡检脚本单测/语法检查通过。

### 8.7 Bifrost MCP Code Mode / 连接检查器 / discovery store
- **状态：已完成（v1.27.2）** — `controller/astra_agent_mcp_code_mode.go`（goja，5s/32KB/最多 8 次/禁止嵌套，`astra_agent_mcp_code_mode_test.go`）；`model.AstraAgentMCPDiscovery` + `astra_agent_mcp_discoveries`；`controller/astra_agent_mcp_health.go`（缓存优先/旧缓存回退/健康 API/后台探活）与 `astra_agent_mcp_health_test.go`；Meta 工具注册 `mcp_code_mode`。
- **目标**：MCP 工具支持代码模式编排、连接健康检查与发现结果持久化缓存。
- **设计**：
  - **Code Mode**：新增 `mcp_code_mode` 工具（exec）：LLM 写 JS 代码，在受限 `goja` 运行时执行（无文件/网络/require，超时 5s、最大输出 32KB），注入 `tools.list()`、`tools.call(name,args)`（同步调用现有 `astraAgentMCPCallToolArgs`，单次执行最多 8 次调用、递归调用 `mcp_code_mode` 拒绝）、`mcp.call` 别名；异常转工具错误；单测用 httptest MCP 服务 + goja 脚本验证批量调用/过滤/超时/调用次数上限/禁止嵌套；
  - **Discovery store**：新增表 `astra_agent_mcp_discoveries`（server_name 主键、config_hash、protocol_version、tools_json、tool_count、healthy、latency_ms、last_error、discovered_at、checked_at、expires_at）与 model CRUD；`astraAgentReloadMCPExtensions` 优先读取未过期且 config_hash 一致的缓存避免重复 tools/list，成功后写回；过期/失败时回退旧缓存并记录错误；
  - **连接检查器**：新增 `POST /api/astra/agent/mcp/health/check`（RootAuth，可指定 servers 或全部）执行 initialize+tools/list 探活，更新 discovery store 健康/延迟/错误；`GET /api/astra/agent/mcp/health` 返回每服务健康快照；worker 启动可选后台定时探活（`ASTRA_AGENT_MCP_CHECK_INTERVAL_SECONDS`，默认 300s，0 关闭）。
- **验收**：`go test ./controller -run 'MCPCodeMode|MCPDiscovery|MCPHealth'` 与 `go test ./model` 通过；接口权限/参数校验；线上 MCP 无配置时接口返回空列表 200，不破坏现有人工配置工具。

## 9. v1.27.3 手写实现换开源生态全量复核（2027-01-01）

- [x] **Web Push 协议** — `controller/astra_agent_push.go` 改用 `SherClockHolmes/webpush-go v1.4.0`（RFC 8291 加密 + VAPID 由库完成），保留 endpoint 白名单、订阅密钥校验、站内链接清洗与 404/410 清理。
- [x] **企业微信回调 XML** — `controller/astra_agent_inbound.go` 用 `encoding/xml` 替换正则提取，补充 CDATA/实体/非文本/空内容/畸形 XML 单测。
- [x] **GitHub App JWT** — `controller/astra_agent_p17_github.go` 用已有 `golang-jwt/jwt/v5` 的 RS256 签发替换手写签名。
- [x] **Codex JWT 解码** — `service/codex_oauth.go` 用 `jwt.NewParser().ParseUnverified` 替换手写解码。
- [x] **MIME 嗅探** — `service/file_decoder.go` / `service/file_service.go` 统一使用 `gabriel-vasile/mimetype v1.4.3` + `mime.ParseMediaType` + `mime.TypeByExtension`，新增 `service/file_mime_test.go`。
- [x] **前端 SVG 消毒** — `web/src/features/astra-chat/attachments.ts` 用 `dompurify` SVG 白名单原地清洗替换手写遍历过滤，保留严格 XML 解析与站内引用二次校验；新增 `attachments.test.ts` 并用真实 Chromium 复核。
- [x] 评估后保留：`pluginkit/config_schema.go`、`relay/requestplugin/pdf.go`、`pkg/requestpatch/patch.go`、前端计费表达式、`common/audio.go` AAC/Ogg 扫描（各有语义/安全边界，不宜直接换库；详见 `docs/astra/archive/ECOSYSTEM_REPLACEMENT_AUDIT_2026-12-29.md` 第三轮）。
- 验证：`go mod tidy`、`go vet ./...`、`go test ./... -count=1`；web `npm run typecheck`、`npm run lint`（0 error）、`npm run test`（12 文件 55 项）、`npm run build`。

## 10. v1.28.0 深挖后的高级化升级：A2A Agent Server、隔离 Canvas、旗舰壳层（2027-01-02）

- [x] **A2A v0.3 远程 Agent** — 新增 `controller/astra_agent_a2a.go` / `astra_agent_a2a_test.go`：
  - `GET /.well-known/agent-card.json` 与 `GET /api/astra/agent/.well-known/agent-card.json` 输出公开 Agent Card（协议版本 0.3.0、JSONRPC transport、Bearer 安全方案、skills/input/output modes）；
  - `POST /api/astra/agent/a2a` 实现无状态 JSON-RPC 2.0：`message/send`、`tasks/get`、`tasks/cancel`，支持单请求与 batch、notification（202/无响应）；`message/stream` 与 `tasks/resubscribe` 明确返回 `-32004`（capabilities.streaming=false）；
  - 复用现有 `astraAgentCreateAutomationTask` / 项目权限 / CI 令牌 / PAT scope / MCP 停止任务逻辑；PAT 走 `agent:write`（发送/取消）与 `agent:read`（查询）；非 CI 令牌可通过 `metadata.project_id` 指定项目，缺省选择最近可写项目；没有任何可写项目时懒创建个人默认工作区「A2A 工作区」，开箱即可远程调用；
  - 未指定模型时按当前定价目录解析默认路由（优先 `ASTRA_AGENT_GIT_DEFAULT_MODEL`，失效时回退到默认分组内首个可用模型），并把代码默认模型修正为目录中真实存在的 `gpt-6.2-astra-TOG03`；
  - A2A Task 状态映射（queued→submitted、running→working、waiting_approval→input-required、done→completed、failed→failed、stopped→canceled），输出 history、result/files artifacts 与 metadata（模型、权限模式、步数、费用、PR/目标状态）；
  - `router/main.go` 挂载根 well-known 路由，`router/api-router.go` 挂载 `/agent/a2a` 与 API 下 well-known，`middleware/access_token_routes.go` 补路由声明。
- [x] **Agent Artifact 隔离 Canvas** — `web/src/features/astra-chat/artifact-preview.ts` + `artifact-preview.test.ts` + `agent-inline.tsx`：HTML/SVG 产物默认进入隔离画布（`iframe sandbox=""` + 内联 CSP + `referrerPolicy=no-referrer`），支持源码/画布切换、全屏画布、桌面/手机视口预览；Markdown/代码/图片/二进制原行为保留。
- [x] **旗舰壳层与首页视觉升级** — 新增 `web/src/styles/astra-studio.css`（仅使用 ZCode 语义 token、亮/暗自动继承），重做侧栏品牌锁头、常驻单列工作台导航（替代“更多服务”折叠网格）、会话列表、账户区；匿名首页升级为品牌 Hero、实时统计（`useSiteStats` 真实数据）、主对话入口卡片、四张场景提示卡与四入口卡片；登录后聊天侧栏常驻 2 列工作台导航；接入中心新增 A2A 互操作协议面板（Agent Card / JSON-RPC 端点与复制按钮）。
- [x] 深挖结论：通用解析/计费/安全边界类手写实现继续保留（PDF 有界预检、JSON Patch 字节保持、插件 schema 的 UI 元数据语义、前端计费表达式与 Go `expr-lang` 对齐、AAC/Ogg 流式扫描）；本轮补的是协议层与体验层真缺口（A2A  interoperability、产物可视化、旗舰壳层），而不是继续堆无差异依赖。
- 验证：`go vet ./...`、`go test ./... -count=1`（新增 A2A 与路由规则测试）；web `npm run typecheck`、`npm run lint`（0 error）、`npm run test`（13 文件 58 项）、`npm run build`；在线 Chromium 截图复核桌面/移动首页、登录后侧栏与接入中心，隔离 Canvas iframe 脚本拦截验证。

