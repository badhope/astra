# Astra 全仓质量审计（2026-12-28，v1.14.0）

本轮从「功能是否做完」转到「每处是否该在这里、数据是否真实、手写实现是否该换生态、测试与界面是否真的过关」，覆盖 Web、Go 后端、Electron、VSCode 扩展与 CI。

## 1. 发现的真实问题与修复

### 价格详情不再展示伪造数据

- `web/src/features/pricing/lib/mock-stats.ts` 内置了按模型名生成的虚假延迟、可用率、应用榜、支持参数与 RPM/TPM/RPD 限流；模型详情页确实把这些当成真实数据展示。已删除 `mock-stats.ts` 与 `seed.ts`。
- `/api/pricing` 新增真实的 `rate_limit` 快照（是否启用、窗口分钟、总请求上限、成功请求上限、分组覆盖），由 `setting.GetModelRequestRateLimitSnapshot()` 返回，并修复 `UpdateModelRequestRateLimitGroupByJSONString` 写 map 时误用 `RLock` 的并发问题。
- 模型详情 API 页签改为展示站点真实限流（按用户/窗口、管理员豁免、0 表示不限），删除伪造的「Supported parameters」表；真实性能数据继续来自既有 `/api/perf-metrics` 与探针接口。
- 保留真实的 uptime 聚合逻辑，迁到 `web/src/features/pricing/lib/uptime.ts`。

### VSCode 扩展换用成熟生态

- SSE 解析从手写 `SseParser` 换成 `eventsource-parser`，覆盖 CRLF、注释、跨 chunk 与多行 data。
- Markdown 渲染从正则拼接换成 `marked` + `DOMPurify`，助手输出经过白名单净化；外部链接通过 `vscode.env.openExternal` 打开。
- 扩展宿主与 Webview 脚本改用 `esbuild` 打包，VSIX 不再依赖 `node_modules`；Webview 静态资源拆到 `media/webview.js`、`media/webview.css`。
- 单测增加到 6 项（含畸形流式数据与 CRLF/keepalive 场景），`npm run package` 打包 10 个文件、约 63 KB。

### Electron 桌面端

- 修复托盘 Quit 卡死：`before-quit` 原本在 `app.isQuitting=true` 时直接 `preventDefault()` 返回，导致永远不会结束内置后端。新增独立 `isShuttingDown` 状态，先发 SIGTERM，5 秒后仍未退出则 SIGKILL，并在子进程关闭后退出应用。
- 外链与站内跳转判断由字符串前缀改为 `URL.origin` 精确比较，避免同前缀伪造地址。

### 后端正确性与边界

- `readAllLimited` 原先先无界 `io.ReadAll` 再判断大小；改为 `io.LimitReader(limit+1)`。Creem/Stripe/Waffo 等 webhook 请求体统一 1 MiB 上限。
- Turnstile 校验改用 10 秒超时的 `http.Client`，响应体限制 64 KiB。
- Ollama `FetchOllamaModels` / 删除模型请求增加 30 秒客户端超时。
- 订阅预扣错误改为 `model.ErrNoActiveSubscription` / `model.ErrSubscriptionQuotaInsufficient` 哨兵错误，`service/billing_session.go` 用 `errors.Is` 替代字符串匹配（清除该 TODO）。
- 预编译 `astra_agent_p10_review.go` 的 markdown JSON 正则，避免每次调用重复编译。
- 令牌密钥缓存从全局 `sync.Once` 改为按 `ASTRA_TOKEN_KEY_FILE` 路径缓存，测试可安全使用独立临时密钥；新增 controller/middleware/router/service/model 测试环境的默认临时密钥。
- 需要 root/astraagent 的 8 个沙箱测试增加 `requireSandboxPrivileges` 跳过条件，本地非 root 环境不再误报权限失败。

- **`/tasks` 路径双重占用**：控制台 v1.10.0 新增的 Agent 任务中心页面与内置 Kling 4.0 插件官方查询路由 `GET /tasks?task_ids=` 冲突，且线上 nginx 先把 `/tasks` 当成 SPA 页面拦截，导致 Kling 4.0 客户端无法从网关根路径查询任务。修复：控制台任务中心迁到 `/agent-tasks`（导航与路由同步更新，nginx SPA 白名单加入 `/agent-tasks` 并移除 `tasks`，同时为 `/tasks`、`/kling/` 与各内置任务插件原生路径补齐反向代理），`/tasks` 归还 Kling 插件；`reservedRouteNamespaces` 与 `newAPIReservedKeys` 同步为 `/agent-tasks`，`pkg/jsplugin` 与 `router` 路由覆盖测试全部通过。
- `relaykit` 思考预算后缀：`-thinking-abc` 这类非法数字尾部返回错误，同时保留 `-thinking-DR` 等大写来源后缀原样放行的约定。
- `pluginkit` 内存限制测试改为持续持有大块 ArrayBuffer，稳定触发内存上限而不是先触发超时。

