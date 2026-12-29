import { Check, Copy, ExternalLink, Search } from 'lucide-react'
import { copyToClipboard } from '@/lib/copy-to-clipboard'
import { useMemo, useState } from 'react'

const BASE_V1 = 'https://astra.badhope.top/v1'

type ToolCategory = 'all' | 'desktop' | 'coding' | 'api' | 'automation' | 'platform'
type ToolRegion = 'all' | 'cn' | 'intl'

type ToolItem = {
  name: string
  category: Exclude<ToolCategory, 'all'>
  region: Exclude<ToolRegion, 'all'>
  protocol: string
  note: string
  url?: string
  detailId?: string
  /** 是否展示可复制的 OpenAI 兼容 Base URL；平台/上游入口不展示，避免误导 */
  showBase?: boolean
}

const CATEGORY_LABEL: Record<ToolCategory, string> = {
  all: '全部',
  desktop: '桌面 / 网页聊天',
  coding: '编程工具 / IDE',
  api: 'API 调试 / SDK',
  automation: '自动化 / 知识库',
  platform: '平台入口',
}

const REGION_LABEL: Record<ToolRegion, string> = {
  all: '国内外',
  cn: '国内',
  intl: '国外',
}

const TOOLS: ToolItem[] = [
  // 已在上方提供手把手的常用客户端
  {
    name: 'WorkBuddy',
    category: 'coding',
    region: 'cn',
    protocol: 'OpenAI Chat',
    note: '腾讯桌面 Agent。设置 → 模型 → 添加自定义模型，接口地址填完整 /v1/chat/completions。',
    detailId: 'workbuddy',
  },
  {
    name: 'ZCode',
    category: 'coding',
    region: 'cn',
    protocol: 'Anthropic / OpenAI',
    note: '桌面 Agent，自动拉取模型。Claude 走 Anthropic 根地址，GPT 等走 OpenAI /v1。',
    detailId: 'zcode',
  },
  {
    name: 'Codex',
    category: 'coding',
    region: 'intl',
    protocol: 'OpenAI Responses',
    note: 'OpenAI Codex CLI / 桌面端。编辑 ~/.codex/config.toml，wire_api = "responses"。',
    detailId: 'codex',
    url: 'https://github.com/openai/codex',
  },
  {
    name: 'CC Switch',
    category: 'coding',
    region: 'cn',
    protocol: '一键导入',
    note: '把地址、Key、模型写入 Claude Code、Codex、Gemini CLI、WorkBuddy、ZCode。',
    detailId: 'ccswitch',
    url: 'https://ccswitch.io',
  },
  {
    name: 'Claude Code',
    category: 'coding',
    region: 'intl',
    protocol: 'Anthropic Messages',
    note: '设置 ANTHROPIC_BASE_URL 为站点根地址（不带 /v1），再写 AUTH_TOKEN 与模型别名。',
    detailId: 'claude-code',
    url: 'https://docs.anthropic.com/en/docs/claude-code/overview',
  },

  // 桌面 / 网页聊天客户端
  {
    name: 'Cherry Studio',
    category: 'desktop',
    region: 'cn',
    protocol: 'OpenAI 兼容',
    note: '设置 → 模型服务 → 添加提供商，类型选 OpenAI，API 地址填 /v1，再添加模型 ID。',
    url: 'https://www.cherry-ai.com/',
    showBase: true,
  },
  {
    name: 'Chatbox',
    category: 'desktop',
    region: 'cn',
    protocol: 'OpenAI 兼容',
    note: '模型提供商选择 OpenAI API 兼容，API 域名填 /v1，模型填完整 ID。',
    url: 'https://chatboxai.app/zh',
    showBase: true,
  },
  {
    name: 'LobeChat',
    category: 'desktop',
    region: 'cn',
    protocol: 'OpenAI 兼容',
    note: '服务商市场或自定义 OpenAI 服务商中填代理地址与 Key；自部署可用 OPENAI_PROXY_URL。',
    url: 'https://lobehub.com/',
    showBase: true,
  },
  {
    name: 'NextChat',
    category: 'desktop',
    region: 'cn',
    protocol: 'OpenAI 兼容',
    note: '设置 → 自定义接口，接口地址填 /v1，API Key 填本站密钥，模型填完整 ID。',
    url: 'https://github.com/ChatGPTNextWeb/NextChat',
    showBase: true,
  },
  {
    name: 'Open WebUI',
    category: 'desktop',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: '管理员设置 → 连接 → OpenAI API，Base URL 填 /v1；自部署可设 OPENAI_API_BASE_URL。',
    url: 'https://openwebui.com/',
    showBase: true,
  },
  {
    name: 'Jan',
    category: 'desktop',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: '设置 → 模型提供商 → 添加 OpenAI 兼容提供商，填 Base URL、Key，再添加模型。',
    url: 'https://jan.ai/',
    showBase: true,
  },
  {
    name: 'LibreChat',
    category: 'desktop',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: '在 librechat.yaml 的 custom 端点里配置 baseURL 和 apiKey，模型列表写完整 ID。',
    url: 'https://www.librechat.ai/',
    showBase: true,
  },
  {
    name: 'AnythingLLM',
    category: 'desktop',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: '设置 → LLM 偏好 → 通用 OpenAI，Base URL 填 /v1，填入 Key 与模型 ID。',
    url: 'https://anythingllm.com/',
    showBase: true,
  },
  {
    name: 'Msty',
    category: 'desktop',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: '添加 Remote Provider，选择 OpenAI 兼容并填写 /v1 地址与 Key。',
    url: 'https://msty.app/',
    showBase: true,
  },
  {
    name: 'ChatWise',
    category: 'desktop',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: '设置 → 模型 → 添加 OpenAI 兼容提供商，填 API Host 与 Key。',
    url: 'https://chatwise.app/',
    showBase: true,
  },
  {
    name: 'Page Assist',
    category: 'desktop',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: '浏览器扩展 → 设置 → OpenAI 兼容 API，填 Base URL、Key 并添加模型。',
    url: 'https://github.com/n4ze3m/page-assist',
    showBase: true,
  },
  {
    name: 'Enchanted',
    category: 'desktop',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: 'macOS / iOS 原生客户端，在模型设置里添加自定义 OpenAI 兼容地址与密钥。',
    url: 'https://github.com/AugustDev/enchanted',
    showBase: true,
  },
  {
    name: 'Big-AGI',
    category: 'desktop',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: '设置 → 服务 → OpenAI，填 API 地址与 Key；模型名称从模型广场复制。',
    url: 'https://big-agi.com/',
    showBase: true,
  },

  {
    name: 'TypingMind',
    category: 'desktop',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: '设置 → API / Custom endpoint，Base URL 填 /v1，API Key 填本站密钥，再添加模型 ID。',
    url: 'https://www.typingmind.com/',
    showBase: true,
  },
  {
    name: 'BetterChatGPT',
    category: 'desktop',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: '设置 → 自定义端点 / OpenAI 兼容，填 Base URL 为 /v1 与本站 Key；模型名完整填写。',
    url: 'https://github.com/ztjhz/BetterChatGPT',
    showBase: true,
  },
  {
    name: 'Chatbot UI',
    category: 'desktop',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: '自部署或托管版设置自定义 OpenAI 端点，API Host 填 /v1，填 Key 与模型。',
    url: 'https://github.com/mckaywrigley/chatbot-ui',
    showBase: true,
  },
  {
    name: 'SillyTavern',
    category: 'desktop',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: 'API 连接类型选 Chat Completion → Custom (OpenAI-compatible)，Custom Endpoint 填 /v1，填 Key、模型名。',
    url: 'https://sillytavern.app/',
    showBase: true,
  },
  {
    name: '沉浸式翻译',
    category: 'desktop',
    region: 'cn',
    protocol: 'OpenAI 兼容',
    note: '浏览器扩展 → 翻译服务 → 自定义 OpenAI，API 地址填 /v1，填本站 Key 与模型；适合网页/字幕翻译。',
    url: 'https://immersivetranslate.com/',
    showBase: true,
  },
  {
    name: 'Bob',
    category: 'desktop',
    region: 'cn',
    protocol: 'OpenAI 兼容',
    note: 'macOS 翻译与划词工具，服务里添加 OpenAI 兼容自定义服务，填 Base URL /v1、Key 与模型。',
    url: 'https://bobtranslate.com/',
    showBase: true,
  },
  // 编程工具
  {
    name: 'Cursor',
    category: 'coding',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: 'Models → 添加模型 / Override OpenAI Base URL，填 /v1 与 Key；部分内置 Agent 功能依赖 Cursor 订阅。',
    url: 'https://cursor.com/',
    showBase: true,
  },
  {
    name: 'Windsurf',
    category: 'coding',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: '在模型设置中找自定义模型 / BYOK，选择 OpenAI 兼容并填地址与 Key；不同版本入口略有差异。',
    url: 'https://windsurf.com/',
    showBase: true,
  },
  {
    name: 'Cline',
    category: 'coding',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: 'VS Code 安装 Cline → API Provider 选 OpenAI Compatible → Base URL 填 /v1，模型填完整 ID。',
    url: 'https://cline.bot/',
    showBase: true,
  },
  {
    name: 'Roo Code',
    category: 'coding',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: 'VS Code 安装 Roo Code → Provider 选 OpenAI Compatible，填 Base URL、Key 与模型 ID。',
    url: 'https://roocode.com/',
    showBase: true,
  },
  {
    name: 'Continue',
    category: 'coding',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: 'VS Code / JetBrains 插件。config.yaml 里新增 provider: openai、apiBase 填 /v1。',
    url: 'https://www.continue.dev/',
    showBase: true,
  },
  {
    name: 'Aider',
    category: 'coding',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: '终端工具。设置 OPENAI_API_KEY 与 OPENAI_BASE_URL，或写入 .aider.conf.yml。',
    url: 'https://aider.chat/',
    showBase: true,
  },
  {
    name: 'OpenCode',
    category: 'coding',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: '终端 Agent。配置自定义 OpenAI 兼容 provider，baseURL 填 /v1，模型写完整 ID。',
    url: 'https://opencode.ai/',
    showBase: true,
  },
  {
    name: 'Zed',
    category: 'coding',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: '设置 → AI → 配置 OpenAI 兼容提供商，填 API URL、Key 和模型名。',
    url: 'https://zed.dev/',
    showBase: true,
  },
  {
    name: 'Trae',
    category: 'coding',
    region: 'cn',
    protocol: 'OpenAI 兼容',
    note: '模型管理中添加自定义模型，填兼容 OpenAI 的地址与 Key；版本差异以客户端当前入口为准。',
    url: 'https://www.trae.cn/',
    showBase: true,
  },
  {
    name: '通义灵码',
    category: 'coding',
    region: 'cn',
    protocol: '兼容性视版本',
    note: '阿里通义系列 IDE 编程助手。部分版本支持自定义模型 / 网关，入口随版本变化；若无自定义地址用 Cline / Continue 替代。',
    url: 'https://lingma.aliyun.com/',
    showBase: true,
  },
  {
    name: 'CodeBuddy',
    category: 'coding',
    region: 'cn',
    protocol: '兼容性视版本',
    note: '腾讯 CodeBuddy IDE / 插件。查找自定义模型或 OpenAI 兼容设置；版本支持不一，可改用 Cline / Continue。',
    url: 'https://copilot.tencent.com/',
    showBase: true,
  },
  {
    name: '文心快码 Comate',
    category: 'coding',
    region: 'cn',
    protocol: '兼容性视版本',
    note: '百度编程助手。若当前版本支持自定义模型 / 网关可填入本站地址，否则使用通用 OpenAI 兼容插件。',
    url: 'https://comate.baidu.com/',
    showBase: true,
  },
  {
    name: 'CodeGeeX',
    category: 'coding',
    region: 'cn',
    protocol: '兼容性视版本',
    note: '智谱编程插件。查看设置中是否支持自定义 API / 兼容 OpenAI；不支持时选 Cline / Continue 等通用插件。',
    url: 'https://codegeex.cn/',
    showBase: true,
  },

  {
    name: 'OpenHands',
    category: 'coding',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: '开源编程 Agent。模型 provider 选 OpenAI 兼容 / LiteLLM，Base URL 填 /v1，模型写完整 ID；自部署可用 OPENAI_BASE_URL / LLM_BASE_URL。',
    url: 'https://github.com/All-Hands-AI/OpenHands',
    showBase: true,
  },
  {
    name: 'Goose',
    category: 'coding',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: 'Block 开源本地 Agent。设置里添加 OpenAI 兼容 provider，Base URL 填 /v1（或设 OPENAI_BASE_URL），填 Key 与模型。',
    url: 'https://block.github.io/goose/',
    showBase: true,
  },
  {
    name: 'Kilo Code',
    category: 'coding',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: 'VS Code 扩展，API Provider 选 OpenAI Compatible，Base URL 填 /v1，填 Key 与模型 ID。',
    url: 'https://kilocode.ai/',
    showBase: true,
  },
  {
    name: 'Qwen Code',
    category: 'coding',
    region: 'cn',
    protocol: 'OpenAI 兼容',
    note: '通义 Qwen Code CLI，使用 OpenAI 兼容模式时设置 OPENAI_BASE_URL=/v1、OPENAI_API_KEY 与 OPENAI_MODEL。',
    url: 'https://github.com/QwenLM/qwen-code',
    showBase: true,
  },
  // API 调试 / SDK
  {
    name: 'Postman',
    category: 'api',
    region: 'intl',
    protocol: 'HTTP / OpenAI',
    note: '新建请求：POST /v1/chat/completions，Authorization 填 Bearer sk-xxx，Body 用 JSON。',
    url: 'https://www.postman.com/',
    showBase: true,
  },
  {
    name: 'Apifox',
    category: 'api',
    region: 'cn',
    protocol: 'HTTP / OpenAI',
    note: '新建 POST 接口，填 /v1/chat/completions 与 Bearer 鉴权；可把 Key 放到环境变量。',
    url: 'https://apifox.com/',
    showBase: true,
  },
  {
    name: 'Bruno',
    category: 'api',
    region: 'intl',
    protocol: 'HTTP / OpenAI',
    note: '离线 API 客户端。新建 POST 请求，Bearer 认证填 Key，地址用 /v1/chat/completions。',
    url: 'https://www.usebruno.com/',
    showBase: true,
  },
  {
    name: 'Insomnia',
    category: 'api',
    region: 'intl',
    protocol: 'HTTP / OpenAI',
    note: '新建 POST 请求，Bearer Auth 填 Key，Body JSON 选择模型和 messages。',
    url: 'https://insomnia.rest/',
    showBase: true,
  },
  {
    name: 'Hoppscotch',
    category: 'api',
    region: 'intl',
    protocol: 'HTTP / OpenAI',
    note: '网页版 API 调试器。POST /v1/chat/completions，Headers 加 Authorization: Bearer ...。',
    url: 'https://hoppscotch.io/',
    showBase: true,
  },
  {
    name: 'curl',
    category: 'api',
    region: 'intl',
    protocol: 'HTTP / OpenAI',
    note: '命令行调试：curl 加 -H "Authorization: Bearer $KEY" 与 -d JSON，地址用 /v1/chat/completions。',
    url: 'https://curl.se/',
    showBase: true,
  },
  {
    name: 'OpenAI Python SDK',
    category: 'api',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: 'OpenAI(base_url=..., api_key=...) 后调用 chat.completions.create；base_url 要带 /v1。',
    url: 'https://github.com/openai/openai-python',
    showBase: true,
  },
  {
    name: 'OpenAI Node SDK',
    category: 'api',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: 'new OpenAI({ baseURL: ..., apiKey: ... })，baseURL 带 /v1；响应流式用 stream: true。',
    url: 'https://github.com/openai/openai-node',
    showBase: true,
  },

  {
    name: 'Apidog',
    category: 'api',
    region: 'cn',
    protocol: 'HTTP / OpenAI',
    note: 'API 设计调试客户端，新建 POST 请求 /v1/chat/completions，Header 加 Authorization: Bearer ...。',
    url: 'https://apidog.com/',
    showBase: true,
  },
  {
    name: 'Reqable',
    category: 'api',
    region: 'cn',
    protocol: 'HTTP / OpenAI',
    note: '跨平台 API 调试与抓包工具，新建 HTTP 请求，POST /v1/chat/completions，Header 加 Bearer。',
    url: 'https://reqable.com/',
    showBase: true,
  },
  {
    name: 'Yaak',
    category: 'api',
    region: 'intl',
    protocol: 'HTTP / OpenAI',
    note: '桌面 REST 客户端，新建 POST 请求填 /v1/chat/completions，Header 加 Authorization: Bearer 与 Content-Type。',
    url: 'https://yaak.app/',
    showBase: true,
  },
  {
    name: 'Thunder Client',
    category: 'api',
    region: 'intl',
    protocol: 'HTTP / OpenAI',
    note: 'VS Code 内的轻量 REST 客户端，POST /v1/chat/completions，填 Bearer Key。',
    url: 'https://www.thunderclient.com/',
    showBase: true,
  },
  {
    name: 'HTTPie',
    category: 'api',
    region: 'intl',
    protocol: 'HTTP / OpenAI',
    note: '命令行/桌面 HTTP 客户端，POST /v1/chat/completions，Header 加 Authorization: Bearer $KEY。',
    url: 'https://httpie.io/',
    showBase: true,
  },
  {
    name: 'OpenAI Go SDK',
    category: 'api',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: '官方 Go SDK：openai.NewClient(option.WithBaseURL(.../v1), option.WithAPIKey(...))。',
    url: 'https://github.com/openai/openai-go',
    showBase: true,
  },
  {
    name: 'OpenAI Java SDK',
    category: 'api',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: '官方 Java SDK：OpenAIClient 配置 baseUrl 为 /v1 与本站 apiKey。',
    url: 'https://github.com/openai/openai-java',
    showBase: true,
  },
  {
    name: 'Vercel AI SDK',
    category: 'api',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: 'createOpenAI({ baseURL: ".../v1", apiKey: ... }) 后调用 generateText / streamText。',
    url: 'https://ai-sdk.dev/',
    showBase: true,
  },
  {
    name: 'LiteLLM',
    category: 'api',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: '统一模型网关/客户端：模型配置 api_base 指向 /v1、api_key 填本站密钥。',
    url: 'https://github.com/BerriAI/litellm',
    showBase: true,
  },
  // 自动化 / 知识库
  {
    name: 'Dify',
    category: 'automation',
    region: 'cn',
    protocol: 'OpenAI 兼容',
    note: '设置 → 模型供应商 → OpenAI-API-compatible，填 API Base URL /v1、Key，添加模型。',
    url: 'https://dify.ai/',
    showBase: true,
  },
  {
    name: 'n8n',
    category: 'automation',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: 'OpenAI 节点 → 新建凭证，Base URL 填 /v1，API Key 填本站密钥；HTTP Request 也可直连。',
    url: 'https://n8n.io/',
    showBase: true,
  },
  {
    name: 'Flowise',
    category: 'automation',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: '添加 OpenAI / ChatOpenAI 节点，在凭证里填 Base Path /v1 与 Key，选择完整模型名。',
    url: 'https://flowiseai.com/',
    showBase: true,
  },
  {
    name: 'Coze 扣子',
    category: 'automation',
    region: 'cn',
    protocol: 'HTTP / 插件',
    note: '扣子不是 OpenAI 兼容客户端；在工作流或插件里用 HTTP 节点请求 /v1/chat/completions，并自行处理 Bearer Key。',
    url: 'https://www.coze.cn/',
  },
  {
    name: 'LangChain',
    category: 'automation',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: 'ChatOpenAI(base_url="https://astra.badhope.top/v1", api_key=..., model=...)。',
    url: 'https://www.langchain.com/',
    showBase: true,
  },
  {
    name: 'LlamaIndex',
    category: 'automation',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: 'OpenAILike 或 OpenAI 配置 api_base 为 /v1、api_key 为本站密钥，模型填完整 ID。',
    url: 'https://www.llamaindex.ai/',
    showBase: true,
  },

  {
    name: 'FastGPT',
    category: 'automation',
    region: 'cn',
    protocol: 'OpenAI 兼容',
    note: '模型配置 → 新增 OpenAI 兼容模型，Base URL 填 /v1，填本站 Key，模型名完整复制。',
    url: 'https://fastgpt.in/',
    showBase: true,
  },
  {
    name: 'MaxKB',
    category: 'automation',
    region: 'cn',
    protocol: 'OpenAI 兼容',
    note: '系统设置 → 模型管理 → 添加模型，选 OpenAI，API URL 填 /v1，填 Key 与模型。',
    url: 'https://maxkb.cn/',
    showBase: true,
  },
  {
    name: 'RAGFlow',
    category: 'automation',
    region: 'cn',
    protocol: 'OpenAI 兼容',
    note: '模型供应商 → 添加 OpenAI-API-Compatible，Base URL 填 /v1，API Key 填本站密钥。',
    url: 'https://ragflow.io/',
    showBase: true,
  },
  {
    name: 'Langflow',
    category: 'automation',
    region: 'intl',
    protocol: 'OpenAI 兼容',
    note: '拖入 OpenAI 组件，OpenAI API Base 填 /v1，API Key 填本站密钥，选择模型。',
    url: 'https://www.langflow.org/',
    showBase: true,
  },
  {
    name: 'LangBot',
    category: 'automation',
    region: 'cn',
    protocol: 'OpenAI 兼容',
    note: 'LLM 提供商选 OpenAI 兼容，Base URL 填 /v1，填本站 Key 与模型；可接 QQ/微信等机器人。',
    url: 'https://github.com/langbot-app/LangBot',
    showBase: true,
  },
  {
    name: 'AstrBot',
    category: 'automation',
    region: 'cn',
    protocol: 'OpenAI 兼容',
    note: '服务提供商选择 OpenAI，API Base URL 填 /v1，填 Key 与模型；常用于 QQ/频道机器人。',
    url: 'https://github.com/AstrBotDevs/AstrBot',
    showBase: true,
  },
  // 模型平台 / 常用入口（不是客户端，避免用户误填）
  {
    name: '阿里云百炼 / 通义',
    category: 'platform',
    region: 'cn',
    protocol: '平台入口',
    note: '阿里云模型平台与通义系列入口，属于模型提供方而非客户端；如要使用本站中转，请在上方客户端中配置本站地址。',
    url: 'https://bailian.console.aliyun.com/',
  },
  {
    name: '智谱开放平台',
    category: 'platform',
    region: 'cn',
    protocol: '平台入口',
    note: '智谱 GLM / CodeGeeX 生态的模型平台入口；个人客户端接入请选择支持自定义 OpenAI 兼容地址的工具。',
    url: 'https://open.bigmodel.cn/',
  },
  {
    name: '火山方舟',
    category: 'platform',
    region: 'cn',
    protocol: '平台入口',
    note: '字节跳动模型平台入口，属于上游模型平台；本站客户端接入请使用 OpenAI 兼容 Base URL。',
    url: 'https://www.volcengine.com/product/ark',
  },
  {
    name: '腾讯云',
    category: 'platform',
    region: 'cn',
    protocol: '平台入口',
    note: '腾讯云模型/开发平台入口；不是客户端，不能把本站地址填进平台侧模型市场。',
    url: 'https://cloud.tencent.com/',
  },
  {
    name: '百度千帆',
    category: 'platform',
    region: 'cn',
    protocol: '平台入口',
    note: '百度智能云模型平台入口；如要使用本站中转，请在支持自定义地址的客户端或 SDK 中配置。',
    url: 'https://qianfan.cloud.baidu.com/',
  },
  {
    name: '硅基流动',
    category: 'platform',
    region: 'cn',
    protocol: '平台入口',
    note: '模型聚合/推理平台入口；本站已有统一 API，无需在客户端里重复叠加聚合层。',
    url: 'https://siliconflow.cn/',
  },
  {
    name: 'ModelScope 魔搭',
    category: 'platform',
    region: 'cn',
    protocol: '平台入口',
    note: '模型社区与推理平台入口；客户端接入本站仍使用统一 Base URL 和本站密钥。',
    url: 'https://modelscope.cn/',
  },
  {
    name: 'OpenRouter',
    category: 'platform',
    region: 'intl',
    protocol: '平台入口',
    note: '国外模型聚合平台入口；如已使用本站中转，不必再套一层 OpenRouter。',
    url: 'https://openrouter.ai/',
  },  {
    name: 'DeepSeek 开放平台',
    category: 'platform',
    region: 'cn',
    protocol: '平台入口',
    note: 'DeepSeek 官方模型开放平台入口；属于上游提供方，客户端接入本站请填写统一 Base URL。',
    url: 'https://platform.deepseek.com/',
  },
  {
    name: 'Moonshot / Kimi 开放平台',
    category: 'platform',
    region: 'cn',
    protocol: '平台入口',
    note: 'Moonshot / Kimi 模型开放平台入口；使用本站中转时无需再单独申请上游 Key。',
    url: 'https://platform.moonshot.cn/',
  },
  {
    name: 'MiniMax 开放平台',
    category: 'platform',
    region: 'cn',
    protocol: '平台入口',
    note: 'MiniMax 模型开放平台入口；属于上游提供方，客户端接入本站请使用统一 Base URL 和本站 Key。',
    url: 'https://platform.minimaxi.com/',
  },
  {
    name: 'OpenAI 开放平台',
    category: 'platform',
    region: 'intl',
    protocol: '平台入口',
    note: 'OpenAI 官方模型平台入口；使用本站中转时无需再单独申请 OpenAI Key。',
    url: 'https://platform.openai.com/',
  },
  {
    name: 'Anthropic Console',
    category: 'platform',
    region: 'intl',
    protocol: '平台入口',
    note: 'Anthropic 官方控制台入口；Claude 模型可经本站 Anthropic Messages 协议接入。',
    url: 'https://console.anthropic.com/',
  },
  {
    name: 'Google AI Studio',
    category: 'platform',
    region: 'intl',
    protocol: '平台入口',
    note: 'Google Gemini 模型平台入口；使用本站中转时无需再单独申请 Google AI Key。',
    url: 'https://aistudio.google.com/',
  },
  {
    name: 'Groq',
    category: 'platform',
    region: 'intl',
    protocol: '平台入口',
    note: 'Groq 高速推理平台入口；属于上游提供方，本站已统一聚合模型与计费。',
    url: 'https://console.groq.com/',
  },
  {
    name: 'Together AI',
    category: 'platform',
    region: 'intl',
    protocol: '平台入口',
    note: 'Together AI 模型平台入口；属于上游提供方，如已使用本站不必重复叠加。',
    url: 'https://www.together.ai/',
  },
]

