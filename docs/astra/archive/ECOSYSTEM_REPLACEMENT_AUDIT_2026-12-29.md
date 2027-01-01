# Astra 手写实现换开源生态审计（2026-12-29，v1.15.1）

对着「深挖所有模块，能用成熟开源生态替代的手写实现直接换掉」做了一轮只读审计。范围：Go 后端（controller / service / common / pkg / middleware / pluginkit / tokenkit / relaykit / relay / oauth / logger / i18n / model / router）、Web 前端（features / components / lib / hooks / context / stores）、VSCode 扩展、Electron。

先说结论：**v1.14.0 / v1.14.1 那轮已经换过的（eventsource-parser、marked + DOMPurify、expr-lang、tiktoken-go、moejs、gosaml2、pquerna/otp、x/oauth2、samber/hot、TanStack Table/Query、react-day-picker、mammoth/pdfjs-dist/read-excel-file/jszip、dayjs、Intl）这次不重复列。** 深挖后仍能找到 6 处「真轮子」和 5 处可评估项。

## 结论速览

| 优先级 | 位置 | 手写量 | 现状 | 推荐生态 | 改动成本 |
| --- | --- | --- | --- | --- | --- |
| P0 | `controller/astra_agent_p8_cron.go` | 262 行 + 487 行调度 | 手写 5 段 cron 解析 + Next() + @preset | `github.com/robfig/cron/v3` | 低 |
| P0 | `web/src/lib/passkey.ts` | 265 行 | 手写 base64url↔ArrayBuffer、WebAuthn 选项归一化 | `@simplewebauthn/browser` | 低 |
| P0 | `controller/astra_agent_worker.go` L997–L1158 + `common/ssrf_protection.go` | 387 行 + ~160 行两份 SSRF | 两套 CIDR 黑名单、两套 URL 校验与安全 client | 合并进 `common` 一套；可选 `doyensec/safeurl` | 低 |
| P0 | `controller/astra_search.go` L26–L180、`controller/astra_agent_worker.go` L925–L935 | 184 行 + ~10 行 | 正则剥 HTML 标签 + 手写 4 个实体替换 | `golang.org/x/net/html` / `html.UnescapeString`（抓取解析可上 `goquery`） | 低 |
| P0 | `web/src/components/password-strength-utils.ts` | 201 行 | 手写 COMMON_PASSWORDS 词表 + 打分 | `@zxcvbn-ts/core`（建议动态加载） | 低-中 |
| P1 | `web/src/features/pricing/lib/billing-expression/*` | 2,478 行 + `billing-expr.ts` 873 + `task-expr.ts` 422 | 前端重写了 expr-lang 子集的 Lexer/Parser/AST 求值/展示 | 方案 A：后端用已有 `expr-lang/expr` 的 `parser.Parse` 下发 AST；方案 B：`expr-eval` / `jsep` | 中 |
| P1 | `pluginkit/config_schema.go` | 918 行 | 手写 JSON Schema 子集校验器 | `santhosh-tekuri/jsonschema/v6`（剥离自定义 keyword） | 中 |
| P1 | `controller/astra_agent_p10_review.go` L373–L448 | 76 行 | 手写 unified diff 解析统计 | `bluekeyes/go-gitdiff` | 低 |
| P1 | `common/limiter/limiter.go` + `lua/rate_limit.lua` | 105 + 43 行 | 手写 Redis 令牌桶 Lua | `go-redis/redis_rate/v9`（注意算法从令牌桶变成 GCRA） | 中 |
| P2 | `common/audio.go` L279–L399 | ~120 行 | 手写 WebM(EBML)/AAC(ADTS) 时长解析（其余格式已用库） | `at-wat/ebml-go`；AAC 继续保留 | 低 |
| P2 | `web/src/components/turnstile.tsx` + `hooks/use-turnstile.ts` | 76 行 | 手写 script 注入和回调 | `@marsidev/react-turnstile` | 低 |
| P2 | `web/src/hooks/use-debounce.ts` / `use-media-query.ts` / `use-countdown.ts` | 41 / 50 / 74 行 | 三个小 hook | `usehooks-ts` | 低，收益也低 |
| P2 | `relay/helper/stream_scanner.go` | 368 行 | SSE 扫描 + ping + 超时控制 | `tmaxmax/go-sse`（评估） | 高，建议保留 |
| P2 | `controller/astra_agent_patch.go` | 637 行 | Codex V4A apply_patch 解析与回滚 | 无同构开源库，保留 | — |

