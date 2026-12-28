# Prompt Cache Helper · 按模型与来源整理请求（2026-12-28）

## 目标

在不伪造缓存前缀、不跨用户复用回答、不改写 user/assistant 语义的前提下，把“提高缓存命中 + 帮用户规范提问”做成可落地的能力：

1. **确定性请求规范化**：只清理 `system` / `developer` 文本与 tool description（BOM、零宽字符、CRLF、行尾空白、3 段以上空行），代码块原样保留；工具定义按名称稳定排序；补齐 `prompt_cache_key=shared`（仅付费 token 线路）。user / assistant / tool 消息内容不动。
2. **按模型族整理提问**：Claude 用 XML 标签，GPT/Codex 用 Markdown 分节，Gemini 用明确小节，DeepSeek / Kimi / Qwen / GLM / MiniMax / 混元用紧凑的「目标 / 约束 / 输出格式」；图像或按次模型只做提示词整理。
3. **按来源标注缓存能力**：Token88、Dragon3、OpenLux、云舟、xdcn、银子API、CodeKey、RelayCore、HubCodex、LGD、Leo Studio、玖观/按次等后缀识别到来源，并给出对应的缓存策略提示。

## 已上线位置

- 模块：服务端 `/opt/astra/request_policy.py`；公开副本 `scripts/ops/request_policy.py`。
- 站内页面：`https://astra.badhope.top/prompt-helper`（`/cache-helper` 301 到它）。
- API（经 Nginx `/api/tools/`）：
  - `GET /api/tools/prompt-profiles`：返回模型族与来源策略矩阵。
  - `POST /api/tools/prompt-optimize`：
    - `{"action":"format","model":"...","prompt":"..."}`：按模型风格整理提问，不调用模型。
    - `{"action":"normalize","model":"...","request":{...}}`：返回规范化后的请求体与报告。
    - `{"action":"audit","model":"...","request":{...}}`：缓存友好度体检（日期/UUID/请求 ID/工具顺序/多个 system 块等）。
- 生产链路：`astra-cache-proxy.service` 处理 Claude 代理来源（CodeKey / Dragon3 / OpenLux / HubCodex 等）时，在注入 `cache_control` 之前先执行确定性规范化；400 时回退原始请求重试。
- 非 Claude / 非代理流量保持透明，不做隐式改写；用户可通过 `/prompt-helper` 或 API 自行规范化后再请求。页面里的「AI 润色」由浏览器使用用户自己的 Astra API Key 调用低价模型 `gpt-6.3-astra-YZ`，Key 不保存到本站服务器。

## 模型族风格矩阵

| 模型族 | 风格 | 说明 |
|---|---|---|
| Claude | XML 标签 | `<task>` / `<constraints>` / `<output_format>`；代理来源注入 cache_control，Token88 / 云舟等直连来源走上游自动前缀缓存 |
| GPT / Codex | Markdown 分节 | 目标 / 约束 / 输出格式；固定 system 与 tools |
| Gemini | Markdown 分节 | 任务 / 约束 / 输出格式 |
| DeepSeek / Kimi / Qwen / GLM / MiniMax / 混元 | 紧凑分节 | 目标 / 约束 / 输出格式；稳定前缀，变化放尾部 |
| 图像 / 按次 | 图像提示词 | 主体 / 画面 / 风格；不承诺 token 缓存 |

## 来源能力矩阵（摘要）

| 来源后缀 | 来源 | 策略 |
|---|---|---|
| `-CO` | CodeKey | prompt_cache_key + Claude 代理 cache_control |
| `-TOG*` | Token88 | prompt_cache_key；Claude 直连上游自动缓存 |
| `-DRG*` | Dragon3 | prompt_cache_key + Claude 代理 cache_control |
| `-OLG*` / `-CG*` | OpenLux | prompt_cache_key + Claude 代理 cache_control |
| `-YZG*` | 云舟API | prompt_cache_key；Claude 直连上游自动缓存 |
| `-XDG*` | xdcn | prompt_cache_key |
| `-YZ` | 银子API | prompt_cache_key |
| `-HUB` | HubCodex | prompt_cache_key + Claude 代理 cache_control |
| `-RC/RP/RR/RK/RN` | RelayCore | prompt_cache_key |
| `-LGD` | LGD | prompt_cache_key（已知上游 403 阻塞保留） |
| `-LS` | Leo Studio | 共享前缀 |
| `-JG` / `-BI/-LM/-RI` | 按次 / 图像池 | 不承诺 token 缓存，按提示词整理 |

## 安全与边界

- 不伪造历史对话前缀，不跨用户共享回答；命中依赖客户端保持 system/tools 稳定。
- 不做静默语义改写：确定性规范化只处理非代码段空白与工具顺序；AI 润色是页面显式点击 + 用户自有 Key。
- 页面与接口不接收/不保存 API Key；`/api/tools/prompt-optimize` 限流 30 次/分钟/IP。
- 缓存命中结论以真实探针与日志为准，工具只给出请求侧优化建议。

## 验收（2026-12-28）

- 单测：`normalize_request` 幂等、user/assistant 内容不变、代码块原样保留、tools 排序、system/tools 空白清理。
- 公网：`/prompt-helper` 200；`/api/tools/prompt-profiles` ok；`/api/tools/prompt-optimize` 的 format / normalize / audit 正常返回；`astra-tools.service`、`astra-cache-proxy.service` active。
- 现有缓存策略不变：低缓存付费线路隐藏、高缓存线路带 `cache-first` 仍由 `cache_strategy_sync.py` 每分钟维护。