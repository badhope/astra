# Astra Agent 评测任务集

`cmd/astra-agent-eval` 用于把一组真实 Agent 任务批量提交到 Astra，并汇总通过率、Goal 验收状态、步骤数、耗时与成本，供回归对比和 CI 发布门禁使用。

## 运行

```bash
cd cmd/astra-agent-eval
go build -o /tmp/astra-agent-eval .

/tmp/astra-agent-eval \
  --base https://astra.badhope.top \
  --token "$ASTRA_AGENT_TOKEN" \
  --tasks ../../docs/astra/evals/smoke.json \
  --project 12 \
  --model gpt-5.4 \
  --group default \
  --min-pass-rate 1 \
  --out /tmp/astra-eval.json
```

令牌可以是登录访问令牌，也可以是以 `astraci_` 开头的项目 CI 令牌：

- 登录令牌走 `/api/astra/agent/tasks`，可以自由选择模型、项目与权限模式。
- CI 令牌自动走 `/api/astra/agent/ci/tasks`，创建与轮询均使用 CI 路由；模型、分组和权限模式由令牌配置决定，`--project` 可省略（服务端绑定令牌所属项目）。CI 令牌同样支持任务级 `goal_mode` / `goal` / `acceptance_criteria`。

## 任务集字段

每个任务对象支持：

| 字段 | 说明 |
| --- | --- |
| `name` | 任务名称，写入任务标题与结果 |
| `prompt` | 任务描述 |
| `goal_mode` / `goal` / `acceptance_criteria` | Goal 验收闭环；填写任意目标或验收标准即自动开启 |
| `permission_mode` | `plan` / `edit` / `build` / `guarded` / `yolo`，单个任务可覆盖 `--mode` |
| `project_id` | 项目工作区 ID，可覆盖全局 `--project` |
| `expect_artifacts` | 期望出现在任务产物列表中的文件名 |
| `expect_artifact_contains` | 按产物名断言文件内容包含指定文本（对象：`{"report.md":["SQL","XSS"]}`，不区分大小写；登录令牌可用） |
| `expect_result_contains` | 期望最终结果包含的文本（不区分大小写） |

## 判定与门禁

- 任务状态必须为 `done`；失败或停止会直接判为未通过并输出原因。
- 开启 Goal 模式时，服务端验收状态必须为 `passed`。
- 所有 `expect_artifacts` 必须存在于任务产物中，所有 `expect_result_contains` 必须出现在最终结果中；配置了 `expect_artifact_contains` 时，评测 CLI 会用登录令牌下载产物并校验内容（项目 CI 令牌暂不支持产物内容断言）。
- 通过率低于 `--min-pass-rate` 时进程以非零退出码结束，并把 `ci_gate.ok=false` 写入结果 JSON。
- 等待单个任务超过 `--timeout` 秒会记录“等待超时”并继续评测下一个任务。

## 公开基准任务集

`docs/astra/evals/benchmark.json` 是面向公开对比的回归任务集，覆盖文件生成、Shell/Python 数据处理、测试编写、bug 修复、文本处理边界和安全审查报告，并通过 `expect_artifact_contains` 对产物内容做独立断言。

```bash
/tmp/astra-agent-eval \
  --base https://astra.badhope.top \
  --token "$ASTRA_ACCESS_TOKEN" \
  --tasks docs/astra/evals/benchmark.json \
  --model <模型名> --group <分组> \
  --min-pass-rate 0.8 \
  --out docs/astra/evals/benchmark-result.json
```

首次公开成绩与测试配置见 [`RESULTS.md`](./RESULTS.md)。