export const TOOL_COUNT = TOOLS.length


function CopyBaseButton() {
  const [copied, setCopied] = useState(false)
  const onCopy = async () => {
    const ok = await copyToClipboard(BASE_V1)
    if (!ok) return
    setCopied(true)
    window.setTimeout(() => setCopied(false), 1500)
  }
  return (
    <button type='button' className='astra-apps-dir-copy' onClick={onCopy}>
      {copied ? <Check className='h-3 w-3' /> : <Copy className='h-3 w-3' />}
      {copied ? '已复制' : '复制'}
    </button>
  )
}

export function AppsToolDirectory() {
  const [query, setQuery] = useState('')
  const [category, setCategory] = useState<ToolCategory>('all')
  const [region, setRegion] = useState<ToolRegion>('all')

  const counts = useMemo(() => {
    const map: Record<string, number> = {}
    for (const tool of TOOLS) map[tool.category] = (map[tool.category] || 0) + 1
    return map
  }, [])

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    return TOOLS.filter((tool) => {
      if (category !== 'all' && tool.category !== category) return false
      if (region !== 'all' && tool.region !== region) return false
      if (!q) return true
      return `${tool.name} ${tool.protocol} ${tool.note} ${CATEGORY_LABEL[tool.category]}`
        .toLowerCase()
        .includes(q)
    })
  }, [query, category, region])

  return (
    <section id='tool-directory' className='astra-apps-panel astra-apps-dir'>
      <div className='astra-apps-dir-head'>
        <div>
          <span className='astra-apps-kicker'>TOOL DIRECTORY · 持续补充</span>
          <h2>全部接入工具</h2>
          <p>
            共 {TOOLS.length} 个入口，覆盖桌面聊天、IDE / 编程 Agent、API 调试、自动化平台与常见模型平台。
            支持自定义 OpenAI 兼容地址的工具，填同一个 Base URL 和本站 Key 就能用；模型名请从
            <a href='/models'> 模型广场</a> 完整复制。
          </p>
        </div>
        <div className='astra-apps-dir-count'>
          <b>{filtered.length}</b>
          <span>个结果</span>
        </div>
      </div>

      <div className='astra-apps-dir-toolbar'>
        <label className='astra-apps-dir-search'>
          <Search className='h-4 w-4' />
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder='搜索工具，例如 Cherry、Cursor、Dify、Postman…'
            aria-label='搜索接入工具'
          />
          {query ? (
            <button type='button' onClick={() => setQuery('')} aria-label='清空搜索'>
              清空
            </button>
          ) : null}
        </label>
        <div className='astra-apps-dir-filters' aria-label='按类别筛选'>
          {(Object.keys(CATEGORY_LABEL) as ToolCategory[]).map((key) => (
            <button
              key={key}
              type='button'
              className={category === key ? 'is-active' : ''}
              onClick={() => setCategory(key)}
            >
              {CATEGORY_LABEL[key]}
              {key !== 'all' ? <span>{counts[key] || 0}</span> : null}
            </button>
          ))}
        </div>
        <div className='astra-apps-dir-filters' aria-label='按地区筛选'>
          {(Object.keys(REGION_LABEL) as ToolRegion[]).map((key) => (
            <button
              key={key}
              type='button'
              className={region === key ? 'is-active' : ''}
              onClick={() => setRegion(key)}
            >
              {REGION_LABEL[key]}
            </button>
          ))}
        </div>
      </div>

      {filtered.length ? (
        <div className='astra-apps-dir-grid'>
          {filtered.map((tool) => (
            <article key={tool.name} className='astra-apps-dir-card'>
              <div className='astra-apps-dir-card-top'>
                <h3>{tool.name}</h3>
                <div className='astra-apps-dir-tags'>
                  <span>{REGION_LABEL[tool.region]}</span>
                  <span>{tool.protocol}</span>
                </div>
              </div>
              <p>{tool.note}</p>
              {tool.showBase ? (
                <div className='astra-apps-dir-base'>
                  <span>Base URL</span>
                  <code>{BASE_V1}</code>
                  <CopyBaseButton />
                </div>
              ) : null}
              <div className='astra-apps-dir-links'>
                {tool.detailId ? (
                  <a href={`#${tool.detailId}`}>查看详细步骤 →</a>
                ) : (
                  <span className='astra-apps-dir-muted'>按客户端设置项填写</span>
                )}
                {tool.url ? (
                  <a href={tool.url} target='_blank' rel='noopener noreferrer'>
                    官网 / 文档 <ExternalLink className='inline h-3 w-3' />
                  </a>
                ) : null}
              </div>
            </article>
          ))}
        </div>
      ) : (
        <div className='astra-apps-dir-empty'>
          没找到匹配的工具。试试换关键词，或直接看
          <a href='/docs'> API 文档</a>：只要支持自定义 OpenAI 兼容地址，就能把地址填成 <code>{BASE_V1}</code>。
        </div>
      )}

      <div className='astra-apps-dir-foot'>
        <div>
          <b>通用规则：先分清协议，再填地址</b>
          <p>
            OpenAI Chat Completions / Responses 填 <code>{BASE_V1}</code>；Anthropic Messages 填
            <code> https://astra.badhope.top</code>，不要带 <code>/v1</code>。不确定客户端要求哪个地址，先看
            <a href='#protocols'> 协议与 Base URL 速查</a>。
          </p>
        </div>
        <a className='astra-apps-btn astra-apps-btn-primary' href='/developer/keys'>
          去创建 API Key →
        </a>
      </div>
    </section>
  )
}

