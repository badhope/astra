# Litestream + restic 分析（Wave 5 W5-02）

## 参考要点

- Litestream（`refs/litestream`，Apache-2.0，Go）：SQLite WAL 变更流式复制到对象存储，要求常驻 shadow process 与远端 bucket，提供任意时间点恢复。
- restic（`refs/restic`，BSD-2-Clause，Go）：内容定义分块加密去重仓库，支持快照、保留策略（keep-daily/weekly）、restore 校验，仓库可本地或对象存储。

## 已落地实现（Astra 自研脚本，不照搬代码）

- `scripts/ops/restic_backup.py`：
  1. 用 SQLite 在线 backup API 生成一致性快照（WAL 安全，不锁业务写）；等价于对 WAL 当前状态打点；
  2. `restic backup` 写入本地加密去重仓库 `/opt/astra/backups/restic`（密码 `/etc/astra-restic.pass` 0600，自动生成）；
  3. `restic forget --keep-daily 7 --keep-weekly 4 --prune` 保留策略；
  4. `--drill`：从最新快照 restore 到临时目录，校验 `PRAGMA integrity_check` 与 users/channels/tokens/logs/options 计数，写入 `/opt/astra/backups/restic-drill.json`。
- 线上 HK2：已安装 restic 0.18.0；systemd `astra-restic-backup.timer` 每日 03:05 UTC 执行「备份 + 恢复演练」，日志 `/var/log/astra-restic.log`；原 `astra-vault-backup.timer`（03:20 UTC 加密异地上传三端私有仓）与 `astra-backup-verify.timer` 保留作为异地兜底。
- 首次实测：备份成功（203,419,648 字节快照），仓库去重后仅 25M；恢复演练 `ok=true`、`integrity=ok`，计数 users=40、channels=93、tokens=139、logs=102,958、options=88。

## 不采纳 Litestream 常驻复制

Litestream 需要常驻进程和对象存储常连；当前用「SQLite backup API 快照 + restic 内容去重」达到 WAL 安全、增量去重与可恢复演练目标，避免增加常驻守护与外部 bucket 依赖。若后续需要秒级 RPO，可再上 Litestream 作补充。
