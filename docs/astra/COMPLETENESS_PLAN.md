# Astra 产品完整度总计划

Astra = **模型中转网关（Gateway）** + **Agent Harness / 工作台**。两条主线并行维护，不再只推进 Agent 侧。

- 中转网关完整度：[`GATEWAY_COMPLETENESS_PLAN.md`](./GATEWAY_COMPLETENESS_PLAN.md)
- Agent Harness 完整度：[`AGENT_MATURITY_PLAN.md`](./AGENT_MATURITY_PLAN.md)

## 当前总状态（2026-12-27，v1.10.2）

- 中转网关：协议入口、渠道适配、路由容错、计费配额、安全限流、运营后台、接入工具与文档均已复核；本轮补上 Anthropic `/v1/messages/count_tokens` 本地计数路由。
- Agent Harness：容器级隔离、独立/多 Worker 与自动扩缩容、符号/引用索引、Goal 验收、MCP/Skills/市场、通知/推送、企业 SSO/成本中心/审计导出、公开基准等已完成；剩余见下方清单。
- 全站视觉：入口页（v1.7.0）之外，公开内容页（文档/指南/帮助/关于/状态/协议/隐私）、登录后内页（密钥/钱包/积分/设置/工单/通知/管理后台）与 9 张图文教程截图全部统一到暖纸「纸面工作台」视觉体系，不再保留旧版页面样式。
- 性能与代码体检：v1.8.2 拆掉 `@/components/layout` 桶入口导致的整链打包；v1.8.4 页面切换改纯 CSS；v1.8.5 主样式表 preload + 启动屏即时绘制，慢速 4G 首屏约 3.0s→0.5s；v1.8.6 修复移动端 Toast 越界与登录错误提示；v1.9.0 全仓清理 212 个无消费者文件与未使用依赖，详情见 [`CODE_AUDIT_2026-12-27.md`](./CODE_AUDIT_2026-12-27.md)。
- 版本号：已切换为正常语义化版本 **v1.10.2**，规则见 [`VERSIONING.md`](./VERSIONING.md)。
- v1.10.2：修正任务详情执行步骤编号（后端 `index` 从 1 开始，不再额外 +1）。
- v1.10.1：修复 Agent 任务详情弹窗未挂载进 `SectionPageLayout.Content` 的问题，线上实测详情/步骤/产物与移动端展示正常；同步 nginx SPA 路由白名单加入 `/tasks`。
- v1.10.0 深挖补充：新增登录后可用的 **Agent 任务中心**（`/tasks`）——跨项目查看最近 100 条任务、按状态/关键词筛选、统计进行中/待审批/已完成与累计消耗、在站内直接查看任务详情/步骤/产物下载、二次确认停止活跃任务；同步删除旧版选项迁移与敏感词迁移启动路径，不再为历史数据保留迁移壳。
- 网站与程序优化记录：[`PERFORMANCE_OPTIMIZATIONS.md`](./PERFORMANCE_OPTIMIZATIONS.md)。

## Agent 剩余收尾项

- [ ] 原生桌面 / 移动端安装包发布流水线（Electron 打包、签名、发布；PWA/Web Push 已完成）
- [ ] 合规认证材料（SOC 2 / ISO 27001 等体系与审计材料）
- [ ] VSCode 插件（此前用户明确暂缓，待确认启动）
