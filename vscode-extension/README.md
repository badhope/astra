# Astra AI for VSCode

在 VSCode 中直接使用 **Astra 模型网关与 Agent 工作台**：侧边栏流式对话、编辑器选区提问 / 解释 / 审查，复用 Astra 已上线的 OpenAI 兼容端点（`/v1/models`、`/v1/chat/completions`），不新增中转协议，也不上传遥测。

## 功能

- 活动栏 **Astra** 侧边栏：对话历史、流式回复、停止生成、清空对话、模型切换与刷新。
- 编辑器右键菜单（选中文本时显示）：
  - **Astra: 提问选中内容** — 输入问题并附带选区代码；
  - **Astra: 解释选中内容** — 解释作用、流程与注意点；
  - **Astra: 审查选中内容** — 指出 bug、安全风险、边界条件与改进点。
- 命令面板：`Astra: 打开对话`、`Astra: 设置 API Key`、`Astra: 清除 API Key`、`Astra: 选择模型`、`Astra: 清空当前对话`。
- 模型列表自动来自 `/v1/models`；默认优先使用设置中的 `astra.model` 或上次选择。
- 选区超过 12000 字符会自动截断并在提示中说明；对话历史保留最近 40 条消息。

## 安装

### 从 VSIX 安装

```bash
code --install-extension astra-vscode-<version>.vsix
```

或在 VSCode 扩展面板右上角 `...` → `Install from VSIX...`。

### 发布流水线

推送 `v*` tag 时 `.github/workflows/vscode-extension.yml` 会编译、跑单测、打包 VSIX 并上传到 GitHub Release。

## 配置

1. 在 Astra 控制台（默认 `https://astra.badhope.top`）创建 API Key。
2. VSCode 命令面板运行 **Astra: 设置 API Key** 并粘贴密钥。
   API Key 保存在 VSCode `SecretStorage`，不写入 `settings.json`，不会出现在日志或错误提示中。
3. 需要时在设置中同步调整 `astra.baseUrl`、`astra.model`、`astra.systemPrompt`、`astra.maxTokens`；可运行 **Astra: 选择模型** 切换默认模型。

## 开发

```bash
npm install
npm test        # tsc 类型编译 + esbuild 打包 + Node 单元测试（SSE、模型列表、流式输出、错误脱敏）
npm run package # 生成 astra-vscode-*.vsix
```

扩展使用 `eventsource-parser` 解析 OpenAI 兼容 SSE，使用 `marked` + `DOMPurify` 渲染并净化 Markdown，Webview 脚本和扩展宿主代码由 `esbuild` 打包为自包含文件（不打包 `node_modules`）；外部链接只允许 http/https/mailto 并交给系统浏览器打开。

## License

AGPL-3.0-only，见仓库根目录 `LICENSE` 与 `NOTICE`。
