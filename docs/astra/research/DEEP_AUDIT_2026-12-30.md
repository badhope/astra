> 后续状态（v1.27.2，2026-12-31）：本文件是 2026-12-30 的历史审计快照；文中列为“不采纳/缺失”的跨模型 fallback、ACP、远程 Docker、tree-sitter、microVM/内存快照、Litestream WAL、MCP Code Mode 已在 v1.27.2 全部落地，以 `MASTER_PLAN.md` 第 8 节为准。

# Wave 2–5 深度复核：上一轮“全部完成”结论不成立

复核日期：2026-12-30。方法：按参考项目核心代码文件对照 Astra 实际实现，不以“有同名文件/文档勾选”为完成证据；发现的问题重新打开 MASTER_PLAN 对应复选框。

## 一、已确认的硬伤（P0）

| 编号 | 问题 | 参考实现 | Astra 实际 | 结论 |
| --- | --- | --- | --- | --- |
| A-01 | guarded 模式“记住允许”只按工具名放行 | Codex `codex-rs/execpolicy/src/amend.rs:65` 支持命令前缀 allow 规则；Cline `apps/vscode/.../toggleToolAutoApprove.ts` 按 MCP 工具级 auto-approve | `controller/astra_agent_approval.go:61-100` 存 `granted_tools_json` 工具名；`controller/astra_agent_worker.go:2254` 只判断工具类别。批准过一次 `run_command` 后，本任务所有后续命令都免审批，没有命令前缀/正则白名单 | 安全缺口，需补命令级策略 |
| A-02 | `ChannelSelectStrategy=latency` 原本读的是手动测速时间，不是近期 p95 | litellm `router_strategy/lowest_latency.py` 按近期调用延迟统计 | 原实现 `model/channel_health.go:250` 读 `channel.ResponseTime`，该字段只由 `controller/channel-test.go:1020` 手测写入，真实流量不更新 | 已在本轮修复：新增 `model/channel_latency.go` 最近 64 次真实请求窗口 + p95，`RecordPolicyFailure/MarkRequestPolicySuccess` 写入，`latency/balanced` 优先用窗口 p95；待提交/上线验证 |
| A-03 | `cost` 策略缺少可用配置入口 | — | `costSelectionFactor` 只读 `OtherInfo.cost_ratio`（`model/channel_health.go:280`），全仓无 UI/校验/文档入口，管理员只能手改 JSON；无配置时因子恒为 1 | LT-02 只算部分完成（延迟已修，成本配置仍缺） |

## 二、上一轮标“已覆盖”但实际缺失/错误的项目