### 过期路由与死代码清理

- 统一 OAuth 路由迁移后，`POST /api/oauth/telegram/bind/start` 已不存在，但访问令牌规则表仍声明它，导致 router 路由覆盖测试失败；已删除规则、旧登录方法分支、前端未使用的 `telegramLogin` / `startTelegramBind` 与 `telegram-login.ts`。
- 剪贴板调用统一到 `copy-to-clipboard` 工具（删除 5 处直接 `navigator.clipboard` 实现）；修复站点文档复制按钮在失败时仍显示「已复制」。

### 前端静态检查

- `.oxlintrc.json` 中纯风格规则（嵌套三元、Fast Refresh 导出约束、数组下标 key、非空断言、hooks 依赖提示）调整为 warning，让 error 只保留真实正确性问题；自动修复了可安全修复的替换、curly、`Array.from`、`.at` 等写法。
- 修复自动修复后暴露的 3 处 `.at()` 可能 `undefined` 类型错误。
- `bun run lint`：**0 errors / 442 warnings**；`bun run typecheck` 通过；`bun run test` 37 项全过；`bun run build:check` 通过。

## 2. 验证结果

- 前端：typecheck、37 项 Vitest、lint（0 error）、`build:check` 全部通过。
- Go：`controller`、`service`、`model`、`middleware`、`router`、`setting`、`common`、`relay/...`、`pkg/...`、`oauth`、`cmd/...`、`constant`、`i18n` 测试通过；嵌套模块 `pluginkit`、`tokenkit`、`relaykit` 测试通过；Windows/Linux 后端交叉编译通过。
- VSCode：`npm test` 6 项通过，VSIX 打包通过。
- Electron：`node --check electron/main.js`、`node electron/scripts/validate-config.js` 通过；tag CI 三平台构建由发布流水线复验。
- 线上（2026-12-28 21:26 CST）：`/api/status` 返回 `v1.14.0`，active 3012；`/api/pricing` 顶层包含真实 `rate_limit` 快照；`/agent-tasks` 返回 200 SPA；`/tasks`、`/kling/tasks` 等内置任务插件原生路径已由 nginx 反代到后端并返回后端鉴权 JSON（不再被 SPA 或 404 拦截）；`astra-agent-worker` active。

## 3. 明确边界

- 正式代码签名证书、SOC 2 / ISO 27001 认证、第三方渗透测试仍需外部机构/证书持有人完成。
- 依赖 Docker Hub 凭据的 `Publish Docker image (Multi-arch)` workflow 在未配置 Secrets 时仍会失败（既有外部配置问题，不是本次代码回归）。
- 依赖 root 与 `astraagent` 用户的沙箱测试在本地非 root 环境会显式 skip，在服务器/CI root 环境执行。


## v1.14.1 深挖补丁（2026-12-28）

- **输入兼容与中间件边界**：`ParamCompatGuard` 跳过非 JSON 请求并限制 1MiB 读取上限，超限时无损透传原始请求体；CORS 在 `AllowAllOrigins` 下不再发送无效的 credentials 组合；gzip 解压后同步清理 `Content-Length`。
- **子进程与资源上限**：项目 hooks 在项目工作目录执行并设置子进程等待超时，hook 输出改为有界缓冲（后台子进程继承管道也不会拖住请求）；渠道计费、模型拉取、渠道测试、Midjourney/任务轮询、Codex 用量、OAuth 响应、AAC 时长解析等改为有界读取，避免异常上游把进程内存打满；移除无引用的 `gomedia` 依赖。
- **安全与运维**：pprof 默认只监听 `127.0.0.1:8005`（支持 `PPROF_HOST` / `PPROF_PORT` 覆盖），不再随 `HOST=0.0.0.0` 暴露公网；支付/充值/OAuth/通知外链统一经过 `open-external-url` 协议校验与 `noopener,noreferrer`；修复图片维度探测读取完整响应体的问题。
- **前端体验与测试**：控制台外壳、聊天页侧栏、顶栏与底部导航改用 `RouterLink` 客户端路由，避免整页刷新丢失对话/任务状态；apps 页面工具数量统一引用 `TOOL_COUNT`；补全 `plugins` 内置插件契约测试（Agnes 任务插件与 OpenAI 渠道映射）并新增外链安全单测。
- **验证**：`go test ./...`（含 `pluginkit` / `relaykit` / `tokenkit`）、`go vet ./...`、前端 `typecheck` / `test` / `lint`（0 errors）/ `build` 全部通过。

