# Astra 网站与程序优化记录

## v1.9.0（2026-12-27）

- **全仓代码体检与旧代码清理**：`go vet ./...` 通过；前端通过 `knip` + import 可达性检查，删除 **212 个无消费者源文件**（约 1.7 MB / 55,942 行），移除未使用依赖 `yace`，`web/src` 由 734 个文件收敛到 522 个；主 CSS 从 565.7 KB（89.4 KB gzip）降到 523.0 KB（83.5 KB gzip）。
- 删除旧后台系统设置整棵目录、旧 model-pricing/channels/users/chat 辅助模块、旧布局壳组件与旧 Combobox 兼容分支；迁走日志页仍需的 Policy 类型后删除整个旧目录；删除 README 中英旧 Workbench 沿革段落与远古迁移 SQL；删除已退役的 Telegram 旧认证 410 垫片及旧路由。
- 保留真正需要的兼容：上游多协议适配、模型历史后缀别名、旧访问令牌撤销、历史日志字段、SQLite 数据迁移；详细审计清单见 [`CODE_AUDIT_2026-12-27.md`](./archive/CODE_AUDIT_2026-12-27.md)。
- 验证：`tsc -b`、`npm run build`、`vitest run` 28 项、`go build`、`go vet`、Telegram 单测通过；线上 `/api/status` 返回 v1.9.0。

## v1.8.6（2026-12-27）

- **登录失败反馈重做**：登录表单新增 `role="alert"` 内联错误条，失败原因直接贴在输入框下方，不再只依赖一闪而过的 Toast；区分「活跃登录会话已达上限」（附“去重置密码并退出全部设备”链接）、短时登录次数上限、用户名/邮箱或密码错误、429 风险限制和网络失败；账号输入框下补充「填写用户名或注册邮箱，不是显示名称/昵称」提示。
- **移动端 Toast 位置修复**：删除旧样式中把 top-center Toast 强行挪到屏幕底部 `bottom:18px` 的规则（移动端会被顶出视口，只剩一条边）；现在统一顶部居中并适配安全区，手机端左右 12px 满宽，关闭按钮固定在卡片右上角，桌面保持居中窄条。
- **登录会话上限排障**：线上管理员账号因历史自动化/探针会话占满 `USER_SESSION_ACTIVE_LIMIT=10` 触发 409 `AUTH_SESSION_LIMIT`；已撤销 8 条 curl/探针/旧 IP 会话并保留真实设备会话，同时把 API 实例环境的上限恢复为默认 50，避免正常设备被自动化残留挤掉登录名额。实测邮箱+密码登录成功，用昵称登录会返回“用户名或密码错误”的明确提示。
- 验证：typecheck、build、28 项测试通过；登录失败/成功路径、移动端与桌面 Toast 定位在线上实测。

## v1.8.5（2026-12-27）

- **首屏不再等整包 CSS 才绘制**：构建后处理 `web/scripts/optimize-boot-css.mjs` 把主样式表从渲染阻塞的 `<link rel="stylesheet">` 改为 `rel="preload"` + onload 切样式表，并保留 `<noscript>` 回退；`data-astra-css-ready` 属性就绪前 `#root` 保持隐藏、内联暖纸启动屏保持显示，避免未样式化闪屏或主题 class 被覆盖导致内容不显示。
- 效果：慢速移动网络下 88 KB gzip 的主 CSS 不再和 500 KB+ JS 抢首绘时机，HTML 到达即可先画出品牌启动屏；等 CSS 就绪后 React 正常接管，无 FOUC。
- 验证：本地与公网 `/`、`/docs`、`/models` 均确认 `data-astra-css-ready` 已置位、`#root` 可见、启动屏在 React 挂载后隐藏、无报错。

## v1.8.4（2026-12-26）

