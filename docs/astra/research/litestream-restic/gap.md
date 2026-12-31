# Litestream + restic 差距清单

| 级别 | 差距 | 状态 |
| --- | --- | --- |
| P0 | SQLite 去重加密备份 + 恢复演练 | ✅ v1.23.0：`scripts/ops/restic_backup.py`、服务器 restic 0.18.0、每日 03:05 UTC timer（备份+演练）；首轮恢复校验通过（25M 仓库、integrity ok） |
| P1 | 原每日加密异地快照兜底 | 保留 `vault_backup.py` + `backup_verify.py`（03:20 UTC），未改动 |
| P2 | 秒级 RPO（Litestream 常驻 WAL 流复制） | 记录暂缓：当前日级备份满足需求；对象存储常连与常驻进程成本高 |

> v1.27.0 状态：Litestream 秒级 WAL 复制仍待后续；每日 restic 加密去重备份与恢复演练已在线。
