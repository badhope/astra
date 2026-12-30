# BF-05 MCP Gateway / 工具层对照（bifrost `core/mcp` vs Astra）

## bifrost `core/mcp` 盘点

- 规模约 3.9 万行 Go（`core/mcp` 目录），提供 MCP client/server 连接池、stdio/SSE/streamable HTTP 传输、工具发现缓存（discovery store）、OAuth 与待授权重试、协议版本协商、连接健康检查/自动重连（connectionchecker）、Code Mode（把 MCP 工具包装成可执行代码）。
- 强依赖 Bifrost 自有 `schemas/`、`core/` 插件与 UI 配置中心，独立抽离成本高。

## Astra 现状

- 已有 MCP 管理接口：服务器配置 CRUD、连通性测试、重载、OAuth 流程；协议版本 2025-03-26；管理端可查看/配置 MCP 服务器。
- 工具调用走 Astra 自有 pluginkit/Agent 工具注册，未单独维护常驻 MCP 连接池，按请求连接、失败即时报错。

## 结论

- 核心管理能力（配置、测试、重载、OAuth、协议版本）已具备，无需新增模块。
- 不采纳 Code Mode、独立 connectionchecker 与 discovery store：Astra 规模下按需连接 + 管理端测试足够，避免引入 39k 行外部代码与常驻守护复杂度；若后续出现 MCP 工具量大/频繁断连需求，再单独评估连接池与工具发现缓存。
- 状态：BF-05 关闭（对照记录，不新增代码）。
