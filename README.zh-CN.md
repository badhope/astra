<div align="center">

<img src="web/public/logo.png" width="84" alt="Astra logo" />

# Astra

**把 AI 网关和 Agent 工作台，做成同一个产品。**

<p>
<strong>简体中文</strong> · <a href="./README.md">English</a>
</p>

<p>
  <a href="https://starbridge.badhope.top/p/badhope/astra"><img alt="StarBridge 星桥 · 本站帮点" src="https://starbridge.badhope.top/badge/1.svg" /></a>
</p>

</div>

> **开源许可** — Astra 基于 AGPL-3.0 开源，允许学习、自托管、二次开发与商业运营，但需遵守 AGPL-3.0 条款（修改后开源义务、保留上游署名等）。如需商业支持、定制开发或品牌授权，可联系维护者。

本项目隶属于 Astra 品牌旗下仓库。Astra 把通常分散在两套系统里的能力放进了一个代码库：一边是 OpenAI 兼容的模型中转网关，另一边是 Codex 风格的 Agent 工作台。同一个账号既能管理模型接入、API 密钥、余额和调用记录，也能保存对话、执行多步 Agent 任务。

中转和 Agent 在业务上保持分离。用户可以填写自己的中转地址和 Key 来聊天、跑 Agent，同时独立使用站内的模型广场、钱包和开发者工具；运营方也可以保持中转开放，或在未来关闭中转通道，直接切换为订阅制 Agent 服务，不需要重写 Agent 内核。

## 与同类产品相比，Astra 的不同

- **中转和 Agent 是一个产品，不是外挂一个聊天框。** 路由、额度、计费、缓存统计、渠道巡检和 Agent 运行时在同一个工程里，共用账号和记录，但模型接入配置各自独立。
- **模型广场用真实流量说话。** 每个模型和线路都展示价格、缓存命中和实测输出速度；速度榜按成功请求统计，不靠厂商口径。当前线上实例覆盖 200+ 个模型、200+ 条线路。
- **Agent 能真正把任务做完。** 支持任务规划、步数上限、循环检测、沙箱文件与命令工具、网页搜索与抓取、浏览器操作、技能、MCP 服务、子 Agent 与协作团队、项目工作区、检查点、产物、审批、上下文压缩、定时任务，以及 GitHub / CI 集成。
- **面向长期运营。** 一键创建密钥、请求日志、额度与财务视图、渠道探活、工单、告警通知，以及管理员可见的渠道到上游余额链路。
- **不锁死商业模式。** 可以继续做中转网关，也可以关闭中转通道，把 Agent 作为订阅制工作台运行，代码不把 Agent 绑死在单一计费模式上。

## 产品界面

### 从对话开始，也可以先逛模型广场或直接接入 API

![Astra 总览](docs/astra/overview.png)

### 按价格、缓存命中与实测速度比较模型

![Astra 模型广场](docs/astra/marketplace.png)

![Astra 速度榜](docs/astra/speed.png)

### 把多步任务交给 Agent 工作台

![Astra Agent 工作台](docs/astra/agent.png)

同一个输入框可以处理快速问答、代码和文件任务，也能承接更长的 Agent 任务。对话和 Agent 可以使用用户自己填写的中转配置，与站点网关密钥互不混用。

### OpenAI 兼容接入与可验证的上手路径

![Astra API 文档](docs/astra/docs.png)

Astra 提供 OpenAI 兼容的 `/v1` 接口，并把创建密钥、复制接入信息、从模型广场选择模型、用调试台发起真实请求串成一条完整路径。

## 架构速览

| 层级 | 负责什么 | 主要位置 |
| --- | --- | --- |
| 网关 | 模型路由、渠道适配、协议转换、额度、计费、请求日志 | `relay/`、`relaykit/`、`controller/` |
| Agent | 规划、工具循环、沙箱、MCP、技能、子 Agent、工作区、检查点、定时任务、GitHub / CI | `controller/astra_agent*.go`、`cmd/astra-agent/`、`service/` |
| 控制台 | 对话、模型广场、钱包、积分、接入引导、设置与管理页面 | `web/` |
| 客户端 | Electron 桌面端（Windows/macOS/Linux）、VSCode 插件、可安装 PWA | `electron/`、`vscode-extension/`、`web/public/manifest.webmanifest` |
| 运营 | 渠道与定价管理、财务视图、通知、工单、健康检查 | `controller/astra_*.go`、`model/` |

工程内还保留了插件接入（`pluginkit/`）、中转转换（`relaykit/`）和 token 计费（`tokenkit/`）三个共享包。

