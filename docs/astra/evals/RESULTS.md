# Astra Agent 公开基准成绩

> 首次公开记录：2026-12-25，Astra v0.0.208，评测任务集 `benchmark.json`，原始结果 `benchmark-result.json`。

## 测试配置

| 项目 | 值 |
| --- | --- |
| 服务地址 | `https://astra.badhope.top` |
| 模型 / 分组 | `deepseek-v4.1-flash-DL` / `free`（免费池，单任务成本 0） |
| 评测入口 | `cmd/astra-agent-eval`（v0.0.208） |
| 任务数 | 5 |
| 单任务超时 | 300 秒 |
| 通过门禁 | `--min-pass-rate 1`（要求全部通过） |
| 采样时间 | 2026-12-25 15:16–15:20 UTC |

本成绩是单模型单次公开采样，不代表所有模型或所有生产任务；免费上游渠道存在额度与波动，复测结果可能随渠道状态变化。每个任务都开启 Goal 验收，并通过产物内容断言做独立复核。

## 结果

| 任务 | 覆盖能力 | 状态 | Goal | 步数 | 耗时 |
| --- | --- | --- | --- | ---: | ---: |
| `python-unit-tests` | 多文件交付、unittest、除零异常 | PASS | passed | 12 | 38.1s |
| `shell-data-summary` | CSV 生成、统计聚合、文件写入 | PASS | passed | 9 | 38.1s |
| `python-bugfix-discount` | bug 修复、接口设计、边界校验 | PASS | passed | 12 | 42.2s |
| `text-slugify-test` | 字符串处理、边界测试 | PASS | passed | 11 | 36.2s |
| `security-review-report` | SQL 注入/XSS 识别、修复建议、测试思路 | PASS | passed | 8 | 72.3s |

**汇总：5/5 通过（100%），总耗时 226.9s，总成本 0。** 原始结果见 [`benchmark-result.json`](./benchmark-result.json)。

## 复现

```bash
go build -o /tmp/astra-agent-eval ./cmd/astra-agent-eval

/tmp/astra-agent-eval \
  --base https://astra.badhope.top \
  --token "$ASTRA_ACCESS_TOKEN" \
  --tasks docs/astra/evals/benchmark.json \
  --model deepseek-v4.1-flash-DL --group free \
  --min-pass-rate 1 \
  --out /tmp/benchmark-result.json
```

说明：`expect_artifact_contains` 需要登录访问令牌（用于下载产物）；项目 CI 令牌可运行任务但不支持产物内容断言。免费池容量有限，若上游返回 429/额度用尽，可换用其他模型或分组后按相同任务集复测并在结果中记录模型与时间。