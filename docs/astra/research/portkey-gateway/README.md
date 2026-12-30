# Portkey Gateway 参考结论（Wave 1 W1-01）

- 快照：`refs/portkey-gateway` @ `669825cb`，MIT，TypeScript；统计见 `inventory.csv`。
- 已吸收：请求级重试预算 `X-Astra-Max-Retries`（v1.22.8）。
- 不采纳：跨模型 fallback 链（破坏计费/输出模型归属，保留渠道级 fallback）、配置 DSL/hooks/缓存服务、providers 全量适配器。
- 结论页与逐项对照见 `analysis.md`、`gap.md`、`meta.json`。
