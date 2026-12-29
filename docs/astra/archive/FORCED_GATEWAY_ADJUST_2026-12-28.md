# 强制网关请求调整：固定缓存锚点 + 无损规范化（2026-12-28）

## 目标

不再只给用户“建议”或依赖用户手动打开 Prompt Helper：所有经过网关的付费 token 对话请求由网关直接调整，在**不伪造上下文、不改写用户/助手消息、不跨用户复用答案**的前提下，让请求天然带上一段 >1k token 的稳定前缀，从而显著抬升缓存命中。

## 已上线的强制调整链路

入口：`logproxy.py`（127.0.0.1:3001）承接 `/v1/*`，Nginx 裸路径 `/chat/completions` 等也已改走它；所有请求在转发给 New API 之前执行 `request_policy.adjust_gateway_request()`：

1. **确定性规范化**（所有模型，含免费）：
   - 只清理 `system` / `developer` 消息和 tool description 中的 BOM、零宽字符、CRLF、行尾空白、3 段以上空行；代码块原样保留。
   - 工具定义按名称稳定排序。
   - user / assistant / tool 调用与返回内容完全不改。
2. **固定缓存锚点注入**（付费 token 模型）：
   - 复用 `/opt/astra/cache_anchor_v2.txt`（1546 字，实测约 1116 tokens）作为统一固定前缀；已含锚点标记则跳过，保证幂等。
   - OpenAI 聊天格式 `/v1/chat/completions`：写入第一条 system/developer 消息之前；没有 system 则新建一条 system 消息。
   - Anthropic 原生格式 `/v1/messages`：写入顶层 `system`（字符串直接前置；数组则前置 text block）。
   - Responses 格式 `/v1/responses`：写入 `instructions` 之前；无 instructions 则新建。
   - 跳过以下请求：非对话模态（image/video/embedding/rerank/audio/tts/whisper/moderation）、`count_tokens`、已带锚点的请求。2026-12-28 更新：免费、按次、新上线对话模型也全部注入锚点。
   - `gpt-6.3-astra*` 的 chat 请求继续由 `channel_affinity_setting.rules.shared-cache` 的内置锚点操作注入（日志确认跳过避免双锚点）；其 `/v1/responses` 由 logproxy 注入。
3. **Claude 代理侧修复**：
   - `cache_proxy.py` 原先用 `字符数 / 3.2` 估算 token，中文锚点被低估为 ~480 tokens (<1024)，导致 Claude 不注入 `cache_control`。
   - 改为 CJK 感知估算（中文约 0.78 token/字 + 西文 4 字符/token），实测锚点估算 1072 tokens；Claude 代理请求可正常在 system 前缀打 `cache_control: ephemeral`。
4. **兼容性保护**：
   - 调整后请求若被上游返回 400，logproxy 自动回退原始请求重试一次（日志 `400 on adjusted ... retry raw`）。
   - 原始请求体仍用于计费/日志归属；聊天日志默认只记元数据，不记 prompt/回复正文。
   - 跳过 `count_tokens`；流式 SSE 原样透传。

## 模型 / 来源差异

- 模型族：Claude 走顶层 system 或 chat system 消息锚点 + 代理 `cache_control`；GPT/Codex、Gemini、Grok 等走 chat system 消息锚点；Responses 走 instructions 锚点；图像/按次模型不注入。
- 来源：付费 token 来源（Token88 / Dragon3 / OpenLux / 云舟 / xdcn / 银子API / CodeKey / RelayCore / HubCodex / LGD 等）统一加锚点；Claude 代理来源由 `cache_proxy` 继续做 `cache_control` 断点；`gpt-6.3-astra*` chat 由原有 `channel_affinity` 锚点，其他模型由 logproxy；免费池/按次池不注入。
- 全局 `prompt_cache_key=shared`、渠道粘性、`cache-first` 分组策略保持不变。

## 实测验收（2026-12-28）

- 临时测试令牌（测试后已删除）经 `http://127.0.0.1:3001/v1/chat/completions` 调 `gpt-6.2-astra-TOG01`：
  - 返回 200；`usage.prompt_tokens = 1128`（用户 12 tokens + 锚点 ~1116 tokens），证明锚点真实进入上游请求。
- 临时测试令牌调 `claude-haiku-5-5-CO` 经 `/v1/messages` 两次：
  - 两次均 200；`input_tokens=105/131`，`cache_read_input_tokens=1264/1236`，缓存占比约 92%/90%，证明 Claude 锚点 + `cache_control` 生效。
- 测试 `/v1/responses` 对不支持该端点的 `gpt-6.3-astra-TOG01`：logproxy 自动回退 raw 重试，最终仍返回上游原始 400（未造成额外错误）。
- 裸路径 `/chat/completions` 同样返回 200、prompt_tokens=1128。
- 免费模型也注入锚点（`agnes-2.5-flash-AG` prompt_tokens 从 79 升至 1054）；`/api/pricing`、`/prompt-helper` 200；`astra-logproxy`、`astra-cache-proxy`、`astra-tools`、`astra-api@3011` 均 active。
- 公开仓已同步 `scripts/ops/request_policy.py` 与本文档；私有运维侧已同步 `logproxy.py` / `cache_proxy.py`。

## 注意

- 锚点本身是固定中性 system 约定，所有请求逐字一致，不含用户隐私；首次请求全价计费，后续命中按各线路缓存价计费。
- 免费模型不注入锚点，避免消耗其上游免费 token 额度；如后续希望免费池也强制命中，可单独评估上游配额后再开启。