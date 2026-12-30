# BF-06 转发开销与性能基准

脚本：`scripts/ops/relay_benchmark.py`（urllib 逐请求计时，输出 avg/p50/p95/min/max/errors JSON；支持 `--url`、`--header` 对鉴权接口压测）。

## 基线（2026-12-30，8 次/URL，从开发机访问线上）

| 接口 | 次数 | 错误 | avg | p50 | p95 | min | max |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `GET /api/status` | 8 | 0 | 453.40 ms | 493.72 ms | 616.69 ms | 297.33 ms | 616.69 ms |
| `GET /api/pricing` | 8 | 0 | 600.73 ms | 599.83 ms | 746.93 ms | 521.62 ms | 746.93 ms |

- 起点是客户端到线上入口的公网 RTT 与服务端响应合计，p95 约 0.6–0.75s；`/api/pricing` 含 183 个可见模型与大 JSON 序列化，明显高于 `/api/status`（主要差在响应体构建/传输）。
- 转发热路径的对比基准（经 Astra vs 直连上游的首字延迟、p50/p95）需带内部测试 Key 运行：`python3 scripts/ops/relay_benchmark.py --url <endpoint> --header "Authorization: Bearer <token>" --count 20`，本轮未在本地保存密钥故不伪造数据。
- 暂未在 `/api/status` 或 `/api/pricing` 发现需要立即优化热路径的异常；若后续 `/api/pricing` p95 持续 >1s，优先给目录响应加 ETag/压缩缓存。