| 项目 | 上一轮说法 | 实际核对的差异 | 严重度 |
| --- | --- | --- | --- |
| Aider | repo map 已覆盖 | Astra `controller/astra_agent_repo_map.go:20-30` 用正则逐行扫符号、无引用图/PageRank/Token 预算/缓存；Aider `refs/aider/aider/repomap.py:42,368-382,525` 用 tree-sitter 标签 + networkx PageRank + 缓存 | P1 缺失（简化版） |
| OpenCode / DeepSeek Harness | LSP 诊断已覆盖 | Astra `controller/astra_agent_diagnostics.go:33` 明确只做 Go parser/JSON/Python ast/bash -n/node --check 语法检查；无 LSP 客户端、无类型诊断/引用/悬停。opencode `packages/schema/src/lsp-event.ts`、dsh `packages/lsp/` 有完整 LSP | P1 缺失 |
| OpenCode / OpenHands / DSH | 多端已覆盖 | Astra 无 ACP（Agent Client Protocol）入口，只有自有 HTTP/TUI/VSCode；参考项目有 ACP 协议/服务 | P2 缺失 |
| Goose | workflow 替代 recipes 已覆盖 | Astra `astra_agent_orchestration.go:348-440` 只有 3 个硬编码模板（research_report/implement_test/dual_review）+ 最多 6 步内联 DAG；Goose `crates/goose/src/recipe/` 是可持久化 YAML/JSON recipe（title/description/parameters/extensions/subrecipes/retry） | P1 缺失 |
| DeepSeek Harness | 插件体系一一对应 | Astra `pluginkit/README.md` 是异步任务厂商插件（buildSubmitRequest/parseSubmitResponse/parseTaskResult），不是 Agent 工具/模型/循环/沙箱通用插件树；Agent 工具注册表与主循环仍硬编码在 `astra_agent_worker.go`（约 4696 行），仅 MCP 动态工具可插 | P1 缺失 |
| Cline | 自动批准白名单已覆盖 | Astra 只有任务级 Remember（按工具名），无工作区级自动批准设置/命令白名单；Cline 有逐工具/MCP auto-approve 与命令规则 | P1 缺失 |
| OpenHands | 运行时抽象已覆盖 | Astra 沙箱只有本机 systemd/bubblewrap（`astra_agent_sandbox_container.go`），无 runtime 抽象/容器/远程 runtime；OpenHands `src/api/backend-registry` 等有多 runtime | P2 缺失 |
| LibreChat | 预设已覆盖（等价模板） | Astra `web/src/features/astra-chat/scenarios.ts` 只有 6 个硬编码场景，`grep preset` 无结果；没有用户可保存/切换的 preset（模型/system prompt/参数绑定） | P1 缺失 |
| Open WebUI | 模型切换、会话、市场已覆盖 | Astra 无知识库/向量检索（RAG）模块；Open WebUI `backend/open_webui/routers/knowledge.py` + `retrieval/{loaders,models,vector}` 完整 | P1 缺失 |
| assistant-ui | 流式/审批卡已覆盖 | Astra 自有 `stream.ts`/审批组件覆盖基础，但参考的 `react-a2a`/`react-ag-ui`/generative UI/ACP 协议未实现；属“不换库”决策，不应写成能力全对齐 | P2 未采纳项 |
| Langfuse / OpenLLMetry | trace/日志/用量/评测已覆盖 | `model/astra_agent_task.go:1066` 的 `AstraAgentTraceEvent` 只有 id/task_id/kind/payload_json/duration_ms：无 trace_id/span_id/parent_span_id/status/level、无结构化 model/usage/cost 字段、无 span 树查询/OTel GenAI 导出；`cmd/astra-agent-eval` 是冒烟任务执行器，不是 Langfuse 的 dataset/prompt/eval 体系 | P1 缺失 |
| Lago / OpenMeter | 用量事件→聚合→计费已覆盖 | Astra 是请求时 quota 实时扣减，无标准用量事件流、幂等键、窗口聚合、离线对账/账单；`analysis.md` 里已写“独立事件总线与离线对账记 P2”，却仍勾了完成 | P1 缺失/未落地 |
| Casdoor / Zitadel | OAuth/OIDC/SAML/2FA/管理后台全覆盖 | Astra 有 OAuth 客户端、SAML SP、Passkey、TOTP 与绑定页；但无 SCIM/LDAP、无账号合并（grep merge account 无结果）、无多租户组织/项目/RBAC（`model/user.go` 仅 Role int admin/common） | P1 缺失（企业能力） |
| microsandbox / E2B | 沙箱生命周期/快照已覆盖 | Astra 只有 bwrap/systemd 进程沙箱+文件级 checkpoint，无 microVM/内存快照/远程沙箱 API；快照恢复与超时回收只覆盖工作区文件，不覆盖运行进程状态 | P2 未实现（文档里也写 P2） |
| Portkey Gateway | 请求级 fallback 链不采纳 | 参考有 target fallback 链；Astra 仅多渠道同模型 fallback。不采纳是决策，但“能力只能多不能少”口径下应保持未完成/待实现，不能勾完成 | P1 未实现 |
| GPT-Load | 已覆盖 | 缺少显式单 key 探活/恢复 API（`refs/gpt-load/internal/control/credential_probe.go`，带 passed/failed/inconclusive + restore proof）；现有只做被动到期恢复 | P2 缺失 |
| Higress / Envoy AI Gateway | 只读设计完成 | token TPM 窗口配额、`x-ratelimit-*` 响应头、Prometheus 低基数导出均未实现（只写口径文档） | P2 未实现 |
| BF-06 | 性能基准已完成 | 只测了 `/api/status` 和 `/api/pricing` 公网接口（`scripts/ops/relay_benchmark.py` 默认 URL），没有按计划测“经 Astra vs 直连上游”的 p50/p95、首字延迟、内存分配；脚本也未实现内存指标/直连对比 | P1 未按验收做 |
| W1-02/BF-04 等 | 勾完成 | BF-04 只过了单测，没有做计划要求的“固定前缀连续请求命中率对比”；LT-02 上文 A-02 原实现不合格 | 验证缺失 |

