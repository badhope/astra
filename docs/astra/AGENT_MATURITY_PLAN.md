# Astra Agent 成熟度补齐计划

目标：在保持「模型网关 + 多租户 Agent 平台」差异化优势的前提下，把 Agent 执行质量、隔离环境、客户端入口、生态与评测补齐到 Codex / ZCode / MonkeyCode 同一成熟度，并在模型成本治理、多租户运营、Agent 运维三处做深。

## P0：成熟度门槛（先做）

- [x] **Goal 目标模式与自动验收闭环**
  - 任务支持 `goal_mode / goal / acceptance_criteria / goal_status / verification`
  - 系统提示注入目标与验收标准
  - 新增 `verify_goal` 工具：必须逐项提交检查结果与证据，未通过不得 `finish`
  - 追问/续跑后自动重置为待验收
  - 验收：无人工介入完成目标 → 实际验证 → 通过后结束；未通过继续修复
- [ ] **沙箱出站网络策略**
  - 目前 shell/Python 为 `PrivateNetwork=yes` 完全断网
  - 增加本机出站代理（域名白名单、私网/元数据拦截、80/443）与依赖缓存
  - 任务沙箱只允许访问代理端口，默认仍断网
  - 验收：可访问 GitHub/PyPI/npm 白名单，无法访问内网与云元数据
- [x] **Agent 基准测试框架**
  - 新增 `cmd/xj-agent-eval`：批量提交任务、轮询结果、计算通过率/步数/耗时/成本
  - 支持登录令牌与项目 CI 令牌、Goal 模式验收、产物与结果断言
  - 样例任务集：`docs/astra/evals/smoke.json`
  - 后续补充真实仓库修复任务集与 CI 发布门禁
- [x] **非交互 CLI `exec`**
  - 新增 `xj-agent exec`：脚本/CI 非交互执行，默认 JSON 输出，支持 stdin、Goal 参数
  - 继续完善交互式 TUI、shell 补全与本地 diff 应用
- [ ] **许可与安装体验**
  - 明确 README 中 AGPL-3.0 与商业授权说明的冲突
  - 补一键安装、Docker Compose、演示环境与升级回滚文档

## P1：平台深度与生态

- [ ] 独立 Worker 服务、容器级任务隔离、多机调度与自动扩容
- [ ] LSP / 符号索引 / 仓库地图 / 项目长期记忆
- [ ] VSCode 插件、飞书/企微/钉钉 Inbound Bot Channel、GitHub App
- [ ] Skills / MCP / 工作流市场与连接器目录
- [ ] 需求/Spec → 任务 → 验收 → PR 全链路

## P2：超越点

- [ ] 多 Agent 团队协作、共享黑板、并行 worktree 自动合并冲突
- [ ] 网关感知的自动模型路由、失败降级、成本优化
- [ ] 原生桌面/移动端封装与推送通知
- [ ] 企业 SSO、审计导出、成本中心、合规与多租户隔离认证
- [ ] 公开基准成绩、社区插件生态与行业模板
