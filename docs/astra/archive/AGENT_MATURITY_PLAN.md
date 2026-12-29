# Astra Agent 成熟度补齐计划

> 完整度总计划见 [`COMPLETENESS_PLAN.md`](./archive/COMPLETENESS_PLAN.md)；中转网关部分见 [`GATEWAY_COMPLETENESS_PLAN.md`](./archive/GATEWAY_COMPLETENESS_PLAN.md)。

目标：在保持「模型网关 + 多租户 Agent 平台」差异化优势的前提下，把 Agent 执行质量、隔离环境、客户端入口、生态与评测补齐到 Codex / ZCode / MonkeyCode 同一成熟度，并在模型成本治理、多租户运营、Agent 运维三处做深。

## P0：成熟度门槛（先做）

- [x] **Goal 目标模式与自动验收闭环**
  - 任务支持 `goal_mode / goal / acceptance_criteria / goal_status / verification`
  - 系统提示注入目标与验收标准
  - 新增 `verify_goal` 工具：必须逐项提交检查结果与证据，未通过不得 `finish`
  - 追问/续跑后自动重置为待验收
  - 验收：无人工介入完成目标 → 实际验证 → 通过后结束；未通过继续修复
- [x] **沙箱出站网络策略**
  - 新增独立 `cmd/astra-egress-proxy`：域名白名单、仅 80/443、公网 IP 校验，拒绝回环/内网/CGNAT/链路本地/云元数据
  - 沙箱改为 `PrivateNetwork=no` + `RestrictAddressFamilies=AF_INET AF_INET6` + `IPAddressDeny=any` + 仅放行 `127.0.0.99:3128`
  - 注入 `HTTP_PROXY` / `HTTPS_PROXY` / `ALL_PROXY` 及小写变量；直连网络仍被阻断
  - 提供 `scripts/install-egress-proxy.sh` 系统服务安装脚本与 `docs/astra/SANDBOX_NETWORK.md`
  - 验收：沙箱经代理访问 GitHub 返回 200，经代理访问内网返回 403/失败，不设代理直连内网与外网均失败
  - [x] 依赖缓存与任务级白名单：按用户隔离 pip/npm/go/uv/yarn 缓存并限制总量自动清理；任务可配置最多 20 个额外出站域名，API 用 HMAC 令牌注入代理，代理校验签名/有效期后合并白名单，伪造或过期令牌直接 407；详见 `docs/astra/SANDBOX_NETWORK.md`
- [x] **Agent 基准测试框架**
  - 新增 `cmd/astra-agent-eval`：批量提交任务、轮询结果、计算通过率/步数/耗时/成本
  - 支持登录令牌与项目 CI 令牌、Goal 模式验收、产物与结果断言
  - 样例任务集：`docs/astra/evals/smoke.json`
  - CI 发布门禁：`astra-agent-eval --min-pass-rate` 阈值控制，输出 `ci_gate` 与退出码，可直接接入 CI
  - 后续补充真实仓库修复任务集
- [x] **非交互 CLI `exec`**
  - 新增 `astra-agent exec`：脚本/CI 非交互执行，默认 JSON 输出，支持 stdin、Goal 参数
  - [x] 交互式 TUI、shell 补全与本地 diff 应用：新增 `astra-agent tui`（行编辑/历史/Tab 补全、会话内项目/模型/模式/白名单/Goal 设置、任务跟踪与审批、检查点 diff）、`completion bash|zsh|fish`，以及 `resume`（断点续跑）与 `checkpoints` / `diff` 命令（支持 `--checkpoint`、`--against`、`--stat`、`--json` 与 `--apply` 原子应用标准 git patch，拒绝二进制/截断/不安全路径）；详见 `docs/astra/CLI.md`
