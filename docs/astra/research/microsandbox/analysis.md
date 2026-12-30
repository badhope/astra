# microsandbox 分析（Wave 5）

microsandbox（microsandbox/microsandbox，Apache-2.0，Rust）：轻量微虚拟机沙箱，快照/恢复、镜像、网络白名单与隔离执行。

## 与 Astra 能力对照

| 参考能力 | Astra 现状 | 决策 |
| --- | --- | --- |
| 沙箱生命周期 | Astra `astra_agent_container_sandbox.go` + systemd/bwrap/egress-proxy 工作区隔离 | 已覆盖 |
| 网络白名单 | Astra `egress-proxy`/xjegress 与沙箱出口策略 | 已覆盖 |
| 快照/恢复 | Astra `astra_agent_checkpoints.go` 任务检查点；无微虚拟机级内存快照 | 记录 P2：现有进程/文件级检查点满足 Agent 场景，不引 microVM 运行时 |
| 超时回收 | Astra worker 超时/autoscaler 回收任务与沙箱 | 已覆盖 |

## 结论

不引入 Rust 微虚拟机沙箱；现有 bwrap+systemd+egress-proxy+checkpoint 已覆盖需求，微虚拟机快照记 P2 设计。