## P0 详细

### 1. `controller/astra_agent_p8_cron.go` → `robfig/cron/v3`

- 现状：自行实现 5 段 cron（含 `@yearly/@monthly/@weekly/@daily/@hourly/@minute...` preset、月份/星期英文别名、`7=周日`）解析，以及 `(s *astraCronSpec) Next(after time.Time)` 逐分钟向前找下一次触发。`go.mod` 里目前没有 cron 库。
- 替换：`robfig/cron/v3` 的 `cron.ParseStandard(expr)`（5 段，支持 `@daily` 等 descriptor），`sched.Next(t)` 直接给下次时间；`controller/astra_agent_p8_schedule.go` 的调度循环保留不动，只把 `astraAgentCronNext` / `astraAgentCronNextUnix` 的实现改成调用库。
- 注意：现有测试 `controller/astra_agent_p8_test.go` 覆盖了 preset、周日别名、非法表达式等，改完跑 `go test ./controller -run Cron` 回归；服务器统一北京时间，`cron.NewParser` 不涉时区，`Next()` 按传入 `time.Time` 的时区算，保持现状。
- 省：262 行解析器。

### 2. `web/src/lib/passkey.ts` → `@simplewebauthn/browser`

- 现状：手写 `base64UrlToArrayBuffer` / `arrayBufferToBase64Url`（含 Node Buffer 兜底分支）、`normalizeCredentialOptions`、challenge 归一等；被 `features/security/components/passkey-card.tsx` 与 `features/auth/secure-verification/*` 使用。
- 替换：库的 `startRegistration` / `startAuthentication` 做了 base64url、options 归一化、错误类型标准化；后端是 `go-webauthn/webauthn` 返回的 JSON options，协议兼容。注意该库大版本间调用签名变过（v9 传 `{ optionsJSON }`、v13 起直接传 options），装好后按当前版本 README 写并跑 `bun run typecheck`。
- 调用方只保留一层薄封装（把库返回的 response 转成后端要的 JSON）。
- 省：约 200 行编解码和归一化。

### 3. SSRF 两份实现合并

- 现状：
  - `common/ssrf_protection.go`（387 行）：完整的 SSRFProtection 配置（域名/端口/白黑名单、与 fetch_setting 联动），校验入口 `ValidateURL` / `ValidateResolvedIP` / `IsIPAccessAllowed`，配合 `service/http_client.go` 里的 `ssrfProtectedHTTPClient` 使用。
  - `controller/astra_agent_worker.go` L996–L1158（约 160 行）：另一份 `astraBlockedFetchCIDRs`、`astraPublicIP`、`astraLookupPublicIPs`、`astraValidateFetchURL`、`astraAgentSafeHTTPClient`、`astraAgentFetchURL`，给 Agent 的 fetch 工具用。
- 问题：两份 CIDR 列表已经不一致（worker 版列了 `2001::/32`、`2002::/16`、`64:ff9b:1::/48`，common 版列了 `::ffff:0:0/96`、`2001::/23`），而且 common 的 `isPrivateIP` 没导出，worker 只能另写一份。以后加网段改了一份漏一份，就是漏洞面。
- 建议：导出 common 的 `IsPrivateIP`（或新增 `ValidatePublicURL`），worker 的 6 个函数改成薄封装调用，只留一套 CIDR 表与一套校验；或抽到新的 `pkg/egressguard`。如果想引入现成库，可评估 `github.com/doyensec/safeurl`（带 DNS pin 的 SSRF-safe http.Client），但项目已有带测试的校验逻辑，**优先合并而非再引库**。

### 4. HTML 清洗/抓取 → 标准库 `html` + `x/net/html`

- `controller/astra_agent_worker.go` L925–L935 `astraStripHTML`：`<script>/<style>` 正则 + `<[^>]+>` 正则 + 手写 `&nbsp;/&amp;/&lt;/&gt;/&quot;` 五个实体替换（漏了 `&#39;` 等）。`golang.org/x/net/html` 已是依赖，直接用 tokenizer 跳过标签/脚本，实体用 `html.UnescapeString`。
- `controller/astra_search.go`：正则抓头条搜索页的 `<a href>`、正则剥标签、再用 `html.UnescapeString`。可换 `github.com/PuerkitoBio/goquery`（`doc.Find("a")` 选标题/摘要），比正则可靠；如果不想加依赖，至少把 `astraCleanText` 换成 `x/net/html` tokenizer 遍历取文本。
- 省：~40 行正则 + 消除正则解析 HTML 的边界问题。