- **页面切换改纯 CSS，去掉整页模糊动画**：`page-transition.tsx` 不再依赖 `motion/react`，`PageTransition` / `AnimatedOutlet` / `FadeIn` 改用 opacity + transform 的 CSS keyframes，保留 `prefers-reduced-motion` 降级。公开页与模型广场/文档/接入中心不再加载约 94 KB 原始体积的 motion 运行时，也不再在每次进入页面时对整页做 `filter: blur(4px)` 合成动画，降低中低端手机切换与滚动时的重绘开销。
- **修正 v1.8.3 性能记录**：模型广场默认每页 20→12 的收益是减少首屏卡片/线路行渲染量，实测单独长任务未明显下降，不夸大为已解决长任务。
- 验证：typecheck、build、28 项测试通过；公网 `/docs`、`/models` 脚本数量与传输体积进一步下降。

## v1.8.3（2026-12-26）

- **模型广场默认分页 20 → 12**：减少首屏卡片、线路行与图标渲染量约 40%，分页、筛选、详情抽屉、速度榜功能不变。
- 验证：typecheck、build、28 项测试通过；公网 `/models` 桌面与 390px 手机正常渲染、分页可切换。

## v1.8.2（2026-12-26）

- **拆掉布局巨无霸 barrel，页面首屏脚本大幅瘦身**：17 个页面原先从 `@/components/layout` 桶入口只取 `PublicLayout` / `SectionPageLayout` / `AuthenticatedLayout`，却把 `AppSidebar`、`SYSTEM_SETTINGS_VIEW`、`use-sidebar-view`、模型定价与系统设置注册表等整条后台依赖链一起打进公共 chunk；全部改为按需直引后，`/docs`、`/models`、`/developer` 及所有登录后内页不再加载约 336 KB（gzip）的后台布局/系统设置脚本，剩余公共补充 chunk 约 60–70 KB（gzip）。
- **教程截图延迟加载**：`doc-visual-guide.tsx` 的步骤截图与手机截图补上 `width/height` 与 `loading="lazy"`、`decoding="async"`，首屏不抢带宽且减少布局抖动；放大图保留实际尺寸属性。
- **滚动降负载**：顶部粘性栏去掉 `backdrop-filter: blur(10px)`，改为 97% 不透明暖纸底，避免滚动时持续合成模糊层。
- 验证：typecheck、build、28 项测试通过；公网 `/docs`、`/models` 首屏脚本传输体积与加载耗时对比见发布报告。

## v1.8.1（2026-12-26）

- **9 张图文教程截图全部换新**：`web/src/assets/tutorial/{home,models,access,keys,playground,wallet,support,mobile-home,mobile-keys}.webp` 全部替换为暖纸「纸面工作台」新界面线上实拍（1280×800 桌面 / 390×844 手机）；教程卡片不再展示旧侧栏、旧版首页和旧白底页面。
- 截图覆盖：总览、模型广场、接入中心、API 密钥、API 调试台、钱包、客服工单、手机首页与手机密钥页；体积保持 26–69 KB/张，不拖慢文档首屏。
- 验证：线上 `/docs`、`/help`、`/guide` 教程图回读已换成新界面，公网版本 `/api/status` 返回 v1.8.1。

## v1.8.0（2026-12-26）

- **旧页面全量刷成新视觉**：在 `astra-workbench.css` 为公开内容页（`.astra-v-shell[data-active='doc']` 下的文档、指南、帮助、关于、协议、隐私、工单、服务状态）追加暖纸点阵底、透明化 `cosmic-doc-sheet`、宋体大标题、卡片/代码块/目录统一变量；图文教程组件 `.xvg` 也用一套暖纸卡片 token，并补齐深色适配。
- **登录后内页统一**：钱包、签到积分、API 密钥、设置（资料/安全/通知/偏好）、通知中心与管理后台统一到暖纸背景、宋体标题、钴蓝强调色与卡片阴影；积分页从金色主题改为全站钴蓝，设置页 tabs/卡片/资料头统一，`x6-page` 旧页面只保留业务结构、不再有旧白底/亮蓝按钮。
- **旧数据文案清理**：公开文档与客户端工具页仍写着「80+ 国内外客户端/工具」，统一改成真实目录数 **86**。
- **图文教程组件换肤**：`doc-visual-guide.tsx` 的 `.xvg` 教程卡片合并到暖纸卡片 token（宋体标题、钴蓝 kicker、浅底卡片、深色适配），为下一步替换 9 张旧 UI 截图做好容器样式。
- 验证：typecheck、build、28 项测试通过；公开内容页桌面/390px 手机/深色零横向溢出，登录后密钥/钱包/积分/设置页新样式逐页截图验收。