export const TOOL_DIRECTORY_CSS = `
.astra-apps-dir-head { display:flex; align-items:flex-start; justify-content:space-between; gap:16px; }
.astra-apps-dir-head h2 { margin:5px 0 7px; font-family:var(--aw-serif); font-size:21px; line-height:1.3; font-weight:700; letter-spacing:-.025em; }
.astra-apps-dir-head p { margin:0; max-width:760px; font-size:11.5px; line-height:1.75; color:var(--astra-v-sub); }
.astra-apps-dir-head p a, .astra-apps-dir-empty a, .astra-apps-dir-foot p a { color:var(--astra-v-ink); font-weight:600; text-decoration:underline; text-underline-offset:2px; }
.astra-apps-dir-count { flex:none; min-width:76px; padding:9px 11px; border:1px solid var(--astra-v-line-soft); border-radius:12px; background:color-mix(in oklab,var(--astra-v-paper) 70%,transparent); text-align:center; }
.astra-apps-dir-count b { display:block; font-family:var(--aw-serif); font-size:22px; line-height:1.1; color:var(--astra-v-ink); }
.astra-apps-dir-count span { display:block; margin-top:3px; font-size:10px; color:var(--astra-v-sub); }
.astra-apps-dir-toolbar { display:flex; flex-direction:column; gap:9px; margin-top:15px; padding:14px; border:1px solid var(--astra-v-line-soft); border-radius:14px; background:color-mix(in oklab,var(--astra-v-paper) 55%,transparent); }
.astra-apps-dir-search { display:flex; align-items:center; gap:8px; min-height:42px; padding:9px 12px; border:1px solid var(--astra-v-line); border-radius:11px; background:var(--astra-v-surface); color:var(--astra-v-sub); }
.astra-apps-dir-search input { flex:1; min-width:0; border:0; outline:none; background:transparent; color:var(--astra-v-ink); font-size:12.5px; }
.astra-apps-dir-search input::placeholder { color:var(--astra-v-faint); opacity:.8; }
.astra-apps-dir-search button { flex:none; min-height:30px; border:0; background:transparent; color:var(--astra-v-sub); font-size:11px; cursor:pointer; }
.astra-apps-dir-filters { display:flex; flex-wrap:wrap; align-items:center; gap:6px; }
.astra-apps-dir-filters button { display:inline-flex; align-items:center; gap:5px; min-height:32px; padding:5px 10px; border:1px solid var(--astra-v-line); border-radius:999px; background:var(--astra-v-surface); color:var(--astra-v-sub); font-size:11px; font-weight:600; cursor:pointer; transition:all .15s ease; }
.astra-apps-dir-filters button:hover { color:var(--astra-v-ink); border-color:#c8c0b1; }
.astra-apps-dir-filters button.is-active { background:var(--astra-v-ink); color:var(--astra-v-surface); border-color:var(--astra-v-ink); }
.astra-apps-dir-filters button span { font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:9.5px; opacity:.65; }
.astra-apps-dir-grid { display:grid; grid-template-columns:repeat(3,minmax(0,1fr)); gap:11px; margin-top:13px; }
.astra-apps-dir-card { display:flex; flex-direction:column; min-width:0; min-height:148px; padding:15px; border:1px solid var(--astra-v-line-soft); border-radius:14px; background:color-mix(in oklab,var(--astra-v-surface) 82%,transparent); transition:border-color .16s ease, box-shadow .16s ease; }
.astra-apps-dir-card:hover { border-color:var(--astra-v-line); box-shadow:0 10px 24px rgba(24,25,20,.055); }
.astra-apps-dir-card-top { display:flex; align-items:flex-start; justify-content:space-between; gap:8px; }
.astra-apps-dir-card h3 { margin:0; font-size:13px; line-height:1.4; font-weight:700; color:var(--astra-v-ink); letter-spacing:-.01em; }
.astra-apps-dir-tags { display:flex; flex-wrap:wrap; justify-content:flex-end; gap:4px; }
.astra-apps-dir-tags span { padding:2px 6px; border:1px solid var(--astra-v-line-soft); border-radius:999px; background:var(--astra-v-paper); color:var(--astra-v-sub); font-size:9.5px; font-weight:600; white-space:nowrap; }
.astra-apps-dir-card p { flex:1; margin:8px 0 0; font-size:11px; line-height:1.7; color:var(--astra-v-sub); }
.astra-apps-dir-base { display:flex; align-items:center; gap:6px; margin-top:9px; padding:6px 7px; border:1px solid var(--astra-v-line-soft); border-radius:8px; background:var(--astra-v-paper); min-width:0; }
.astra-apps-dir-base > span { flex:none; font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:9px; font-weight:600; color:var(--astra-v-sub); }
.astra-apps-dir-base code { flex:1; min-width:0; font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:9.5px; color:var(--astra-v-ink); overflow-wrap:anywhere; }
.astra-apps-dir-copy { flex:none; display:inline-flex; align-items:center; justify-content:center; gap:3px; min-height:28px; padding:4px 7px; border:1px solid var(--astra-v-line); border-radius:7px; background:var(--astra-v-surface); color:var(--astra-v-sub); font-size:10px; cursor:pointer; }
.astra-apps-dir-copy:hover { color:var(--astra-v-ink); }
.astra-apps-dir-links { display:flex; align-items:center; justify-content:space-between; gap:8px; margin-top:10px; padding-top:8px; border-top:1px solid var(--astra-v-line-soft); font-size:10.5px; }
.astra-apps-dir-links a { display:inline-flex; align-items:center; min-height:28px; color:var(--astra-v-ink); font-weight:600; text-decoration:none; }
.astra-apps-dir-links a:hover { text-decoration:underline; }
.astra-apps-dir-links a:last-child { color:var(--astra-v-sub); font-weight:500; }
.astra-apps-dir-muted { color:var(--astra-v-sub); font-size:10px; }
.astra-apps-dir-empty { margin-top:14px; padding:24px 16px; border:1px dashed var(--astra-v-line); border-radius:13px; text-align:center; font-size:12px; line-height:1.8; color:var(--astra-v-sub); }
.astra-apps-dir-empty code { font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:11px; color:var(--astra-v-ink); }
.astra-apps-dir-foot { display:flex; align-items:center; justify-content:space-between; gap:14px; margin-top:14px; padding:12px 13px; border:1px solid var(--astra-v-line-soft); border-radius:12px; background:color-mix(in oklab,var(--astra-v-paper) 55%,transparent); }
.astra-apps-dir-foot b { display:block; margin-bottom:3px; font-size:11.5px; color:var(--astra-v-ink); }
.astra-apps-dir-foot p { margin:0; font-size:11px; line-height:1.75; color:var(--astra-v-sub); }
.astra-apps-dir-foot code { font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:10px; color:var(--astra-v-ink); }
.astra-apps-dir-foot .astra-apps-btn { flex:none; }
@media (max-width: 1080px) {
  .astra-apps-dir-grid { grid-template-columns:repeat(2,minmax(0,1fr)); }
}
@media (max-width: 760px) {
  .astra-apps-dir-head { flex-direction:column; gap:10px; }
  .astra-apps-dir-count { display:flex; align-items:baseline; gap:6px; min-width:0; padding:7px 10px; }
  .astra-apps-dir-count b { font-size:16px; }
  .astra-apps-dir-count span { margin-top:0; }
  .astra-apps-dir-grid { grid-template-columns:1fr; gap:9px; }
  .astra-apps-dir-card { min-height:0; padding:14px; }
  .astra-apps-dir-copy { min-height:34px; padding:5px 10px; font-size:11px; }
  .astra-apps-dir-links a { min-height:34px; }
  .astra-apps-dir-filters button { min-height:34px; }
  .astra-apps-dir-foot { flex-direction:column; align-items:flex-start; }
}
`