### 5. `web/src/components/password-strength-utils.ts` → `@zxcvbn-ts/core`

- 现状：201 行，内置 `COMMON_PASSWORDS` 词表 + 长度/字符集/连续重复等打分，被 `components/password-strength.tsx` 使用。
- 替换：`@zxcvbn-ts/core` + `@zxcvbn-ts/language-common`（可选 `language-zh`），`zxcvbn(password).score` 0–4 映射到现有等级。词典命中、键盘走位、日期、重复这些比手写准得多。
- 注意体积：zxcvbn-ts 压缩后数百 KB，务必在密码输入框获得焦点/开始输入时 `import('@zxcvbn-ts/core')` 动态加载；保留现有 UI 的分级阈值。若不想承担体积，可维持现状（功能不复杂）。

## P1 详细

### 6. 前端计费表达式解析/求值器（2,478 行 + 辅助 1,295 行）

- 文件：`billing-expression/parser.ts`(541)、`runtime.ts`(573)、`display.ts`(467)、`condition-display.ts`(267)、`task-display.ts`(330)、`types.ts`(213)、`structure.ts`(87)；外加 `pricing/lib/billing-expr.ts`(873)、`task-expr.ts`(422)。
- 现状：`parser.ts` 自写 `Lexeme`/`BillingParser`/`PRECEDENCE`，实现的正是 Go 端 `pkg/billingexpr` 用的 **expr-lang/expr 语法子集**（`&& || == != < <= > >= + - * / %`、函数调用、条件表达式）；`runtime.ts` 再做 AST 求值。等于同一个 DSL 在 Go、TS 各写了一遍，语法一漂移（比如 Go 侧 expr-lang 加个函数、改个前缀规则）前端展示就错。
- 方案 A（推荐，单一真源）：Go 侧 `pkg/billingexpr` 已经 import 了 `expr-lang/expr/parser`；给 `/api/pricing` 的每条模型表达式附带一份「编译后的 AST JSON」（或加一个 `POST /api/pricing/compile`），前端删掉 `parser.ts` 的 Lexer/Parser，改为反序列化 AST 后喂给现有 `runtime.ts` 的求值器 + `display.ts` 的展示。代价：一次 API 字段扩展 + `types.ts` 重写；收益：删 541 行解析器、语法永不再漂移。
- 方案 B（不改后端）：用 `expr-eval`（30KB 左右，支持三元、比较、逻辑、自定义函数和变量）或 `jsep`（只解析，求值仍自己写）。需验证 `in`、`len()`、字符串方法、`??` 等 expr-lang 特性在 `expr-eval` 的支持度，不支持的用注册函数补齐。`mathjs` 体积太大不建议。
- 说明：`dynamic-price.ts`(638)、`task-matrix-display.ts`、`breakdown-tier-match.ts` 是业务展示口径，不算轮子，不在此列。

### 7. `pluginkit/config_schema.go` → JSON Schema 库

- 现状：918 行手写校验器，支持 `type/title/description/default/examples/enum/enumTitles/items/properties/additionalProperties/visibleWhen` 等，外加深度上限、整数精度上限、URL host 提取。
- 替换：`santhosh-tekuri/jsonschema/v6`（或 `xeipuuv/gojsonschema`）负责标准 keyword 校验；`enumTitles` / `visibleWhen` / `urlHosts` 这些自定义语义留在自己这层：先剥离自定义字段生成标准 schema 给库校验，再自己做 UI 语义与 host 收集。
- 阻塞点：现有报错文案（中文路径式报错）在 `meta_test.go`（997 行）有断言，换库后错误格式会变，需要改断言或包一层错误映射；收益是标准 keyword 的边界（数组合并、allOf、pattern 等）不用自己维护。
- 结论：值得做，排 P1；若短期不想碰，至少别再加新 keyword 手写分支。

### 8. `controller/astra_agent_p10_review.go` L373–L448 `astraAgentReviewParseDiff` → `bluekeyes/go-gitdiff`