## v1.7.0（2026-12-26）

- **入口界面按确认稿整体改版**：新增 `astra-workbench.css` 暖纸/墨黑/钴蓝设计 token 与「纸面编辑」视觉系统；标题改用 Noto Serif CJK SC，卡片/筛选/代码块/表单统一到暖纸卡片语言，深色主题同步适配。
- **壳层与导航重组**：桌面侧栏从 7 个平铺入口改为「工作台 / 探索 / 接入 / 账户」4 组并新增「总览」；移动端底部导航固定为「首页 / 模型 / 接入 / 工具 / 我的」，把接入中心与客户端工具提到手机首屏；顶栏改为 `Astra / 页面` 面包屑并统一移动端品牌头。
- **总览工作台首页**：重做 `astra-home` 为「一个入口进入全部模型与工具」总览——对话入口卡 + API 三步接入卡并排，模型线路 / 工具数 / 每日免费 20 次来自真实站点数据，四张快捷卡直达模型广场、客户端工具、钱包与签到，底部保留新手指南 / API 文档 / 速度榜 / 服务状态入口。
- **模型广场**：新增 MODEL ATLAS 标题与模型/免费/线路统计，卡片网格从 3 列改 2 列宽松布局，线路行改为独立浅底卡片，价格/输出价/可用状态放大，筛选与工具栏保留全部筛选、分页、详情抽屉与速度榜功能。
- **接入中心**：重做页面为三步接入 stepper（创建密钥 → 选协议 → 发请求验证），协议可切换查看并复制对应 Base URL，代码示例保留 cURL/Python/OpenAI JS 切换与复制；下方保留账户四项统计、真实密钥列表、端点速查与全部 7 个常用入口 / 3 个扩展入口，空密钥与加载态给出明确操作。
- **客户端与工具**：顶部改为三步接入说明 + OpenAI / Anthropic 协议卡（可复制 Base URL），去掉占位左侧目录改为横向锚点；86 个工具目录改 3 列大卡片并保留搜索、类别与地区筛选；WorkBuddy / ZCode / Codex / CC Switch / Claude Code 详细步骤与协议速查全部保留并统一视觉。
- 保留聊天页原有功能与交互，侧栏同步使用分组导航与品牌副标；验证：typecheck、build、28 项测试通过，入口页桌面/390px 手机零横向溢出、复制/搜索/协议切换/详情抽屉/移动端导航均实测通过。

## v1.6.0（2026-12-26）

- **公开内容准确性全面刷新**：全站文档/帮助/新手指南/关于页把过期「登录用户每天免费 100 条」统一改为线上真实值 20 条（游客 20 条、单模型全站 200 条/天），积分中心与算力池组件读取 `free_daily_limit` 并同步文案；首页 OG/Twitter 描述由 100 次改为 20 次；i18n 中文文案同步。
- **文档 API 示例校准到在售模型**：`deepseek-v4-flash-DR`→`deepseek-v4-flash-A6`、`gpt-image-2.6-TO`→`gpt-image-2.6-BI`、`claude-sonnet-5-5-HP`→`claude-sonnet-5-5-CO`；补充 `/v1/messages/count_tokens` 说明与 curl 示例（本地计数、不扣余额、不占每日额度）。
- **SEO/AI 抓取入口清理**：服务器 `robots.txt` 的 Sitemap 仍是旧 xingji 域名、`llms.txt` 仍是「星际」旧品牌文案；现将 `robots.txt` 与新版 `llms.txt` 纳入 `web/public` 并加入部署同步白名单，`robots.txt` 指向 `https://astra.badhope.top/sitemap.xml`，`llms.txt` 更新为 Astra 并补充 `/apps`、Messages / count_tokens 说明；服务器 sitemap 生成器增加 `/apps`。
- **主题首屏键修正**：`index.html` 两段首屏主题脚本仍读取旧 `newapi:theme:v1:mode` / 旧多键兼容，统一改为 Astra 的 `astra:theme:v1:mode`，与 `theme-storage.ts` 及主题 Provider 对齐，避免首屏闪错主题。
- **UX/可读性**：客户端工具目录（/apps）放大说明、卡片、标签、搜索与复制/链接触控区域（移动端复制与链接 ≥34px），价格口径 summary 增加点击热区；`route-meta` 为 `/support` 补标题并允许收录、`/status` 补标题并标记 noindex。
- **死代码与缓存**：删除 12 个未使用的旧品牌图标（Docker/Facebook/Figma/GitLab/Gmail/Medium/Notion/Skype/Slack/Trello/WhatsApp/Zoom）及其 barrel 导出；Service Worker 缓存名 `astra-shell-v28`。
- 前端 typecheck、build 与 28 项测试通过；公开仓 GitHub/Gitee/GitCode v1.6.0 同步。

