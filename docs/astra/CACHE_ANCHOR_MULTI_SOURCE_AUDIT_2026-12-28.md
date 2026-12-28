# 多来源缓存锚点回归审计（2026-12-28）

## 覆盖范围

- `/api/pricing` 162 个公开模型：
  - 144 个对话模型 → `logproxy` 注入缓存锚点 v3（2780 字，约 2000 tokens）
  - 11 个 `gpt-6.3-astra-*` chat 模型 → `channel_affinity` 内置锚点（同为 v3）
  - 7 个图片/视频模型（`gpt-image-*`、`agnes-image-*`、`agnes-video-*`）→ 不适用 token 缓存，跳过
  - **155 个公开对话模型全部覆盖，含付费/免费/公益；未来新模型动态识别，无需白名单**

## 实测结果（公网真实调用，临时用户令牌，测试后已删）

| 来源 / 模型 | 结果 | 备注 |
|---|---|---|
| CodeKey `gpt-6.2-astra-CO` | 2018/2021、2019/2022 = **99.8%** | 需要 developer 角色；由 new-api 正常转换 |
| CodeKey `gpt-6.3-astra-CO` | 3780/4583 = **82.5%** | 冷启动后第二次命中 |
| Token88 `gpt-6.2-astra-TOG01` | 6016/7086、5888/7087 = **84.9% / 83.1%** | 已修复 system→developer 角色问题 |
| Token88 `codex-auto-review-TOG01` | 6016/6165 = **97.6%** | |
| Token88 `gpt-6.3-astra-TOG01` | 5376/6452 = **83.3%** | |
| Claude `claude-haiku-5-5-CO` | cache_read 2322/2318，约 **92%** | v3 锚点后正常 |
| DeepSeek OR（免费）`deepseek-v4.1-flash-OR` | 896/986 = **90.9%** | |
| Dragon3 `codex-auto-review-DRG01` | 1792/2022 = **88.6%** | |
| 云舟 `gpt-6-sol-YZG01` | 1792/2022 = **88.6%** | |
| xdcn `gpt-6.1-sol-XDG01` | 1500/2026 = **74.0%** | |
| OpenLux `gpt-6-sol-OLG01` | 2304/2507 = **91.9%** | 需预热后命中 |
| Leo Studio `gpt-6.1-sol-LS` | 10482/10487 = **99.9%** | |
| 银子API `gpt-6.3-astra-YZ` | 二次 1792/2022 = **88.6%**，三次可能回 0 | v3 已解决最小前缀；混池后端切换导致间歇 |
| 银子API `gpt-6.1-terra-YZ` | 直连 system/developer 均能命中；公网受混池影响 | |
| RelayCore `glm-5.3-flash-RN` | 上游响应无缓存字段 | 无法确认/上游未返回明细 |
| LGD `gpt-6.3-astra-LGD` | 首次 429、二次 200 无缓存 | 上游不稳定，已知阻塞 |
| 公益 `auto-FLM-free` | 返回 200 且带锚点，但不返回缓存明细 | 公益上游按特例处理 |

## 协议与兼容性回归

- OpenAI `/v1/chat/completions`（含裸路径 `/chat/completions`、`/pg` 游乐场）：锚点 + 规范化生效
- Anthropic `/v1/messages`：顶层 `system` 锚点 + `cache_proxy` `cache_control` 生效
- Responses `/v1/responses`：`instructions` 锚点；不支持该端点的模型会被 400 fallback 原样重试
- **工具调用**：带 tools 的 `gpt-6.2-astra-CO` 返回 200 且正常产出 `tool_calls`
- **流式 SSE**：`stream:true` 返回 `text/event-stream`，正常收到 `data:` 分片与 `[DONE]`
- `count_tokens`、非对话模态自动跳过；上游 400 自动回退原始请求一次，避免破坏兼容
- 免费模型同样注入锚点：`auto-FLM-free` / `agnes-2.5-flash-AG` 均返回 200

## 结论

- 主要“0 缓存”问题都找到了具体原因：Token88 角色转换、银子API 最小缓存前缀、混合池后端切换、公益上游无缓存明细；可修的两类已上线修复。
- 所有对话模型都统一进入强制调整链路；剩余无法强求的只有上游自身不稳定/混池/公益不返回明细，不影响正常调用。
- 公开仓同步：`26a6534`（含 `scripts/ops/request_policy.py`、`scripts/ops/cache_anchor_v3.txt` 与本文档）。