- 现状：76 行手写 unified diff 解析（`diff --git`、`@@`、增删行计数、文件名）。`bluekeyes/go-gitdiff` 解析 unified diff 完整规范（包含 rename、二进制、quoted path）。
- `controller/astra_agent_patch.go`（637 行）是 Codex 的 `apply_patch` 私有格式（`*** Add File:` / `*** Update File:` / `@@ context`），没有同构 Go 库，保留；只建议它内部的行级匹配可以独立成小函数加测试。
- 前端 `features/astra-chat/agent-inline.tsx` L601–L623 `DiffLines` 是自绘的 diff 行着色，可用 `react-diff-viewer-continued` / `diff`（jsdiff）换，但只是渲染，收益低。

### 9. `common/limiter` 手写 Redis 令牌桶 Lua → `go-redis/redis_rate/v9`

- 现状：105 行 Go + 43 行 Lua（`HMGET tokens/last_time` + `TIME` + 手动补令牌），唯一调用方 `middleware/model-rate-limit.go`。
- 替换：`redis_rate.NewLimiter(rdb)` + `Allow(ctx, key, rate.Limit(rate), rate.Burst(burst))`（GCRA 平滑限流），一次性删掉 lua 脚本和 SHA 缓存。
- 注意：**算法变了**（令牌桶 → GCRA 平滑），并发边界行为会不同，`middleware/model_rate_limit_test.go` 需要重写断言；如果希望行为完全不变，就保留现状。
- 另：`middleware/rate-limit.go` 的固定窗口 Lua 脚本注释里已经明确写了「刻意 fixed window，不要换 ZSET」，不动。

## P2 小件

- **`common/audio.go`** 的 `getWebMDuration`(L279–L313) / `getAACDuration`(L314–L399)：手写 EBML/ADTS 头解析；webm 可换 `at-wat/ebml-go`，AAC ADTS 的 2 字节头解析很短、没有好用的纯 Go 时长库，保留。
- **`web/src/components/turnstile.tsx` + `hooks/use-turnstile.ts`**：手写 script 加载/回调，可换 `@marsidev/react-turnstile`（76 行 → 十几行），纯可选项。
- **三个小 hooks**（`use-debounce` 41、`use-media-query` 50、`use-countdown` 74）：`usehooks-ts` 有现成实现，但省不了多少，建议保持现状不为此加依赖。
- **`relay/helper/stream_scanner.go`**（368 行）：自定义 SSE 行扫描 + 心跳 + 客户端写超时（与网关 relay 生命周期耦合），`tmaxmax/go-sse` 只覆盖「发 SSE」，覆盖不了这些语义，**不建议换**。
- **`midjourney`/`video` 等 relay 适配器、`relayconvert`（1.4M，90 个文件）**：各厂商协议往返转换是网关的核心业务代码，没有同构开源库（各官方 SDK 只能当单家 client，做不了双向网关转换），不动。

## 已核实使用生态、不需要动（深挖抽查）

- 前端：markdown = `marked` + `DOMPurify` + `katex` + `mermaid` + `shiki`；SSE = `eventsource-parser`；表格 = `@tanstack/react-table` + `@tanstack/react-query`；日期 = `react-day-picker` + `dayjs`；附件解析 = `mammoth` / `pdfjs-dist` / `read-excel-file` / `jszip`；数字/价格 = `Intl.NumberFormat`；密码传输 = WebCrypto RSA-OAEP；表单 = `react-hook-form` + `zod`；图标 = `lucide-react` + `@lobehub/icons`（`lib/lobe-icon.tsx` 只是动态加载器，不是轮子）。
- Go：表达式 = `expr-lang/expr`（`pkg/billingexpr`）；token 计数 = `tiktoken-go`；JS 沙箱 = `moejs`/`moego`（`pluginkit`）；SAML = `gosaml2` + `goxmldsig`；2FA = `pquerna/otp`；OAuth = `golang.org/x/oauth2`；缓存 = `samber/hot`（`pkg/cachex`）；i18n = `go-i18n`；音频 = `go-mp4`/`go-audio`/`oggvorbis`/`flac`/`mp3`；日志转发、CPU 数据 = `pyroscope-go` + `gopsutil`；重试/并发 = `gopool`；单测 = `miniredis`。
- 扩展/桌面端：VSCode 扩展已用 `eventsource-parser` + `marked` + `DOMPurify` + `esbuild`；Electron `main.js` 是后端子进程管理，无同类库可替。

## 建议落地顺序（若开改）