## v1.5.1（2026-12-26）

- **剪贴板实现彻底统一**：把 `key-tools`、管理后台、公益账号、对话流、自动化任务、任务内联卡片、密钥页、调试台、钱包与模型详情里剩余的 8 套手写复制逻辑全部收敛到共享的 `copy-to-clipboard` 封装，前端不再存在任何 `document.execCommand('copy')` 手写降级路径。
- **移除旧主题存储兼容**：`theme-storage.ts` 不再读取/清理 `newapi:theme:v1:*` 旧键，只保留 Astra 自己的 `astra:theme:v1:*` 主题偏好。
- **删除废弃默认导出**：移除 `use-dialog` 的旧默认导出，相关调用方统一改为具名导入 `useDialogState`。
- 附件、对话与线程的本地 id 统一改用浏览器标准 `crypto.randomUUID()`，去除剩余 `Math.random()` 手写 id。
- 前端 `npm run typecheck`、`npm run build` 与 SSE 单测通过；版本推进为 `v1.5.1`。

## v1.5.0（2026-12-26）

- **Markdown 图表改用 Mermaid 生态**：删除 `markdown.tsx` 里手写的 flowchart / sequence 解析器与 SVG 排版引擎（约 410 行），支持标准 ` ```mermaid ` 代码块，按需懒加载 Mermaid（securityLevel: strict），仅在消息含图表时下载图表 chunk；支持明暗主题、出错时自动保留原始代码块。
- **XLSX 附件解析改用 `read-excel-file`**：替换手写的 SheetJS/XML 单元格解析（约 75 行），支持多工作表、日期单元格与文本截断。
- **剪贴板复制统一到 `copy-to-clipboard`**：`copy-to-clipboard.ts` 只保留薄封装，接入页与工具目录移除重复的 `execCommand` 手写降级逻辑。
- 新增依赖彼此隔离在懒加载 chunk 中，公共首屏脚本不变；前端类型检查、构建与 SSE 单测通过。

## v1.4.0（2026-12-26）

- 清理旧兼容与死代码：移除前端 `legacy-route.ts` 旧路由重定向解析（旧 `/console/*` 兼容表）；删除未使用的旧版 Footer、旧版模型卡片、模型性能徽标与 pricing barrel；Service Worker 缓存名从旧前缀刷新为 `astra-shell-v27`。
- 用开源生态替换手写：对话流式 SSE 分帧从手写 `handleLine/dispatchEvent` 改用 `eventsource-parser`（MIT，v3.1.0），补齐分片/多行 data/注释/RETRY 标准解析，并新增 `stream.test.ts` 两个单测覆盖流式与 JSON 错误；移除从未使用的 `sse.js` 依赖。
- 清理 package 旧依赖：移除 `@tanstack/react-virtual`、`ai`、`auto-skeleton-react`、`input-otp`、`nanoid`、`next-themes`、`react-resizable-panels`、`recharts`、`stream-markdown-parser`、`tokenlens`、`use-stick-to-bottom`、`yaml`、`@xyflow/react`、`embla-carousel-react` 等未使用依赖；补声明实际使用的 `jszip`。
- 同步刷新版本/计划文档中的过期版本号与旧品牌描述。

## v1.3.2（2026-12-26）

- 修复状态页「自动备份」长期误报：健康检查原先只扫 `/opt/astra/backups/*.db`，未识别 infra-ops 私人仓中的每日加密快照 `one-api-YYYYMMDD.db.gz.enc`；现同时按日期文件名识别明文/加密快照并取最新，新增两份单元测试覆盖新鲜与过期判断。
- 将库中最后 1 条遗留明文 API 令牌迁移为 `enc:v1:` AES-GCM 密文并补齐 key_hash，恢复演练 7 项检查全部通过（此前 API Key 全量加密为 false）。
- 重新生成本日加密快照并实测 `/api/astra/health`：备份、恢复演练与整体状态恢复正常。
- 修正 `service/text_quota_test.go` 固定计费测试数据的 aff_code 唯一值，减少 SQLite 测试误报（完整 service 测试仍需本机 `/etc/astra-token.key` 环境）。

## v1.3.1（2026-12-26）

- 定位并拆掉公共页首屏的隐藏重量级依赖：`NotificationBell` 引入 `agent.tsx`（含 Markdown/KaTeX），导致所有公开页面都要下载约 201KB gzip 的公共 chunk。现已把请求工具 `agentJson` 抽到独立轻量模块 `agent-json.ts`，并让通知内容渲染与首页对话页按需加载。
- 公共页初始脚本从约 `xq9 201KB + index 244KB` 降到 `zk 99KB + index 231KB`（gzip 传输量约减少 115KB / 26%），KaTeX、marked、DOMPurify 只在打开公告、分享页或对话页时加载。

## v1.3.0（2026-12-26）

- 客户端与接入工具目录从 53 个扩充到 **86 个**，补齐更多国内外聊天客户端（TypingMind、BetterChatGPT、Chatbot UI、SillyTavern、沉浸式翻译、Bob）、编程 Agent（OpenHands、Goose、Kilo Code、Qwen Code）、API/SDK（Apidog、Reqable、Yaak、Thunder Client、HTTPie、OpenAI Go/Java SDK、Vercel AI SDK、LiteLLM）、自动化/知识库（FastGPT、MaxKB、RAGFlow、Langflow、LangBot、AstrBot）以及模型平台入口（DeepSeek、Moonshot/Kimi、MiniMax、OpenAI、Anthropic、Google AI Studio、Groq、Together AI）。
- 全站相关入口文案由「50+」统一更新为「80+」，目录仍支持搜索、类别与国内外筛选。
- 模型广场手机端「筛选」按钮触控高度提升至 40px。

## v1.2.1（2026-12-26）

- 继续放大模型广场手机端筛选/排序/单位/视图切换与「展开线路」按钮的触控区域到 40px 以上，并让视图切换容器随之增高。

## v1.2.0（2026-12-26）

### 模型广场首屏减重

- `/models` 的模型详情抽屉（含 CodeMirror 代码块与 VChart 图表）改为按需加载，只有打开模型详情时才下载对应代码。
- 模型详情里的「性能」「API」页签改为独立懒加载：性能图表与调用示例代码块只在切到对应页签时加载。
- 速度榜 `RankingsBoard` 改为按需加载，仅访问 `/models?board=speed` 时加载榜单图表。
- 路由进入时并行触发 `/api/pricing` 预取，与 `/api/status` 权限检查同时进行，减少一次串行网络往返。

### 移动端触控与可读性

- 手机端顶部导航按钮与充值入口高度提升到 40px。
- 模型广场筛选胶囊、接入工具复制按钮、图文教程展收按钮等触控目标提升到 36–40px。

### 中转兼容性与配额口径

- Anthropic `/v1/messages/count_tokens` 在网关层绕过免费模型日限额、付费余额门禁与站点模型日限额：token 计数是本地计算，不应被当作模型调用拦截。
- Anthropic 路径的错误响应统一补齐顶层 `"type":"error"`，并将内部错误码映射为 Anthropic 错误类型；OpenAI 兼容路径保持原响应结构。
- 清理用户已删除后遗留的孤儿 API 令牌（共 34 条），数据库 `quick_check` 通过。
