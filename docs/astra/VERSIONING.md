# Astra 版本号规范

从 2026-12-26 起统一使用正常的语义化版本号：`vMAJOR.MINOR.PATCH`（SemVer）。

- **MAJOR**：不兼容的 API/配置/数据格式变更，或重大架构换代。
- **MINOR**：向后兼容的新功能、成熟度里程碑、重要体验变更。
- **PATCH**：向后兼容的 bug 修复、安全修补、小优化。
- 每次发布同时更新：仓库根目录 `VERSION`、Git tag、构建时注入的 `-X github.com/badhope/astra/common.Version`、生产 systemd `Environment=VERSION`；`/api/status` 必须返回同一版本号。
- 代码提交标签同步推送到 GitHub / Gitee / GitCode 三端；发布完成后运行三端备份同步。

## 版本衔接

- 历史 `0.0.x` 迭代标签保留，不再新增。
- 已有早期里程碑 `v1.0.0`（2026-11-22）保留不动；2026-12-26 起按正常 SemVer 接续发布（v1.1.0 起步，**当前 v1.12.2**）。
- 后续不再用 `0.0.N` 递增第三位来表示每次小改动。