1. `robfig/cron/v3` 替 `astra_agent_p8_cron.go`（单文件、纯函数、已有测试，最稳）
2. `@simplewebauthn/browser` 替 `lib/passkey.ts`（前端单模块）
3. SSRF 合并到 `common` + `x/net/html` 替两处 HTML 正则
4. 前端计费表达式：后端下发 expr-lang AST（方案 A）；退而求其次 `expr-eval`
5. `zxcvbn-ts`（可选，注意动态加载）/ `pluginkit/config_schema` 换 JSON Schema 库（大件）

本轮为只读审计，未改代码；以上每一项都可以单独提交、单独回归。

## 落地记录（v1.15.2）

按上面的顺序完成了 P0 全部和 P1/P2 里风险低的一批：

- **cron**：`controller/astra_agent_p8_cron.go` 改为 `robfig/cron/v3`（`ParseStandard` 5 段 + 描述符），保留 `astraAgentCronNext/Unix` 接口，新增 7=周日、`fri-sun` 跨周、`1-7/2` 步长的归一化与测试（`TestAstraAgentCronDowNormalization`）。
- **Passkey**：`web/src/lib/passkey.ts` 及 `features/auth/passkey/*` 调用方改用 `@simplewebauthn/browser`（删掉手写 base64url 编解码与 options 归一化）。
- **SSRF 合并**：新增 `common/fetch_guard.go`，导出 `IsPublicIP` / `LookupPublicIPs` / `ValidateStrictFetchURL` 等，`controller/astra_agent_worker.go` 的重复实现改调 common；`privateIPv6Nets` 补上 `2002::/16`、`64:ff9b:1::/48`，两份 CIDR 表合一。
- **HTML**：新增 `controller/html_text.go`（`x/net/html` tokenizer 的 `astraHTMLToText`，脚本/样式跳过、实体解码、空白折叠），替换 `astra_agent_worker.go` 的 `astraStripHTML`；`controller/astra_search.go` 用 `x/net/html` DOM 解析 `result-content` 块和 `<a>`，删掉三组正则。
- **密码强度**：新增 `web/src/components/password-guessability.ts`，懒加载 `@zxcvbn-ts/core` + `@zxcvbn-ts/language-common` 判断「易猜」，保留原有规则式强度 UI；`password-strength-utils.ts` 删掉 200 行 COMMON_PASSWORDS 词表。
- **diff 解析**：`controller/astra_agent_p10_review.go` 的 `astraAgentReviewParseDiff` 改用 `bluekeyes/go-gitdiff`，删掉手写 hunk 行扫描。
- **WebM 时长**：`common/audio.go` 的 `getWebMDuration` 改用 `at-wat/ebml-go`（原来直接返回「需要完整 EBML parser」错误），补了 `common/audio_webm_test.go`。
- **Turnstile**：`web/src/components/turnstile.tsx` 改用 `@marsidev/react-turnstile`。
- **未做（保留现状）**：前端计费表达式换后端 AST（改动面大，需单独一轮）、`pluginkit/config_schema` 换 JSON Schema 库（错误文案测试需重写）、`common/limiter` 换 `redis_rate`（令牌桶语义会变）、`usehooks-ts` 小 hook、`stream_scanner`、`apply_patch`。

验证（v1.15.2 全量回归）：

- Go：`go test ./... -count=1` 全部通过（56 个包含测试的包），嵌套模块 `pluginkit`、`relaykit`、`tokenkit` 单独测试通过，`go vet ./...` 无输出。
- 前端：`bun run typecheck` 通过；`bun run test` 48 项通过（新增 Passkey 封装、密码强度、公共出站校验与搜索/HTML 解析、WebM 时长回归测试）；`bun run lint` 0 errors；`bun run build:check` 通过，线上入口 `index.13cb99cdeb.js` 与本地构建一致。
- 部署：v1.15.2 已发布到 `https://astra.badhope.top`（active 槽 3012），三端 main 与 tag `v1.15.2` 已同步。

## 第二轮深挖（2026-12-29 09:20，只读）

范围：把第一轮没展开的 `pkg/`、`relay/requestplugin/`、`relay/helper/`、`service/`、`controller/`、`cmd/astra-agent/`、`web/src/lib/` 再扫了一遍，并对上轮遗留的 P1 做了库选型核对。**新找到 5 处可换**，另有 1 处「依赖孤儿」和上轮遗留待办。

### 新发现