- [x] **许可与安装体验**
  - 统一 README 中英文说明：AGPL-3.0 允许商业使用，保留上游署名与开源义务；商业支持/定制/品牌授权另行沟通
  - `docker-compose.yml` 改为本地构建 Astra 镜像，`docker compose up -d --build` 一键启动
  - 增加沙箱出站代理安装脚本与部署文档，完善系统依赖说明
  - [x] 离线安装包与演示环境模板：新增 `scripts/build-offline-bundle.sh`（交叉构建内嵌前端的 `astra`、`astra-agent`、`astra-egress-proxy`，打包安装器/systemd 模板/文档并生成 SHA256）、`deploy/offline/install.sh`（完整性校验、用户与目录、随机 `SESSION_SECRET`、SQLite 默认、蓝绿无关的离线升级、可选沙箱出站代理服务），以及 `deploy/demo/docker-compose.demo.yml` 与 `scripts/demo.sh` 一键本地演示环境；详见 `deploy/offline/README.md`、`deploy/demo/README.md`

## P1：平台深度与生态

- [x] **后台命令状态持久化与跨 Worker 恢复**
  - `run_command(background=true)` 的后台任务元数据落盘到工作区 `.astra_bg/<taskId>-<seq>.json`（原子写入、校验 unit/log 路径），服务重启或多 Worker 切换后 `task_output` / `task_stop` 仍可恢复查看与停止，不再依赖进程内 map 和自增计数器
  - 后台 ID 改为 `<taskId>-<seq>` 跨任务隔离，启动前扫描元数据/日志/脚本避免重启后 systemd unit 重名；任务结束、失败、取消与 Worker 重启时按元数据清理所有遗留后台 unit
  - 加固 `.astra_bg` 目录与日志/元数据文件读取：拒绝符号链接目录、`O_NOFOLLOW` 打开、校验元数据字段，防止沙箱内替换目录后宿主读取或删除任意文件；补元数据恢复、跨任务隔离、篡改拒绝与符号链接拒绝单测

- [x] **运行目录、密钥文件与 systemd 单元去旧品牌化**
  - 代码默认路径统一迁移为 `/opt/astra`（产物、技能、MCP OAuth、CLI、active_port、静态行情、公益账号视图、备份、定价备份、财务种子数据），token 密钥默认路径迁移为 `/etc/astra-token.key`
  - 生产服务器同步完成运行目录、`/etc` 配置、systemd 单元与 nginx 静态/鉴权/stream 配置向 `/opt/astra`、`/etc/astra-*`、`astra-*` 的迁移；旧目录、旧单元与旧备份单元文件不保留
- [x] **公开页面与客户端接入配置旧品牌清理**
  - 「客户端与接入工具」页眉统一为 `ASTRA DOCS`；Codex 配置修正 `model_provider` 与 `[model_providers.astra]` 不一致的问题，并去掉旧 API Key 环境变量名
  - Bot/Webhook 页面默认提及、提交状态上下文、webhook 示例路径和 MCP 配置片段里的旧名全部改为 `astra`；审查规则说明统一为 `.astra/review.json`，后端不再读取旧配置
  - `astra-agent init-ci` 生成的 GitHub Actions / GitLab CI 模板移除 `XINGJI_BASE_URL`、`XINGJI_CI_TOKEN`、`XINGJI_PROMPT` 旧变量回退，并修正 GitHub Actions 默认地址为合法单引号表达式
- [x] **评测 CLI 与项目 CI 链路修补**
  - 修复 `astra-agent-eval` 使用 `astraci_` 项目 CI 令牌时创建任务走 `/api/astra/agent/ci/tasks`、轮询却仍访问 `/api/astra/agent/tasks/:id` 被仪表盘鉴权拒绝的问题；统一由 `taskDetailPath` 生成轮询路径，并补单测
  - 项目 CI 创建任务接口与 `astraAgentCreateAutomationTask` 补齐 `goal_mode / goal / acceptance_criteria` 字段与持久化，未填写目标时自动回退为任务描述，超长（>4000 字）拒绝；CI 令牌下的 `astra-agent exec --goal` 与 `astra-agent-eval` 的 Goal 任务不再被静默降级
  - 新增 `docs/astra/evals/README.md`，记录评测 CLI 用法、任务集字段、判定规则、CI 门禁与 CI 令牌 Goal 支持，并在 README 与 CLI 文档补充入口
