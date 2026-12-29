# Astra 全仓代码审计与清理记录（2026-12-27，v1.9.0）

## 范围与方法

- 后端：`go vet ./...`、`go build .`、`go vet ./controller ./router`、Telegram 认证相关单测；检索旧品牌与兼容垫片。
- 前端：`tsc -b`、`npm run build`、`vitest run`、`knip`、自建 import 可达性图（从 `main.tsx`、`routeTree.gen.ts`、`routes/**` 出发）、组件/依赖引用检查。
- 公网：首页、文档、模型广场、登录页桌面与移动端冒烟；版本与健康检查。

## 清理结果

| 项目 | 清理前 | 清理后 |
|---|---|---|
| `web/src` 源文件 | 734 | **522（-212 个无消费者文件）** |
| 删除源码体积 | — | **约 1.7 MB、55,942 行** |
| 未使用依赖 | `yace` | **已移除**（`bun.lock` 同步） |
| 主 CSS | 565.7 KB / 89.4 KB gzip | **523.0 KB / 83.5 KB gzip** |
| 前端构建产物体积 | 31,042.7 KB | **30,993.4 KB** |
| `knip` 未使用文件 | 205 | **0** |

### 删除的无意义旧代码

- 旧的后台系统设置页面整棵目录 `web/src/features/system-settings/**`（旧的 OAuth/Passkey/支付/模型倍率/渠道亲和等独立后台页，已被新版 `admin-console` 取代且无入口）。
- 旧 `model-pricing` 独立转换/货币选择目录、`channels`、`users`、`chat` 无消费者辅助模块。
- 旧布局壳组件：`app-header`、`app-sidebar`、`mobile-drawer`、`nav-group`、`nav-link-item`、`public-navigation`、`system-brand`、`top-nav`、旧的 `layout` 桶入口与 `system-settings.config`。
- 未使用的 `assets/custom` 布局/主题图标、`data-table` 旧 UI 套件里无消费者的导出、未使用的 `hooks/use-mobile`/`use-sidebar-*`、`context/layout-provider`/`search-provider`、`stores/pricing-preferences-store`、`json-editor/config-drawer` 等。
- `web/src/components/ui/combobox.tsx` 的旧 `options + allowCustomValue` 兼容分支及 `combobox-input.tsx` 整套已删除，只保留当前 Base UI Combobox 实现。
- `features/system-settings/request-policies/api.ts` 只保留被日志页实际用到的 `PolicyEvent`/`PolicyDecision` 类型，迁入 `features/usage-logs/types.ts` 后整目录删除。
- 根 README 中英两版的 Workbench 历史沿革段落删除，仓库不再保留旧桌面品牌叙事。
- 后端删除已退役的 Telegram 旧流程 410 垫片（`controller/telegram.go`、3 条旧路由、对应测试断言与前端错误码映射），统一走新的 OAuth 提供商流程。
- 删除远古一次性迁移脚本 `bin/migration_v0.2-v0.3.sql`、`bin/migration_v0.3-v0.4.sql`。
- Service Worker 缓存名从 `astra-shell-v28` 升级为 `astra-shell-v29`，清理旧静态缓存。

## 保留的“真实兼容”（不是垃圾）

- 上游模型中转协议的 OpenAI / Anthropic / Gemini / Responses 等多协议兼容与参数转换。
- 模型后缀历史别名解析（`-thinking` / `-nothinking` 等）与管理员已有渠道配置。
- 旧明文访问令牌的查看/撤销接口（安全迁移需要）。
- 用量日志里的旧字段/旧计费快照解析（历史账单核对需要）。
- 数据库旧列与 SQLite 持久化结构（线上已有数据，不做破坏性迁移）。

## 验证

- `go vet ./...`、`go build .`、`go vet ./controller ./router` 均通过；`go test ./controller -run TestTelegram -count=1` 通过。
- `tsc -b`、`npm run build`、`vitest run`（28 项）通过；公网冒烟无 pageerror/console error。
- 线上 `/api/status` 返回 **v1.9.0**，`/api/astra/health` 为 `operational`，GitHub / Gitee / GitCode 三端同步 tag `v1.9.0`。