| 优先级 | 位置 | 手写量 | 现状 | 推荐生态 | 成本 |
| --- | --- | --- | --- | --- | --- |
| P1 | `pkg/requestpatch/patch.go` | 844 行（其中 node/apply ~500 行） | 手写 RFC 6902 JSON Patch：`parseDocument`/`parseNode`/`encode`/`clone`/`member` + `applyOperations` 完整支持 add/remove/replace/move/copy/test，外加深度与编码体积预算 | `github.com/evanphx/json-patch/v5`（BSD-3，事实标准） | 中 |
| P1 | `relay/requestplugin/pdf.go` | 1,404 行 | `ledongthuc/pdf` 之上自写 `pdfLexer`、`pdfCheck`（对象/深度/列数/解压字节上限）、内容流解释（Tj/TJ/Form XObject/CMap/Differences/ToUnicode） | 纯 Go 提取库：`pdfcpu`（`api.ExtractContent` 回调读页）/ `mgilbir/pdf0`（ToUnicode+Encoding 回退、ActualText）/ `AOShei/go-fast-pdf`（宣称时间内存有界）；仍需保留页数/体积守卫并重跑 `pdf_test.go` | 中-高 |
| P1 | `controller/astra_agent_artifacts.go` 的 `astraAgentUnifiedDiff`（L213–L297）+ `astraAgentSplitDiffLines` | ~100 行 | 手写 `dp[n+1][m+1]int32` LCS + 回溯，生成单 hunk unified diff；checkpoint/artifact diff 共用 | `github.com/pmezard/go-difflib`（已在 go.sum，`UnifiedDiff`）；前端 `DiffLines` 只看行首前缀，多 hunk 无碍；保留 `n*m > 400000` 摘要回退 | 低 |
| P2 | `controller/astra_agent_workspace.go` `astraAgentSearchFilesTool`（L309–L465） | ~157 行 | 手写递归 `walk` + `filepath.Match`（不支持 `**`）+ bufio 逐行正则 | 遍历换 `filepath.WalkDir`，glob 换 go.mod 已有（indirect）的 `bmatcuk/doublestar/v4` 的 `doublestar.Match`，`search_files` 的 `glob` 参数直接支持 `**` | 低 |
| P2 | `service/file_service.go` `decodeImageConfig`/`detectHEIF`/`parseHEIFDimensions`/`findISPE` | ~120 行 | 手写 ISOBMFF box 树（`meta→iprp→ipco→ispe`）取 HEIC/HEIF 宽高（jpeg/png/webp 已用 `image.DecodeConfig`/`x/image/webp`） | `github.com/gen2brain/heic` 的 `DecodeConfig`（CGo-free，内嵌 WASM，另备 libheif 动态库）；注意会带进 wazero 依赖，若不想加就保留并补测试 | 低-中 |

### 依赖与清理发现

- `web/package.json` 里 `js-cookie@3.0.7` 是**孤依赖**：全仓无任何 import；`web/src/lib/cookies.ts`（61 行）注释还写着「Replaces js-cookie dependency」。要么删依赖、要么用 js-cookie 替掉手写三函数并删文件。
- `web` 跑 `knip`：321 个未用 export + 126 个未用导出类型（大量是 `types.ts` 里的接口，不影响运行但可顺手清）。

### 上轮遗留（这轮核对过选型，仍未动）

- **前端计费表达式** `features/pricing/lib/billing-expression/*` 2,478 行 + `billing-expr.ts` 873 行（最大项）：推荐后端 `expr-lang/expr` 的 `parser.Parse` 输出 AST、前端删 `parser.ts`；或 JS 侧 `expr-eval`。
- **`pluginkit/config_schema.go`** 918 行：`github.com/santhosh-tekuri/jsonschema/v6`（draft 2020-12，支持自定义关键字扩展；`enumTitles`/`visibleWhen` 留在外层，错误文案测试要跟着改）。
- **`common/limiter`** 105 行 + Lua 43 行：`github.com/go-redis/redis_rate/v9`——项目用 `go-redis/redis/v8`，**别装 v10**（v10 依赖 `redis/go-redis/v9`）。GCRA 语义与现在令牌桶不同，测试要重写。
- **`web/src/hooks`** `use-debounce` 41 / `use-media-query` 50 / `use-countdown` 74 行：`usehooks-ts`，收益低。
- **`cmd/astra-agent` TUI**：`tui.go` 707 行 + `tui_editor.go` + `completion.go`，原始 `golang.org/x/term` 自绘；可换 `charmbracelet/bubbletea`/`bubbles`（重写成本高，看 CLI 投入再说）。
- 明确不换：`pluginkit/json_state.go`（480 行流式 JSON 变更协议，带 JS 运行时互操作和字节预算）、`controller/astra_agent_patch.go`（637 行 Codex `apply_patch` 私有格式）、`relay/helper/stream_scanner.go`、`common/audio.go` 的 `getAACDuration`（ADTS 头解析，无成熟 Go 库）、`middleware/rate-limit.go` 固定窗口 Lua（注释已声明刻意如此）。

