# Astra 产品完整度总计划

Astra = **模型中转网关（Gateway）** + **Agent Harness / 工作台**。两条主线并行维护，不再只推进 Agent 侧。

- 中转网关完整度：[`GATEWAY_COMPLETENESS_PLAN.md`](./GATEWAY_COMPLETENESS_PLAN.md)
- Agent Harness 完整度：[`AGENT_MATURITY_PLAN.md`](./AGENT_MATURITY_PLAN.md)

## 当前总状态（2026-12-27，v1.8.6）

- 中转网关：协议入口、渠道适配、路由容错、计费配额、安全限流、运营后台、接入工具与文档均已复核；本轮补上 Anthropic `/v1/messages/count_tokens` 本地计数路由。
- Agent Harness：容器级隔离、独立/多 Worker 与自动扩缩容、符号/引用索引、Goal 验收、MCP/Skills/市场、通知/推送、企业 SSO/成本中心/审计导出、公开基准等已完成；剩余见下方清单。
- 全站视觉：入口页（v1.7.0）之外，公开内容页（文档/指南/帮助/关于/状态/协议/隐私）、登录后内页（密钥/钱包/积分/设置/工单/通知/管理后台）与 9 张图文教程截图全部统一到暖纸「纸面工作台」视觉体系，不再保留旧版页面样式。
- 性能：v1.8.2 拆掉 `@/components/layout` 桶入口导致的后台布局/系统设置整链打包，公开页与登录后内页减少约 336 KB（gzip）脚本；教程截图懒加载，滚动顶栏去掉模糊合成层；v1.8.3 模型广场默认分页 20→12；v1.8.4 页面切换去掉 motion 与整页 blur 动画，改纯 CSS opacity/transform；v1.8.5 主样式表改为 preload 非阻塞加载，内联启动屏先绘制、CSS 就绪后无闪屏接管；v1.8.6 修复移动端 Toast 被顶出视口与登录错误提示不完整，登录失败改为表单内联错误条并附重置密码入口。
- 版本号：已切换为正常语义化版本 **v1.8.6**，规则见 [`VERSIONING.md`](./VERSIONING.md)。
- 网站与程序优化记录：[`PERFORMANCE_OPTIMIZATIONS.md`](./PERFORMANCE_OPTIMIZATIONS.md)。

## Agent 剩余收尾项

- [ ] 原生桌面 / 移动端安装包发布流水线（Electron 打包、签名、发布；PWA/Web Push 已完成）
- [ ] 合规认证材料（SOC 2 / ISO 27001 等体系与审计材料）
- [ ] VSCode 插件（此前用户明确暂缓，待确认启动）
