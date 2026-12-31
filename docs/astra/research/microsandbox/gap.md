# microsandbox 差距清单

| 级别 | 差距 | 状态 |
| --- | --- | --- |
| P0 | 核心能力缺口 | 无：逐项对照已覆盖（见 `analysis.md`） |
| P1 | 外部服务/运行时（多租户 IdP、microVM、云沙箱） | 不采纳：现有自研认证/沙箱/回收体系满足需求，记录 P2 设计 |

## v1.24.0 收口决议

见 `docs/astra/research/REMAINING_PLAN.md` 与 v1.24.0 代码/单测证据；未引入外部服务/运行时/协议的项已在该文件写明不采纳理由。

> v1.27.2 状态：CRIU 进程内存快照与 Firecracker microVM 快照驱动/API 已落地（`astra_agent_snapshot.go`，路径白名单与 SHA256 校验、检查点联动）；HK2 无 criu/firecracker，以协议级单测验收；bwrap/systemd 与文件级 checkpoint 保留。
