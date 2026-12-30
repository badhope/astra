# aider 分析（Wave 2）

Aider（Aider-AI/aider）Apache-2.0，Python；`aider/repomap.py`（仓库地图）、`aider/coders/*`（architect/ask/edit 等编辑策略）、`diffs.py`（diff 应用）。

## 与 Astra 能力对照

| 参考能力 | Astra 现状 | 决策 |
| --- | --- | --- |
| repo map | Astra `controller/astra_agent_repo_map.go` 已有符号/目录地图与 `repo_map` 工具（有单测） | 已覆盖 |
| git 集成 | Astra `astra_agent_projects.go`/`astra_agent_artifacts.go`/`p10_review.go` git diff 与工作区集成 | 已覆盖 |
| diff 编辑策略（architect/ask/edit） | Astra permission mode（plan/build/edit）+ `apply_patch` + diff 工具 | 已覆盖 |
| 仓库地图/上下文构建 | Astra `astra_agent_repo_map.go` + context compaction/attachments | 已覆盖 |

## 结论

Aider 的 repomap/diff 编辑思想已有 Astra 等价实现；不引入 Python 编辑器框架。