## 仍可继续优化的后续项

- `knip` 仍报告约 329 个未使用的 export / 129 个未使用类型（多数为 UI 组件库的预留导出）；运行时不打包，暂不影响体积，可按页面逐步收敛。
- `web/src/i18n/locales/zh.json` 仍有 7,800+ 条翻译键（约 528 KB 源文件），其中不少对应老后台页面；后续可按当前页面拆分按需加载，进一步压首屏。
- 旧的 `astra-v4.css` / `astra-v6.css` 仍承担部分页面样式，未做整文件删除；后续可用视觉基线回归后逐步并入 `astra-workbench.css`。

## v1.10.0 继续深挖（2026-12-27）

- 继续按「没有老用户、不保留历史迁移壳」清理：删除 `model/frontend_option_migration.go` 与 `model/sensitive_word_migration.go` 及两份测试，移除 `main.go` 启动时的 `MigrateRetiredFrontendOptions` / `MigrateSensitiveWords` 调用；保留 `retiredThemeOptionKey` 跳过发布常量，当前选项表直接由当前版本读写。
- 模块完整度补充：新增 Agent 任务中心 `/tasks`，把原先散落在通知/对话里的任务状态提升为全局运营视图；后端任务列表接口增加 `limit`（1–100）。详见 [`AGENT_MATURITY_PLAN.md`](./archive/AGENT_MATURITY_PLAN.md)。
- 已知下一批缺口（待排期）：管理后台「系统设置」目前只覆盖站点/文案/支付基础字段，OAuth/SAML、邮件、限流等高级配置仍只有 API，没有新版后台 UI；Agent 任务中心下一阶段可补服务端分页、审批直接处理、失败重试与批量操作。

## v1.10.1 修复

- 将 Agent 任务详情 `Dialog` 移入 `SectionPageLayout.Content` 内（该布局只渲染插槽内容，直接作为顶层兄弟节点会被忽略）。
- 生产 nginx 站点 SPA 路由白名单补充 `tasks`，直接访问 `https://astra.badhope.top/tasks` 不再 404。

## v1.10.2 修复

- 任务详情执行步骤编号直接使用后端 1 起始的 `step.index`，避免步骤显示从 2 开始。

## v1.11.0 模块补充（2026-12-27）

- 管理后台系统配置中心：新增 `web/src/features/admin-console/settings-tab.tsx`，将配置分为站点与文案、登录与安全、邮件发送、第三方登录（GitHub/OIDC/Discord）、企业 SSO（SAML）、额度与限流、在线支付 7 类；`GetOptions` 为 SMTPToken/EpayKey/GitHubClientSecret/TurnstileSecretKey/ResendApiKey/OIDC/Discord secret/epay 私钥附加只读 `...Configured` 标记，避免返回明文同时可显示配置状态；保存时普通字段先于启停开关，保证同次填密钥再启用可通过后端校验。
- Agent 任务中心二期：详情弹窗接入审批/提问交互，支持工具批准、记住本任务、拒绝，以及输入或选择选项回答用户问题；终态任务支持「再次运行」。

## v1.11.1 / v1.11.2 全站界面巡检修复（2026-12-27）

- 全量截图巡检桌面 1440 / 手机 390 共 92 个页面状态，补扫 320/360/768 宽度、移动登录后 31 个页面、模型详情/密钥/工单/密码/系统设置等弹窗与深色关键页；截图目录 `astra-mockups/ui-audit-20261227/`。
- 修复：手机顶栏品牌与通知/钱包按钮在 ≤360px 重叠；移动抽屉「最近对话」与导航标签重叠；个人资料页余额/总用量统计在手机端被省略号截断；管理后台移动端改为横向胶囊导航并隐藏操作引导；模型广场工具栏窄屏换行（v1.11.2 修正 `.astra-chip-row` 选择器并清除旧横滑负边距）。详见 `docs/astra/UI_AUDIT_2026-12-27.md`。
- v1.11.3 追加：模型广场分类 chips 移动端换行；通知角标上移缩小并露出铃铛图标。