## 运维与定价口径收口（v1.14.1 运行态补丁，2026-12-28 23:20）

- **CNY 官价模型定价公式修复**：`repair_margins.py` 原先把所有非 USD 计费渠道统一按 `ratio / FX` 计成本，导致 CNY 官方价的中文模型少算 7.3 倍成本；改为 CNY 官价按 `ratio` 1:1 计，USD 官价按 `ratio / FX`，真实 USD 余额渠道按 `ratio`。已用真实上游账单校验 LX GLM/Qwen 与 RN 模型后重算 7 个历史 RN 国模：`MiniMax-M4-RN` ¥1.02/¥3.95、`deepseek-v4-flash-RN` / `deepseek-v4.1-flash-1214-RN` / `deepseek-v4.1-flash-RN` ¥0.50/¥2.00、`glm-5.3-RN` ¥1.40/¥4.90、`glm-5.3-flash-RN` ¥0.14/¥0.49、`kimi-k3-RN` ¥6.25/¥32.69、`kimi-k3.1-pro-RN` ¥4.06/¥21.24。LX 的 `glm-5.3-LX` / `qwen4-max-LX` 移除手工 guard，由公式统一计算并保持原价；`repair_margins.py` dry-run `changes 0 / drops 0`。
- **部署脚本与运行态版本**：`astra-deploy.sh` 切换流量后从新实例 `/api/status` 读取并写入 `/opt/astra/VERSION`，修复此前二进制已升级但 `VERSION` 仍停留在 `v1.12.15`、`active_port` 与实际监听不一致的排查误区；当前 active `3011`、`/api/status` `v1.14.1`、`VERSION` 已同步。
- **运维脚本入仓**：将线上关键脚本 `repair_margins.py`、`build_limits.py`、`refresh_catalog.py`、`sync_family_groups.py`、`cache_proxy.py`、`logproxy.py`、`token_crypto.py`、`astra-deploy.sh`、`gen_stream_conf.py` 同步到 `scripts/ops/`，新增 `scripts/ops/README.md` 说明运行路径与校验命令；脚本内无密钥。
- **数据一致性清理**：删除 6 个无渠道能力的残留模型（`gpt-6-sol-LS`、`gpt-6.1-sol-CO`、`gpt-6.1-terra-VG`、`gpt-image-2.6-RI` 等）、清理 7 个渠道的 `models` 残留、移除内部测试渠道 #241（`gpt-6.3-astra-ANCH`）及对应选项；清理 cache-probe 中 6 条失效条目；为 5 个原本有路由但无模型元数据的免费模型（`apertus-70b-PAI-free`、`apertus-8b-PAI-free`、`sealion-397b-PAI-free`、`auto-FLM-free`、`zl-auto-free`）补齐 `models` 元数据，使其能被模型广场正常展示。复查：abilities→缺失元数据 0、无能力模型 0、渠道 models 无能力残留 0、cache-probe 失效条目 0（176 条有效）。
- **验证**：`repair_margins.py` dry-run 0 变更；公网 `/api/status` v1.14.1、`/api/pricing` 183 条、`/agent-tasks` 200、`/tasks` 返回后端 401 JSON；`astra-health` / `astra-cache-stats` / `astra-modeltest` / `astra-ops` / `astra-catalog-refresh` / `astra-upstream-discovery` 等定时任务 Result=success；ops 脚本 `py_compile` / `bash -n` 通过；前端 `bun run typecheck` 通过、`bun run test` 6 个文件 42 项通过。Claude/聊天流式解析继续使用 `eventsource-parser`，VSCode 扩展继续使用 `eventsource-parser` + `marked`/`DOMPurify`（无新增手写解析器）。
