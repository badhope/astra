# Change Log

## 1.13.1

- 首次发布：Astra 侧边栏流式对话、模型选择、选区提问/解释/审查。
- 复用 Astra OpenAI 兼容 `/v1/models` 与 `/v1/chat/completions`；API Key 存入 VSCode SecretStorage。
- 增加 SSE 跨分片解析、401/403/429 友好错误与单元测试。
