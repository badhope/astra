# Astra 中转网关完整度计划（Model Gateway）

目标：中转网关作为「模型路由 + 协议转换 + 配额计费 + 渠道运营」的统一入口，和 Agent Harness 一样保持完整、可验证、可公开交付。本计划与 [`AGENT_MATURITY_PLAN.md`](./AGENT_MATURITY_PLAN.md) 并列维护，所有条目以真实代码/测试/线上验证为准。

## 协议与入口

- [x] OpenAI 兼容入口：`/v1/chat/completions`、`/v1/completions`、`/v1/responses`（含 WebSocket `/v1/responses`、`/responses/compact`）、`/v1/embeddings`、`/v1/rerank`、`/v1/audio/transcriptions|translations|speech`、`/v1/moderations`、`/v1/realtime`
- [x] Anthropic 协议入口：`/v1/messages`（原生 Claude Code 接入）；新增启用 `/v1/messages/count_tokens` 本地 token 计数（不调用上游、不预扣费/计费，保留 TokenAuth 与模型限流，缺省使用请求模型做计数）
- [x] Google Gemini 协议入口：`/v1beta/models/*path`、`/v1beta/models`、`/v1beta/openai/models`、`/v1/engines/:model/embeddings`
- [x] 图片/视频任务入口：OpenAI 图片协议由任务插件声明模型，`/v1/images/*` 未被插件声明的模型显式返回 400；Ali/Kling/Jimeng/Vidu/Doubao/Google/Hailuo/Sora/Vertex 任务平台已注册
- [x] 模型探测/健康：`/api/model-probe`、模型检测记录服务、渠道测试与健康检查
- [x] 明确不支持的 OpenAI 端点（`/v1/files*`、`/v1/fine-tunes*`、`/v1/images/variations`）返回显式 `RelayNotImplemented`，不会静默 404 或误路由

## 渠道与协议适配

- [x] 渠道适配器工厂注册覆盖 OpenAI、Anthropic、Gemini、阿里百炼/Ali、AWS Bedrock、百度、DeepSeek、火山引擎、腾讯、智谱、Moonshot、MiniMax、Mistral、Cohere、Jina、Ollama、Perplexity、xAI、Vertex AI、SiliconFlow、OpenRouter、Xinference、Cloudflare、Dify、Coze、Replicate、AdvancedCustom、Sub2API、NewAPI、ProviderPlugin
- [x] 任务型渠道插件覆盖 Suno / Kling / Jimeng / Vidu / Doubao / Google / Hailuo / Sora / Vertex / Alibaba
- [x] 各适配器对不支持的模态返回明确错误（不会把请求错误转发到错误上游）；关键适配器有独立单元测试
- [x] 模型映射、渠道参数覆盖、Responses 兼容工具/参数、Claude/Gemini 双向转换、流式 SSE 与工具调用解析

## 路由、稳定性与计费

- [x] 分组/优先级/权重选路、渠道重试与失败切渠、自动禁用/恢复、模型探测记录
- [x] 预扣费/结算/失败退款、按 token / 按次 / 阶梯计价、模型倍率/分组倍率、缓存计费、工具附加费、免费模型每日额度
- [x] 令牌管理、分组权限、模型白名单/限制、上下文长度限制、请求体限制、并发/速率限制、ParamCompatGuard 兜底
- [x] 管理员全量豁免与普通用户配额、成本/审计/账单/日志、财务视图、通知中心、工单、系统设置与 OAuth/SAML 登录
- [x] 运营后台：渠道、模型、定价、用户、令牌、兑换/订阅、日志、性能指标、可用性状态、公益账号与自动签到等

## 接入文档与客户端工具

- [x] 接入中心与「客户端与接入工具」目录（50+ 国内外客户端/平台，搜索与分类筛选，OpenAI/Anthropic/Responses 参数速查）
- [x] 帮助中心、API 文档、模型广场、状态页、密钥/访问令牌分层说明
- [x] 公开 README 中英文版本、Docker Compose/离线部署/演示环境/沙箱网络与部署文档

## 验证方式

- 协议/适配器/计费/路由相关 Go 单元测试通过；
- 线上 `https://astra.badhope.top/v1/models`、`/v1/chat/completions`、`/v1/messages/count_tokens` 等链路冒烟通过；
- 发布后 `/api/status` 版本号、三端仓库同步、私有运维仓备份同步一致。
