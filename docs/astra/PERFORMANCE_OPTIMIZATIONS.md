# Astra 网站与程序优化记录

## v1.3.0（2026-12-26）

- 客户端与接入工具目录从 53 个扩充到 **86 个**，补齐更多国内外聊天客户端（TypingMind、BetterChatGPT、Chatbot UI、SillyTavern、沉浸式翻译、Bob）、编程 Agent（OpenHands、Goose、Kilo Code、Qwen Code）、API/SDK（Apidog、Reqable、Yaak、Thunder Client、HTTPie、OpenAI Go/Java SDK、Vercel AI SDK、LiteLLM）、自动化/知识库（FastGPT、MaxKB、RAGFlow、Langflow、LangBot、AstrBot）以及模型平台入口（DeepSeek、Moonshot/Kimi、MiniMax、OpenAI、Anthropic、Google AI Studio、Groq、Together AI）。
- 全站相关入口文案由「50+」统一更新为「80+」，目录仍支持搜索、类别与国内外筛选。
- 模型广场手机端「筛选」按钮触控高度提升至 40px。

## v1.2.1（2026-12-26）

- 继续放大模型广场手机端筛选/排序/单位/视图切换与「展开线路」按钮的触控区域到 40px 以上，并让视图切换容器随之增高。

## v1.2.0（2026-12-26）

### 模型广场首屏减重

- `/models` 的模型详情抽屉（含 CodeMirror 代码块与 VChart 图表）改为按需加载，只有打开模型详情时才下载对应代码。
- 模型详情里的「性能」「API」页签改为独立懒加载：性能图表与调用示例代码块只在切到对应页签时加载。
- 速度榜 `RankingsBoard` 改为按需加载，仅访问 `/models?board=speed` 时加载榜单图表。
- 路由进入时并行触发 `/api/pricing` 预取，与 `/api/status` 权限检查同时进行，减少一次串行网络往返。

### 移动端触控与可读性

- 手机端顶部导航按钮与充值入口高度提升到 40px。
- 模型广场筛选胶囊、接入工具复制按钮、图文教程展收按钮等触控目标提升到 36–40px。

### 中转兼容性与配额口径

- Anthropic `/v1/messages/count_tokens` 在网关层绕过免费模型日限额、付费余额门禁与站点模型日限额：token 计数是本地计算，不应被当作模型调用拦截。
- Anthropic 路径的错误响应统一补齐顶层 `"type":"error"`，并将内部错误码映射为 Anthropic 错误类型；OpenAI 兼容路径保持原响应结构。
- 清理用户已删除后遗留的孤儿 API 令牌（共 34 条），数据库 `quick_check` 通过。