- [x] **质量门禁与路由策略修补**
  - 修复系统设置「认证与登录」页 `OAuthSection` 在 `form` 初始化前读取 `form.watch` 导致的运行时崩溃，并补齐全部 TypeScript 错误；前端 `typecheck` / `build:check` 原本调用不存在的 `bun check -b`，改为 `tsc -b` 并锁定 TypeScript 5.9.3，前端测试补齐缺失的 `src/test-setup.ts`
  - 补齐 SAML 匿名登录路由的访问令牌豁免声明与管理员自检接口 `GET /api/option/saml/test` 的 `option:read` 作用域；同步插件保留键清单（admin/developer/notifications/points/settings），避免 JS 插件键与宿主控制台路由冲突
- [x] **管理员全量豁免与免费资源池治理**
  - 管理员（role >= 10）除免费模型每日额度外，同时豁免模型请求频次限流、Agent 每日任务/追问额度、活跃任务与同优先级并发上限、个人项目上限；系统槽位仍保留全站物理容量约束，避免管理员占满 Worker。角色判断兼容上下文与数据库直查，事务内复用同一连接，SQLite 下不会因二次查 `users` 表锁死
  - 后台用户列表、对话分支与配额卡片对管理员负值上限展示“不限”；免费模型池渠道 `abilities` 按渠道当前分组与模型清单全量对账刷新，清除陈旧残留并补齐缺失项
- [x] 独立 Worker 服务、容器级任务隔离、多机调度与自动扩容
  - [x] 独立 Worker 进程：`new-api agent-worker`，共享 DB 队列、Worker 注册/心跳、SIGTERM 优雅下线，支持 `ASTRA_AGENT_WORKER_NAME`、`ASTRA_AGENT_WORKER_DISABLED`
  - [x] 生产常驻独立 Worker：systemd `astra-agent-worker` 与 API 内置 Worker 并存兜底；队列按 DB 原子领取，可横向增加 Worker（多机需共享 `/var/lib/astra-agent-runs` 与 `/opt/astra/agent_artifacts`）
  - [x] 容器级任务隔离：新增 bubblewrap 容器后端（`ASTRA_AGENT_SANDBOX_BACKEND=auto|bwrap|systemd`，默认 auto：已安装 bwrap 时优先容器隔离，缺失回退 systemd；显式 bwrap 缺失 fail closed）；`run_command` 前后台、`run_python`、`read_pdf` 统一经 `bwrap` 创建 PID/IPC/UTS/cgroup 命名空间，最小只读根文件系统仅挂载 `/usr` 与白名单 `/etc` 文件、独立 `/dev`/`/proc`/`/tmp`、工作区映射 `/work`，外层 systemd cgroup 限额与出站代理白名单保持不变；生产已安装 bubblewrap 并补容器逃逸/路径隔离/环境路径重写/缓存目录绑定/显式后端缺失 fail-closed 测试
  - [x] 本地 Worker 自动扩缩容与多机调度接入：新增 `cmd/astra-agent-autoscaler`（队列感知、在线 Worker 统计、冷静期缩容、--once/--dry-run 与 systemctl 集成单测）；新增 `ASTRA_AGENT_WORKER_MAX_TASKS` 限制单 Worker 并发；新增 `astra-agent-worker@.service` 模板、`astra-agent-worker-autoscaler.service` 与 `scripts/install-worker-autoscaler.sh`；多机共享 `/var/lib/astra-agent-runs`、`/opt/astra/agent_artifacts`、数据库租约与出站代理契约见 `docs/astra/WORKER_AUTOSCALE.md`；生产实测临时队列触发真实 `systemctl start astra-agent-worker@2`、额外 Worker 注册心跳，并验证空闲冷静期真实 `systemctl stop`；API/主 Worker drop-in 均限制单进程 1 任务
