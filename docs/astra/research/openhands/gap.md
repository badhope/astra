# openhands 差距清单

| 级别 | 差距 | 状态 |
| --- | --- | --- |
| P0 | 核心能力缺口 | 无：逐项对照后 Astra 已有等价或更全实现（见 `analysis.md` 能力映射） |
| P1 | 参考项目前端/运行时/协议包 | 不采纳：架构与 Astra Go/React/TUI 栈不同，按规则只读对照、不照搬代码 |

## v1.24.0 收口决议

见 `docs/astra/research/REMAINING_PLAN.md` 与 v1.24.0 代码/单测证据；未引入外部服务/运行时/协议的项已在该文件写明不采纳理由。

> v1.27.2 状态：远程 Docker runtime 已落地 `docker|remote-docker` 后端（`astra_agent_sandbox_docker.go`，fail-closed 参数/egress 白名单校验）；HK2 无 docker daemon，以协议级单测验收；本机 bwrap/systemd 沙箱保留。
