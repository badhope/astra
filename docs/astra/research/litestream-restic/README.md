# Litestream + restic 参考结论（Wave 5 W5-02）

- 快照见 `meta.json`，统计见 `inventory.csv`。
- 已落地：restic 加密去重备份 + SQLite 在线快照 + 每日恢复演练（HK2 每日 03:05 UTC，首轮通过，仓库 25M），保留 vault 每日异地加密快照兜底。
- 暂缓：Litestream 秒级常驻 WAL 复制（记录理由），详细见 `analysis.md`、`gap.md`。