## 三、证据质量本身的问题

- `docs/astra/research/{librechat,assistant-ui,langfuse,lago-api,zitadel}` 的参考仓克隆在上一轮因超时停在半 checkout（`git ls-files = 0`，工作树有大量 `D` 状态），`inventory.csv` 是残缺工作树统计；不能作为完整盘点依据。已启动按仓库逐个重新克隆，完成后重出统计。
- 上一轮 Wave 2–5 大部分只生成文档、未核对 Astra 实际代码能力；`gap.md` 写“无缺口”属于过度宣称。

## 四、本轮已做修复（v1.23.1–v1.23.2）

1. `model/channel_latency.go`：真实请求耗时滑窗（64 次）+ p95；`service/request_policy.go` 在成功/失败路径记录；`model/channel_health.go` 的 `latency/balanced` 优先用窗口 p95，无样本再回退 `ResponseTime`。
2. 测试：`model/channel_latency_test.go`（p95 驱动权重，不依赖手动 ResponseTime）、原 `TestChannelSelectionStrategyFactors` 通过；其它缺失项列入下节待办。

### v1.23.2 追加修复
3. **guarded 命令级授权**：`controller/astra_agent_approval.go` 新增 `astraAgentCommandGrantScope` / `astraAgentTaskToolGrantedForCall`：`run_command` 的“记住允许”只记住该条命令（sha256 指纹），不再按 `run_command` 工具名整类放行；历史整类授权不生效；单测 `TestRunCommandGrantIsScopedToExactCommand`。
4. **cost_ratio 正式配置入口**：`model.Channel` 新增 `cost_ratio` 列（AutoMigrate，0/空按 1）；`validateChannel` 校验 0~1000；`costSelectionFactor` 优先读该列并兼容旧 `OtherInfo.cost_ratio`；`channel_authz.go` 归类为非敏感路由字段；单测 `TestCostSelectionUsesChannelCostRatio`。
5. **Aider repo map 改进**：`astra_agent_repo_map.go` 增加跨文件符号引用评分排序（核心文件优先）、`max_chars` 输出预算与截断提示；仍为轻量扫描，无 tree-sitter/PageRank/缓存，W2-06 保持重开。

## v1.24.0 一次性收口（2026-12-31）

按 `REMAINING_PLAN.md` 将当时 20 个未勾选项一次性收口，均有代码/单测/决议证据（详见该文件表格）：
- 新工具/Agent：LSP 客户端、工作区策略 `.astra/policy.json`、参数化 recipes、外部工具插件、`search_knowledge`、repo map PageRank 近似；
- 网关/观测/计费：渠道 Key 主动探活、Token TPM 限流与限流头、trace span + OTLP 导出、任务幂等键+retry 别名、用量事件导出与日对账；
- 前端：会话预设并 typecheck/build；
- 基准：`relay_benchmark.py` v2（chat/compare/SSE/RSS）+ `cache_affinity_bench.py` 模拟对比；
- 明确不采纳（计划原允许记录理由）：Portkey 跨模型 fallback 链、ACP 协议、tree-sitter CGO、SCIM/LDAP/多租户/账号合并、microVM/内存快照、远程 docker runtime；保留现有等价能力并在 gap 同步。