完整度计划：[中转网关](./docs/astra/GATEWAY_COMPLETENESS_PLAN.md) · [Agent Harness](./docs/astra/AGENT_MATURITY_PLAN.md) · [总计划](./docs/astra/COMPLETENESS_PLAN.md) · [版本规范](./docs/astra/VERSIONING.md)。

合规就绪：[SOC 2 / ISO 27001 就绪包](./docs/astra/compliance/README.md)；桌面端打包与签名：[electron/README.md](./electron/README.md)；VSCode 插件：[vscode-extension/README.md](./vscode-extension/README.md)。

## 快速开始

环境要求：

- Go 1.26.10 及以上
- Bun 1.4 及以上（构建控制台）
- 如在 Bun 之外运行前端工具，需要 Node.js 22+

从源码构建：

```bash
git clone https://github.com/badhope/astra.git
cd astra
cp .env.example .env
# 至少设置会话密钥、数据库路径/DSN 和监听端口
./build.sh
./build/astra
```

`build.sh` 会在 `web/dist` 不存在时先构建前端，再把前端嵌入 Go 二进制，输出到 `build/astra`。也可以直接构建容器镜像：

```bash
docker build -t astra .
```

容器默认端口为 `3000`。对外提供访问前，建议放在带 TLS 的反向代理后面，并固定会话密钥。

桌面端安装包由同一 tag 的 CI 构建并按证书配置签名；移动端安装沿用现有 PWA + Web Push（添加到主屏幕）。

Docker Compose 一键启动（本地构建 Astra，并启动 PostgreSQL、Redis 和 Astra 本体）：

```bash
# 先在 docker-compose.yml 中修改默认密码
docker compose up -d --build
# 打开 http://localhost:3000
```

### Agent 沙箱出站网络

Agent 的 Shell 与 Python 工具运行在 systemd 沙箱中。默认禁止直连外网（`IPAddressDeny=any`），唯一允许的出口是本机出站代理 `127.0.0.99:3128`。

该代理只放行白名单域名（默认包含 GitHub、PyPI、npm、Go、crates.io、Debian/Ubuntu 镜像源），只允许 80/443 端口，并拒绝内网、回环、链路本地与云元数据地址。在 systemd 主机上安装：

```bash
sudo ./scripts/install-egress-proxy.sh
curl --noproxy '*' http://127.0.0.99:3128/__health
```

可在 systemd 服务里用 `ASTRA_EGRESS_ALLOW=github.com,pypi.org` 自定义白名单（或 `systemctl edit astra-egress-proxy`）。详见 [docs/astra/SANDBOX_NETWORK.md](./docs/astra/SANDBOX_NETWORK.md)。

### 独立 Agent Worker

API 进程默认内置 Agent Worker。需要独立扩缩容时，可以用同一个二进制启动独立 Worker：

```bash
NODE_TYPE=slave ASTRA_AGENT_WORKER_NAME=worker-a ./astra agent-worker
```

独立 Worker 共享数据库队列、自动注册到 Worker 表，并在收到 SIGTERM 时优雅下线。若要把 Agent 执行全部交给独立 Worker，在 API 实例设置 `ASTRA_AGENT_WORKER_DISABLED=1`。多机 Worker 需要把同一个工作区/产物目录（`/var/lib/astra-agent-runs` 与 `/opt/astra/agent_artifacts`）挂载到所有主机。

## 线上演示

运行中的实例：[astra.badhope.top](https://astra.badhope.top)。当前界面以中文为主，本仓库默认提供英文 README，中文说明见 [README.zh-CN.md](./README.zh-CN.md)。

## 仓库结构

```text
cmd/astra-agent/          Agent 独立 CLI 入口
controller/            接口控制器、账号、计费与 Agent 相关实现
relay/                 上游模型适配与路由
relaykit/              中转协议转换
service/               业务服务、后台任务和集成
model/                 数据模型与持久化
router/                API 路由注册
web/                   React 控制台、模型广场与 Agent 界面
docs/                  开发与产品文档
web/public/logo.png    控制台使用的 Astra 标识
```

## 许可证与署名

Astra 基于 [New API](https://github.com/QuantumNous/new-api) 构建，沿用其 GNU Affero General Public License v3.0 许可；完整条款与必备署名见 [LICENSE](./LICENSE) 和 [NOTICE](./NOTICE)。界面中保留 NOTICE 要求的署名：

> Frontend design and development by New API contributors.

Astra 的增量实现、品牌与文档默认沿用同一 AGPL-3.0 许可（除非另有说明）。在遵守 AGPL-3.0 的前提下允许商业使用；如需商业支持、定制开发或品牌/Logo 单独授权，可另行联系维护者，不影响代码本身的开源许可。