### 建议顺序

1. `astraAgentUnifiedDiff` → go-difflib（低风险，单函数）
2. `astraAgentSearchFilesTool` → WalkDir + doublestar（低风险）
3. `pkg/requestpatch` JSON Patch → evanphx/json-patch/v5（需对照 237 行测试）
4. `service/file_service.go` HEIC → gen2brain/heic（或保留）
5. `relay/requestplugin/pdf.go` → 纯 Go PDF 提取库（最大风险，单独一轮）
6. 计费表达式 AST / config_schema / limiter 三项大件

## 第二轮落地与复核（2026-12-29 09:45）

已改并验证（commit `5b0842c`）：

- `controller/astra_agent_artifacts.go` 的 `astraAgentUnifiedDiff` 改用 `pmezard/go-difflib` 的 `NewMatcher/GetOpCodes`；保留单 hunk 全文件 `@@ -1,n +1,m @@` 输出与 `n*m > 400000 || n+m > 3000` 摘要回退（CLI `--apply` 的 `buildUnifiedPatch` 不用改）；新增 `controller/astra_agent_artifacts_diff_test.go`。
- `controller/astra_agent_workspace.go` 的 `astraAgentSearchFilesTool` 改 `filepath.WalkDir` + `bmatcuk/doublestar/v4`，`glob` 支持 `**`；隐藏文件、符号链接、深度 6 上限、根目录 `main.py` 跳过、扫描上限语义保持；新增 `controller/astra_agent_search_glob_test.go`。
- `web/src/lib/cookies.ts` 改由 `js-cookie` 实现（删手写 `document.cookie` 解析），`@types/js-cookie` 加入 devDependencies，`js-cookie` 不再是孤依赖。
- go.mod：`pmezard/go-difflib v1.0.1-0.20181226105442-5d4384ee4fb2`、`bmatcuk/doublestar/v4 v4.6.1` 升为直接依赖。

复核后撤销的候选（保持手写）：

- **`pkg/requestpatch` 不换 evanphx/json-patch**：`TestApplyKeepsUntouchedTextExactly` 要求未触及部分原样保留（`1.10`、`1e3`、`a\/b`、键序），`TestCopyStopsAtTheBodyLimit` 要求 copy 的字节预算，且 ops 错误要带路径；evanphx 会 decode 到 interface{} 重新编码，数字格式/键序/转义全变、无预算保护。保持现状。
- **HEIC 尺寸不换 gen2brain/heic**：为 120 行只读 box 解析引入 wazero/WASM 整条运行时并不划算，保留并建议补测试。
- **`common/limiter` 不换 redis_rate**：现有参数（capacity=maxCount×duration、rate=maxCount/s、requested=duration）与 GCRA 语义不等价，测试重写成本高，保留。

验证：`go test ./controller -count=1` 通过（53s）、`go vet ./controller` 无输出、`go build ./controller` 通过；web `bun run typecheck` 通过、`bun run lint` 0 errors。

仍未做的大件：前端计费表达式换后端 AST、`pluginkit/config_schema` 换 jsonschema、`relay/requestplugin/pdf.go` 换纯 Go PDF 提取库、`cmd/astra-agent` TUI 换 bubbletea、`usehooks-ts` 小 hook。
## 第三轮全量扫描与替换（2027-01-01，v1.27.3）

对 Go 后端与 Web 前端整仓（含 controller / service / common / pkg / pluginkit / relay / relaykit / middleware / web/src）重新扫描手写实现，落地以下替换并完成回归：

