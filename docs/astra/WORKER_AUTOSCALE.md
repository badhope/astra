# Astra Agent Worker 多机调度与本地自动扩缩容

Astra 的 Agent 队列基于共享数据库租约：多个 Worker 进程/多台机器可同时启动，通过 `ClaimNextAstraAgentTask` 原子领取任务；每个任务带 `worker_id` 租约心跳，Worker 崩溃后租约过期可被其他 Worker 接管。默认总并发仍由管理台资源策略（`astra_agent_resource_policy.total_concurrency`）或 `ASTRA_AGENT_TOTAL_CONCURRENCY` 控制，避免单机过载。

## 单 Worker 并发上限

设置 `ASTRA_AGENT_WORKER_MAX_TASKS=1` 后，每个 Worker 进程最多同时持有 1 个 running 任务，空闲 Worker 才会继续领取；由扩缩容组件增加进程。未设置或为 0 时保持旧行为（单进程可吃满全站并发槽）。

## 本地自动扩缩容

`cmd/astra-agent-autoscaler` 每 2 秒读取队列/Worker 在线数（只读数据库），执行以下策略：

1. **扩容**：`queued > 0` 且 `running < total_concurrency` 时，按 `ceil((running + queued) / ASTRA_AGENT_WORKER_MAX_TASKS)` 计算所需总 Worker 数，不超过 `total_concurrency`；如果在线 Worker 数不足，则按 `astra-agent-worker@<index>.service` 依次启动额外 Worker（最多 `ASTRA_AGENT_AUTOSCALE_MAX_EXTRA`，默认 2）。
2. **缩容**：队列为 0、运行任务为 0 且持续空闲超过 `ASTRA_AGENT_AUTOSCALE_IDLE_SECONDS`（默认 120 秒）后，才停止没有运行任务的额外 Worker；有 running 任务的 Worker 永不停止。
3. **多机协同**：在线 Worker 数按 `astra_agent_workers.last_heartbeat_at` 统计，其他机器上的 Worker 会折算进在线容量，避免重复扩容。

配置环境变量：

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `ASTRA_AGENT_AUTOSCALER_DB` | `/opt/astra/one-api.db` | 本地数据库路径（SQLite 部署） |
| `ASTRA_AGENT_WORKER_MAX_TASKS` | `1` | 每个 Worker 最大并发任务数 |
| `ASTRA_AGENT_AUTOSCALE_MAX_EXTRA` | `2` | 本机最多额外 Worker 进程数 |
| `ASTRA_AGENT_AUTOSCALE_IDLE_SECONDS` | `120` | 缩容空闲冷却秒数（10–3600） |
| `ASTRA_AGENT_AUTOSCALE_POLL_SECONDS` | `2` | 轮询间隔秒数 |
| `ASTRA_AGENT_TOTAL_CONCURRENCY` | `2` | 管理台策略未设置总并发时的回退值 |

## 安装

```bash
sudo ./scripts/install-worker-autoscaler.sh
sudo systemctl restart astra-agent-worker
sudo systemctl start astra-agent-worker-autoscaler
sudo systemctl enable astra-agent-worker-autoscaler
```

安装脚本从现有 `astra-agent-worker.service` 自动继承全部 `Environment=` 配置，生成：

- `/etc/systemd/system/astra-agent-worker@.service`：额外 Worker 模板（`ASTRA_AGENT_WORKER_NAME=worker-extra-%i`、`ASTRA_AGENT_WORKER_MAX_TASKS=1`）
- `/etc/systemd/system/astra-agent-worker.service.d/autoscale.conf`：主 Worker 单进程并发上限
- `/etc/systemd/system/astra-api@.service.d/autoscale.conf`：API 内置兜底 Worker 同样限制 `ASTRA_AGENT_WORKER_MAX_TASKS=1`，避免 API 进程越过独立 Worker 抢占全部并发槽
- `/etc/systemd/system/astra-agent-worker-autoscaler.service`：自动扩缩容守护服务

## 多机调度要求

多台机器运行 Worker 时，除共享同一数据库外，还必须共享以下运行数据，否则任务在工作节点之间切换会丢失工作区/产物：

- `/var/lib/astra-agent-runs`（任务工作区）
- `/opt/astra/agent_artifacts`（任务产物）
- 依赖缓存可各自独立或共享 `/var/lib/astra-agent-cache`（按用户隔离）

所有 Worker 节点使用相同的 `/opt/astra` 二进制版本、`/etc/astra-egress-secret`、`/etc/astra-token.key`；出站代理 `127.0.0.99:3128` 需在每个执行节点本机可用（或通过节点级代理转发保持同样的白名单和公网 IP 校验）。

## 验证

```bash
# 决策与缩容冷却单测
go test ./cmd/astra-agent-autoscaler -count=1
# 查看一次当前状态与决策（不执行 systemctl）
/opt/astra/astra-agent-autoscaler --once --dry-run
# 查看运行中的 Worker
systemctl list-units 'astra-agent-worker*' --no-legend
sqlite3 /opt/astra/one-api.db "select worker_id,hostname,last_heartbeat_at from astra_agent_workers"
```
