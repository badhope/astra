# Litestream + restic 差距清单

| 级别 | 差距 | 状态 |
| --- | --- | --- |
| P0 | SQLite 去重加密备份 + 恢复演练 | ✅ v1.23.0：`scripts/ops/restic_backup.py`、服务器 restic 0.18.0、每日 03:05 UTC timer（备份+演练）；首轮恢复校验通过（25M 仓库、integrity ok） |
| P1 | 原每日加密异地快照兜底 | 保留 `vault_backup.py` + `backup_verify.py`（03:20 UTC），未改动 |
| P2 | 秒级 RPO（Litestream 常驻 WAL 流复制） | ✅ v1.27.2：HK2 安装 Litestream 0.3.13，`astra-litestream.service` active、1s WAL 复制到 `/opt/astra/litestream-replica`；状态接口 `/api/astra/agent/backup/litestream`；恢复演练 `/opt/astra/litestream-drill.json` 为 ok（integrity_check=ok，关键表行数一致） |

> v1.27.2 状态：Litestream 秒级 WAL 复制已上线并通过恢复演练；每日 restic 加密去重备份保留。