- [x] LSP / 符号索引 / 仓库地图 / 项目长期记忆
  - [x] 仓库地图工具 `repo_map`：扫描源码/配置文件，提取 Go/Python/JS/TS/Rust/Ruby 函数、类、类型与行号
  - [x] 确定性静态诊断工具 `diagnostics`（LSP-lite）：Go parser / JSON / Python ast / Shell bash -n / JS node --check，后端无需安装语言服务器，修改后与 finish 前自动检查语法错误
  - [x] 结构化测试工具 `run_tests`：自动识别 go / npm / pytest / unittest，在沙箱执行并返回完整失败输出；system 提示要求改动后优先运行测试
  - [x] 项目长期记忆：项目系统提示注入长期约定 + 最近完成任务摘要 + `remember_project` 工具追加可复用知识（去重、500 字上限、写权限校验）
  - [x] 跨文件符号索引与引用查找：新增只读工具 `find_symbol`（按名称/类型/kinds 精确或子串查找 Go/Python/JS/TS/Rust/Ruby 定义，返回 path:line）与 `find_references`（完整标识符单词边界查找引用，支持 path/glob/大小写/数量限制），纳入 plan/edit/build 工具集与系统提示，补路径穿越、符号跳过与引用边界单测
- [x] 入站 Bot Channel 与 GitHub App
  - [x] 入站 Bot Channel：飞书 / 企微 / 钉钉 / 通用 Webhook，独立通道 token、可选验签（飞书 verification token、钉钉 HMAC 签名）、事件去重、绑定项目/模型/权限模式/Goal，消息自动创建 Agent 任务
  - [x] GitHub App 安装式集成：新增 `POST /api/astra/agent/github-app/installations` 与 `POST /api/astra/agent/github-app/repositories`，用 App JWT 列出安装账号/组织与可访问仓库，自动化表单可读取并回填 Installation ID、owner/repo；新增 `POST /api/astra/agent/git-hooks/:id/verify` 连接检测，支持 GitHub（PAT / App 双模式）、GitLab、Gitee，返回写权限、PR/MR、审查、Check Run 可用性及权限告警；仓库自动化卡片新增「检测连接」入口与内联结果，访问令牌规则与单测已补齐
- [x] VSCode 插件：`vscode-extension/`，侧边栏流式对话、模型选择、选区提问/解释/审查、API Key 保存于 VSCode SecretStorage；复用 `/v1/models` 与 `/v1/chat/completions`，含单元测试、VSIX 与 `.github/workflows/vscode-extension.yml` tag 发布
- [x] Skills / MCP / 工作流市场与连接器目录
  - 新增 `/api/astra/agent/marketplace`：内置可安装技能（代码审查/测试生成/变更日志/安全审计）、工作流模板目录、连接器目录（GitHub/GitLab/Gitee/GitCode/飞书/企微/钉钉/MCP/浏览器/Git Hook）
  - 项目面板新增「市场」页签，一键安装技能到个人技能库
- [x] 需求/Spec → 任务 → 验收 → PR 全链路
  - [x] 项目需求 Spec：`astra_agent_specs` 模型与管理 API（创建/更新/审批/删除），已审批 Spec 修改后自动回到草稿；任务支持 `spec_id` 关联并自动注入 Goal 与验收标准，任务数自动累计；项目面板新增 Spec 页签（草稿/审批/复制/删除）
  - [x] Spec 自动生成（从项目任务/对话提炼草稿）与关联任务执行记录展示（分支、提交链接）
  - [x] 任务分支创建 PR/MR：`POST /api/astra/agent/tasks/:id/create-pr`（访问令牌规则已覆盖），完成后将任务分支提交推送到远端 GitHub / GitLab / Gitee 并创建 PR/MR，支持自定义标题、描述、目标分支、草稿与多仓库选择；重复创建幂等拦截、推送与远端错误脱敏返回、写回 `pr_url` / `pr_number` / `pr_provider` / `pr_state` / `pr_base_branch` / `pr_commit`；分支面板新增 PR/MR 入口、远端链接与状态展示，仍保留本地合并路径


- [x] **Agent 任务中心（跨项目运营视图）**
  - 新增登录后 `/agent-tasks` 页面与侧栏「Agent 任务」入口（原 `/tasks` 让位给 Kling 4.0 官方任务查询路由），支持最近 100 条本人/团队可访问任务、状态筛选、关键词搜索、运行中/待审批/已完成/累计消耗概览
  - 任务详情弹窗直接读取 `GET /api/astra/agent/tasks/:id`，展示完整任务描述、结果/错误、执行步骤与产物下载；支持二次确认停止排队/运行/待审批任务，并可跳转到所在对话
  - `GET /api/astra/agent/tasks` 新增 `limit` 查询参数（默认 30，上限 100），保持旧调用兼容
  - 二期补齐：任务详情弹窗直接处理工具审批（批准 / 记住本任务 / 拒绝）与 `ask_user_question` 提问回答；失败/停止/已完成任务支持「再次运行」（沿用原模型、分组、权限模式、项目、Goal 与白名单创建新任务）

