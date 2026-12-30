# bifrost 参考结论（Wave 0 收尾）

- 规模：7,719 文件 / 796,102,294 字节；核心 `core/` 1,311 文件、约 75.5 万行文本代码，`docs/` 体量最大（643MB，多为静态资源）。统计见 `inventory.csv`。
- 已吸收进 Astra：key 级会话粘性（BF-01）、key/渠道健康度权重与熔断（BF-02）、冷却时长配置化与快照（BF-03）、提示缓存前缀亲和（BF-04）、失败分类驱动的重试决策（LT-03 复用）。
- MCP 对照（BF-05）：Astra 已有 MCP 服务器 CRUD/test/reload/OAuth 管理接口与 2025-03-26 协议版本；Bifrost `core/mcp` 的 Code Mode、独立连接检查器/重连守护与 discovery store 属于其 UI/插件生态依赖，不引入，结论见 `mcp_comparison.md`。
- 性能基准（BF-06）：公开接口基线见 `benchmark.md`，基准脚本 `scripts/ops/relay_benchmark.py`。
- 不采纳：`ui/`、`plugins/`、`docs/` 与 Bifrost 自有 Go 框架层代码；只借鉴路由/健康/重试/MCP 设计。
