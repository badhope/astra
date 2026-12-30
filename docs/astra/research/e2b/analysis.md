# e2b 分析（Wave 5）

E2B（e2b-dev/E2B，Apache-2.0）：云端代码沙箱 SDK/平台（Firecracker microVM、文件系统、命令执行、超时回收、模板镜像）。

## 与 Astra 能力对照

| 参考能力 | Astra 现状 | 决策 |
| --- | --- | --- |
| 云端沙箱 SDK/模板 | Astra 自建 worker 沙箱与 workspace 绑定，工具 `run_command`/`run_python` 直接执行 | 已覆盖核心 |
| 资源/超时回收 | Astra worker 超时、任务取消与 autoscaler | 已覆盖 |
| 外部托管沙箱 | Astra 部署在自有香港服务器，需数据不出自有环境 | 不采纳：不依赖第三方托管沙箱服务 |

## 结论

核心隔离执行与回收已覆盖；不引入 E2B 云沙箱依赖，记录自建 bwrap/systemd 路线。