## P2：超越点

- [x] 多 Agent 团队协作、共享黑板、并行 worktree 自动合并冲突
  - [x] 任务级共享黑板：`blackboard_write` / `blackboard_read` 工具（key 幂等覆盖、任务隔离、子 Agent 提示词要求读写），`GET /api/astra/agent/tasks/:id/blackboard` 查看；写类子 Agent 隔离副本改动已支持自动合并回主工作区并检测冲突
  - [x] 团队任务评论与 @ 提醒：新增 `GET/POST /api/astra/agent/tasks/:id/comments`、`DELETE /api/astra/agent/tasks/:id/comments/:commentId`；团队成员（含只读）可查看评论与成员 @ 候选，仅写权限成员可发表，评论作者/任务发起人/团队管理员可删除；@ 解析只匹配当前团队成员并按姓名长度优先避免误命中，单条最多 2000 字、最多 @ 10 人；被 @ 成员收到 `task_mention` 通知、任务发起人收到 `task_comment` 通知并同步触发浏览器 Web Push，任务评论写入团队审计；任务详情工作区新增「协作」页签，支持评论列表、加载更早、20 秒轮询新评论、@ 成员快捷插入、删除确认，只读成员显示只读提示
- [x] 网关感知的自动模型路由、失败降级、成本优化
  - 两阶段模型分流：付费站内分组、预估 >= 12 步且非免费/BYOK 任务，强模型负责规划与定期复盘，同系列更便宜线路负责日常步骤；路由结果（含原因与渠道数）持久化，断点续跑/审批恢复后保持一致，可用 `ASTRA_AGENT_SMART_ROUTE=0` 关闭
  - 网关感知：新增 `model.GetGroupModelGatewayStats`，关联 `abilities` 与 `channels` 实时统计各模型启用渠道数、最高优先级与总权重；过滤仅剩残留 ability、已无健康渠道的模型；5% 价位带内优先渠道冗余更多、优先级/权重更高的线路，原因中展示可用渠道数，任务页悬停可查看渠道诊断
  - 失败降级：执行模型调用失败先回退规划模型，再按同系列优先、价格不超过当前模型 1.5 倍、跨系列不低于 12% 价格底线排序兜底候选；候选同样过滤无健康渠道模型、同价位优先多渠道；仅对可重试的上游错误降级，余额不足/令牌禁用/金额上限不切换；切换结果写回任务路由并记录 `model_fallback` trace
  - 成本护栏：单任务金额上限（`MaxCostQuota`）实时校验、免费/BYOK 不做跨模型分流、过滤 mini/nano/luna 等弱档与异常低价执行模型，兜底不自动切到显著更贵的模型
- [x] 通知与浏览器 Web Push 推送
  - [x] 站内通知中心（`/notifications` + 工作区顶栏未读徽标）：Agent 任务完成/失败/停止、等待审批/补充、工单回复、团队加入、队列告警/恢复自动生成站内通知；支持全部/未读筛选、单条已读、全部已读、删除与分页加载；同一次事件按用户+去重键幂等，任务通知可深链回到对应对话
  - [x] 浏览器 Web Push 推送：服务端按 RFC 8291/8188 实现 aes128gcm 加密与 RFC 8292 VAPID（ES256）签名，VAPID 私钥用 Token 级 AES-GCM 加密落库；新增 `/api/astra/agent/push/config|subscriptions|test` 接口，订阅仅允许 FCM / Mozilla / Windows WNS / Apple 推送域名并校验公钥与认证密钥，防止 SSRF 与伪造订阅；同一浏览器切换账号自动迁移订阅归属，列表只返回推送服务域名与投递状态，不暴露 endpoint/密钥；任务完成/失败/停止/等待审批/补充、工单回复、团队加入与队列告警创建站内通知后同步异步触发推送，410/404 自动清理失效订阅；Service Worker 增加 `push`/`notificationclick` 监听（缓存升级 v26），通知中心新增「浏览器推送通知」卡片，支持开启/关闭当前设备、绑定设备数、发送测试通知与权限被拒指引，手机可通过「添加到主屏幕」以 PWA 方式获得系统通知
