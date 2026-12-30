# openmeter 分析（Wave 4）

OpenMeter（openmeterio/openmeter，Apache-2.0，Go）：CloudEvents 用量事件、计量聚合、额度与订阅计费 API。

## 与 Astra 能力对照

| 参考能力 | Astra 现状 | 决策 |
| --- | --- | --- |
| 标准化用量事件 | Astra 日志结构已含 model/group/token/usage/quota 字段，可映射 CloudEvents 风格事件 | 口径已覆盖，不引 Kafka/ClickHouse |
| 计量聚合/额度 | Astra 令牌额度、分组倍率、模型限价/缓存 token 计费已实现 | 已覆盖 |
| 对账/导出 | 暂未提供独立导出接口 | 记录 P2，不引外部计量服务 |

## 结论

不引入 OpenMeter 服务栈；保留其「事件→聚合→额度」口径作为后续对账设计参考。