| 位置 | 原手写实现 | 替换为 | 验证 |
| --- | --- | --- | --- |
| `controller/astra_agent_push.go` | RFC 8291 HKDF/AES-128-GCM 加密、VAPID ES256 JWT、手工 HTTP 发送 | `github.com/SherClockHolmes/webpush-go v1.4.0`（`SendNotificationWithContext`，复用现有超时客户端/测试钩子） | `TestAstraAgentPush*`；保留 endpoint 域名白名单、HTTPS/端口校验、入库与发送前密钥校验、payload 站内链接清洗、404/410 清理订阅 |
| `controller/astra_agent_inbound.go` | 企业微信回调 XML 正则提取 | `encoding/xml` 结构体解析 | `TestAstraAgentInbound*`（含 CDATA/实体、非 text、空内容、畸形 XML 用例） |
| `controller/astra_agent_p17_github.go` | base64url + JSON + `rsa.SignPKCS1v15` 组装 GitHub App JWT | 已有 `github.com/golang-jwt/jwt/v5` 的 `RS256` 签发 | `TestAstraAgentP17*`、`TestAstraAgentGitHubApp*`；p19 复用同一 helper |
| `service/codex_oauth.go` | 手写 split + base64 解码 JWT claims | `jwt.NewParser().ParseUnverified` | `go test ./service` |
| `service/file_decoder.go`、`service/file_service.go` | `http.DetectContentType`、手写 Content-Disposition/URL 扩展名解析 | `github.com/gabriel-vasile/mimetype v1.4.3` + `mime.ParseMediaType`（支持 `filename*`）+ `mime.TypeByExtension` 兜底 | 新增 `service/file_mime_test.go`（PDF/PNG/WebP/HEIC、带参数 Content-Type、RFC 2231 文件名、URL 扩展名） |
| `web/src/features/astra-chat/attachments.ts` | 手写 SVG 遍历过滤（事件属性/href/style 正则） | `dompurify 3.5.1` SVG 白名单 `IN_PLACE` 清洗 + 严格 XML 解析 + 站内片段/data 图片二次校验（`use` 仅允许 `#fragment`） | 新增 `attachments.test.ts`（恶意节点/外部引用/畸形 XML/无 xmlns），真实 Chromium 复核 |

评估后保持手写的项目（有明确约束，强行替换会破坏语义或安全边界）：

- `pluginkit/config_schema.go`：schema 含 `enumTitles`/`unit`/`visibleWhen` 等自定义表单元数据、默认值注入与精确报错文案，`santhosh-tekuri/jsonschema` 不能直接承载；保留并在外层继续由自研解码器处理。
- `relay/requestplugin/pdf.go`：PDF 预检（页数/对象/流/ToUnicode 上限、CJK 解码、超时）基于 `ledongthuc/pdf` 的安全包装，暂无行为对等的纯 Go drop-in 库。
- `pkg/requestpatch/patch.go`：要求未触及 JSON 字节/数字格式/键序完全保留并带 copy 字节预算，`evanphx/json-patch` 会重编码破坏该语义。
- 前端 `web/src/features/pricing/lib/billing-expression/*` 与 `lib/billing-expr.ts`：与 Go 端 `pkg/billingexpr`（`expr-lang/expr`）的变量、时间函数、阶梯计费和条件展示强绑定；前端换通用表达式库需重写展示/求值语义，风险大于收益。
- `common/audio.go` 的 AAC ADTS 流式扫描与 Ogg/Opus 页扫描：ADR 过滤后的流式小解析器已具备 ID3 伪同步保护与内存上限；评估 `Comcast/gaad` 后因需整帧解析、无法保留流式与容错语义而放弃（`go mod tidy` 已清除该未用依赖）。
- `controller/astra_agent_model_stream.go` 的 SSE 行扫描、`controller/astra_agent_p10_review.go`（已用 `go-gitdiff`）、`controller/astra_agent_artifacts.go`（已用 `go-difflib`）、`pkg/egressauth/token.go` 自定义 HMAC token 格式：均为业务协议/预算边界内的小实现，无更优对等库。
- `web/src/lib/passkey.ts`（已用 `@simplewebauthn/browser`）、`password-strength-utils.ts`（已用 `@zxcvbn-ts/core`）、`turnstile.tsx`（已用 `@marsidev/react-turnstile`）、`common/limiter`（已用 `go-redis/redis_rate`）已在上一轮完成，不重复。

验证：`go mod tidy`、`go vet ./...`、`go test ./... -count=1` 全过；web `npm run typecheck`、`npm run lint`（0 error，仅既有 warning）、`npm run test`（12 文件 55 项）、`npm run build` 通过；真实 Chromium 验证 SVG 脚本/事件/外链清除与 `<use href="#...">` 保留。