- [x] 原生桌面/移动端安装包发布流水线：Electron 三平台（Windows/macOS/Linux）构建、条件签名与 macOS 公证、SHA256 校验和、Release 自动附件；Linux AppImage/deb 已本地构建实测；移动端由 PWA + Web Push 覆盖
- [x] 企业 SSO、审计导出与成本中心
  - [x] 团队成本中心与审计导出：`GET /teams/:id/cost-center`（按日/成员/项目/模型聚合、峰值日、平均成本、TOP10 高成本任务，普通成员看不到成员与项目明细）、`GET /teams/:id/cost/export`、`GET /teams/:id/audit/export`（UTF-8 BOM CSV、公式注入防护、仅 owner/admin），团队面板增加导出入口
  - [x] 企业 SSO / SAML 2.0：Astra 作为 SAML SP 支持标准 IdP 单点登录；IdP Entity ID / SSO URL / 多证书轮换 / SP Entity ID 可配置，AuthnRequest 使用自动生成并加密存储的 SP RSA 密钥签名，SP 元数据可在后台复制与导入 IdP；校验 Response/Assertion 签名、InResponseTo、Destination、Recipient、Audience、有效期、状态码与断言 ID 重放；按 NameID 绑定、已验证邮箱自动关联既有账号（不覆盖用户信息、绑定冲突拒绝），首次登录可按开关自动创建普通用户并支持邮箱域名白名单；新增 `/api/oauth/saml/login|acs|metadata`、`/api/oauth/saml` 与 `/api/option/saml/test`，前端新增「SAML SSO」登录按钮、后台配置页签与自检；接入指南见 `docs/astra/ENTERPRISE_SSO.md`
- [x] 合规认证材料（SOC 2 / ISO 27001 就绪）：`docs/astra/compliance/` 控制矩阵、策略集、证据清单与只读脱敏采集脚本；正式审计与认证证书仍需外部机构实施，文档已如实标注边界
- [x] 公开基准成绩、社区插件生态与行业模板
  - [x] 行业模板中心：`/api/astra/agent/marketplace` 新增 8 个场景模板（前端功能、后端接口、问题定位、安全审查、数据分析、文档发布、运维巡检、调研核验），每条包含背景、执行要求、验收标准与可直接复制的提示词；项目「市场」页签可选择项目一键写入 Spec 草稿，沿用审批与验收流程
  - [x] 社区技能分享：新增 `POST /api/astra/agent/marketplace/skills/publish`、`DELETE /api/astra/agent/marketplace/community-skills/:id`（作者或管理员）；发布时生成正文与参考文件快照，技能名称全市场唯一、与内置/预留名称冲突拦截；安装支持 `community-<id>`，写入正文与参考文件，按用户幂等累计安装量；市场卡片展示作者、分类、安装量、我分享的标记并支持取消分享；文件快照安装前重新校验路径/扩展名/大小，防止篡改；访问令牌规则与单测已补齐
  - [x] 公开基准成绩：新增 `docs/astra/evals/benchmark.json`（Python 单元测试、CSV 数据汇总、折扣 bug 修复、slugify 边界、SQL 注入/XSS 安全审查共 5 个任务，全部 Goal 模式+独立产物内容断言）；`astra-agent-eval` 新增 `expect_artifact_contains` 与登录令牌产物下载校验；2026-12-25 使用 `deepseek-v4.1-flash-DL` / `free` 分组实测 **5/5 通过（100%）**、总耗时 226.9s、成本 0，结果与复现步骤公开在 `docs/astra/evals/RESULTS.md` 与 `benchmark-result.json`


## 2026-12-28 融合收口（v1.12.6）

