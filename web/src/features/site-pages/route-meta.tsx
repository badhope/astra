// 全站单页的 title/描述/canonical/og 统一收口：SPA 只有一份 index.html，
// 不在这里按路径改写，搜索引擎和分享卡片拿到的永远是同一段文案。
import { useRouterState } from '@tanstack/react-router'
import { useEffect } from 'react'

const ORIGIN = 'https://astra.badhope.top'
const DEFAULT_TITLE = 'Astra · 多模型对话与对比，也能调用全部模型 API'
const DEFAULT_DESC =
  'Astra：打开就能和 Claude、GPT、Grok、DeepSeek、GLM、Kimi 等模型聊天，省钱/均衡/最强三档任选，还能多模型同屏对比；同一个账号也能拿密钥调用全部模型 API。'

const MAP: Record<string, { title: string; desc: string; noindex?: boolean }> = {
  '/': { title: DEFAULT_TITLE, desc: DEFAULT_DESC },
  '/models': {
    title: '模型广场 · 全部模型价格与分组对比 | Astra',
    desc: '全部模型的价格、分组与官方价对照：免费模型含每日免费额度，付费模型按实际用量从余额扣费。',
  },
  '/developer': {
    title: 'API 接入 · Base URL、API 密钥、代码示例与用量 | Astra',
    desc: 'Astra API 接入：Base URL、全模型 API 密钥（模型调用）、模型清单、cURL / Python / OpenAI SDK 示例、余额与用量日志。',
  },
  '/about': {
    title: '关于Astra · 分组与计费说明 | Astra',
    desc: 'Astra做的事：把各家 AI 模型收进一个密钥、统一计费、按分组路由；价格透明，按量扣费。',
  },
  '/apps': {
    title: '客户端与接入工具 · 80+ 国内外客户端/IDE/API 工具 | Astra',
    desc: '把 WorkBuddy、ZCode、Codex、Claude Code、Cherry Studio、Chatbox、Cursor、Cline、Dify、Postman 等 80+ 国内外工具接到Astra：支持搜索筛选、协议、Base URL 与模型名说明。',
  },
  '/docs': {
    title: 'API 文档 · OpenAI 兼容接口接入 | Astra',
    desc: 'Base URL、鉴权、OpenAI/Claude/Gemini 兼容、流式输出、推理模型、错误码与免费额度，一页查完。',
  },
  '/guide': {
    title: '新手指南 · 从注册到第一个模型，每个页面都讲清 | Astra',
    desc: '先认路再看免费模型、分组、后缀、计费与对话首页；不会写代码也能照着跑通第一个请求。',
  },
  '/help': {
    title: '帮助中心 · 购买/兑换/找回/退款/报错 | Astra',
    desc: '卡密怎么买、付款后卡密丢了怎么办、兑换失败、退款规则、限流与常见报错，一页说清。',
  },
  '/terms': { title: '服务条款 | Astra', desc: 'Astra服务说明、账号使用资格、使用规范、计费充值与退款、免责与条款变更。' },
  '/privacy': { title: '隐私政策 | Astra', desc: '我们收集哪些信息、用于什么、保存多久、如何删除，以及第三方模型平台的数据处理边界。' },
  '/aup': { title: '可接受使用政策 | Astra', desc: '禁止用途清单：违法内容、色情暴力、侵权、欺诈、攻击探测等，违规处理方式。' },
  '/tools': { title: '在线工具台 · 文档解析/网页抓取/对话 | Astra', desc: '不用装软件：上传文档提取正文、抓网页正文、直接用密钥开对话；解析在服务端完成，文件不落盘。' },
  '/wallet': { title: '钱包 · 余额、购买卡密与兑换 | Astra', desc: '查看余额、从第三方发卡平台购买卡密、兑换卡密、找回卡密与查看用量记录。' },
  '/support': { title: '客服工单 · 充值、订单与接口问题 | Astra', desc: '充值到账、订单查询、Key 与接口异常都可以在这里提交工单，管理员回复会直接出现在工单里。' },
  '/status': { title: '服务状态 · API 网关、数据库与备份演练 | Astra', desc: '实时查看 Astra API 网关、数据库可读写、自动备份与恢复演练状态。', noindex: true },
}

const OG_IMAGE = ORIGIN + '/brand/share.png'

function setTag(key: 'name' | 'property', value: string, content: string) {
  let el = document.head.querySelector<HTMLMetaElement>(`meta[${key}="${value}"]`)
  if (!el) {
    el = document.createElement('meta')
    el.setAttribute(key, value)
    document.head.appendChild(el)
  }
  el.setAttribute('content', content)
}

export function RouteMeta() {
  const pathname = useRouterState({ select: (s) => s.location.pathname })

  useEffect(() => {
    // 模型详情页的标题由 ModelDetails 按模型名动态写入，这里不要再抢回去。
    const segments = pathname.split('/').filter(Boolean)
    const isModelDetail = segments[0] === 'models' && segments.length >= 2
    if (isModelDetail) {
      setTag('name', 'robots', 'index, follow')
      let link = document.head.querySelector<HTMLLinkElement>('link[rel="canonical"]')
      if (!link) {
        link = document.createElement('link')
        link.rel = 'canonical'
        document.head.appendChild(link)
      }
      link.href = ORIGIN + pathname
      setTag('property', 'og:url', ORIGIN + pathname)
      return
    }
    const base = '/' + pathname.split('/').filter(Boolean)[0]
    const hit = MAP[pathname] || (pathname !== base ? MAP[base] : undefined)
    const m = hit || { title: DEFAULT_TITLE, desc: DEFAULT_DESC }
    // 未登记的路径走前端 404 页，HTTP 仍是 200，用 noindex 避免被当成软 404 收录
    setTag('name', 'robots', hit && !hit.noindex ? 'index, follow' : 'noindex, follow')
    document.title = m.title
    setTag('name', 'description', m.desc)
    setTag('property', 'og:title', m.title)
    setTag('property', 'og:description', m.desc)
    setTag('property', 'og:type', 'website')
    setTag('property', 'og:url', ORIGIN + pathname)
    setTag('property', 'og:image', OG_IMAGE)
    setTag('name', 'twitter:card', 'summary_large_image')
    setTag('name', 'twitter:title', m.title)
    setTag('name', 'twitter:description', m.desc)
    setTag('name', 'twitter:image', OG_IMAGE)
    let link = document.head.querySelector<HTMLLinkElement>('link[rel="canonical"]')
    if (!link) {
      link = document.createElement('link')
      link.rel = 'canonical'
      document.head.appendChild(link)
    }
    link.href = ORIGIN + pathname

    // 框架内的 useDocumentTitle/system config 会在稍后把 title 改回站名，
    // 这里守 3 秒，任何一次被覆盖都改回当前页标题。
    const guard = new MutationObserver(() => {
      if (document.title !== m.title) document.title = m.title
    })
    const titleEl = document.querySelector('title')
    if (titleEl) guard.observe(titleEl, { childList: true, characterData: true, subtree: true })
    const stop = window.setTimeout(() => guard.disconnect(), 3000)
    return () => {
      window.clearTimeout(stop)
      guard.disconnect()
    }
  }, [pathname])

  return null
}