- 目标不是新增外部集成，而是把已有 Agent 能力并回原有对话流程：
  - 对话输入区默认只保留正文与核心工具栏；Goal、验收标准、出站白名单、执行权限、调用方式、系统提示与温度统一收进既有「任务选项」弹层；已经启用的选项只显示一行摘要。
  - 任务选项写入既有 `Conversation` 状态并随会话持久化、随会话切换，不再用全局临时 state 串用到其它对话；顺带补回之前只有字段没有入口的执行权限选择。
  - 手机端回复元信息只展示模型/费用/缓存摘要，首字、耗时、tokens、速度等留在可展开明细里。
  - 用户长期记忆在普通对话和 Agent 任务里统一按当前输入相关性排序、去重（与项目长期记忆）、按字符预算截断；项目记忆继续独立保留。
- 明确不重做已完成能力：Goal 验收、白名单、路由降级、SSO/团队成本中心、Bot Channel/GitHub App、公开基准均沿用原实现，只在入口与上下文层做融合与补强。

## 2026-12-28 计划收尾（v1.13.0）

- **桌面端**：`electron/` 修正 Linux deb 维护者与桌面关联、单实例锁、动态端口、内置后端存在性/可执行权限校验、外链拦截、优雅退出；新增 `notarize.js`、`checksums.js`、`sync-version.js`、`validate-config.js`；`.github/workflows/electron-build.yml` 覆盖 Windows/macOS/Linux，条件签名/公证、配置校验、校验和与 Release 附件。Linux 本地产出 AppImage 157MB、deb 123MB，Xvfb 启动验证内嵌后端 `/api/status` 返回正确版本。
- **VSCode 插件**：`vscode-extension/` 完成 SSE 跨分片解析、模型列表、流式聊天、选区上下文、模型选择与 API Key SecretStorage；`npm test` 5 项通过（Node `node:test`），`vsce` 打包 VSIX 约 29KB；`.github/workflows/vscode-extension.yml` 在 tag 上跑测试并上传 Release。
- **合规就绪**：`docs/astra/compliance/` 新增 `README.md`、`CONTROL_MATRIX.md`、`POLICIES.md`、`EVIDENCE_COLLECTION.md` 与 `scripts/ops/compliance_evidence.py`；矩阵覆盖 SOC 2 CC/A/C/P/PI 与 ISO 27001:2022 附录 A，明确“已落地/流程/外部依赖”三类口径；公开仓不包含生产密钥或内部主机信息。
- **边界**：正式 SOC 2 Type I/II 报告、ISO/IEC 27001 证书、Apple/Windows 代码签名证书与第三方渗透测试需外部机构/证书持有人完成；缺失时会跳过签名/公证并保留未签名产物，不伪造认证或签名。

### v1.13.1 Windows 构建修复

- Windows 使用 `astra_agent_platform_windows.go` 提供 `O_NOFOLLOW` 空实现、无操作 `os.Chown` 包装、`GetDiskFreeSpaceEx` 磁盘统计和 `LocalAppData/Astra/agent-runs` 沙箱目录；Unix 继续使用 `astra_agent_platform_unix.go` 保持原行为。
- `electron-build.yml` 与 `release.yml` 的 Windows 后端构建显式设置 `CGO_ENABLED=0`；本地已交叉编译 Windows amd64 与 Linux amd64 后端验证。

## 2026-12-28 质量审计（v1.14.0）

- 移除模型详情页伪造统计与参数/限流数据，接入 `/api/pricing.rate_limit` 真实限流快照；修复限流分组配置写锁。
- VSCode 扩展切换 `eventsource-parser`、`marked` + `DOMPurify` 与 esbuild 自包含打包，6 项单测通过。
- Electron 修复托盘退出不结束后端的问题与外链来源判断。
- 后端补请求体上限、外部校验/模型列表超时、订阅哨兵错误、令牌密钥按路径缓存、测试密钥初始化、沙箱测试跳过条件、`/agent-tasks` 保留命名空间、思考预算后缀校验。
- 清理 Telegram 迁移遗留路由规则/前端死函数与直接剪贴板调用；前端 lint 0 error、typecheck、37 项测试与构建通过。详见 [`QUALITY_AUDIT_2026-12-28.md`](./archive/QUALITY_AUDIT_2026-12-28.md)。
