import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import {
  ArrowRight,
  BookOpen,
  Bot,
  Check,
  ChevronRight,
  Copy,
  FileText,
  KeyRound,
  LayoutGrid,
  PlayCircle,
  Plug,
  RefreshCw,
  Terminal,
  Trophy,
} from 'lucide-react'
import { useMemo, useState } from 'react'
import { toast } from 'sonner'

import { SectionPageLayout } from '@/components/layout/components/section-page-layout'

import { DeveloperSubnav } from './subnav'
import { getApiKeys } from '@/features/keys/api'
import { API_KEY_STATUS } from '@/features/keys/constants'
import { buildCurl, buildJs, buildPython } from '@/features/keys/key-tools'
import { ManualCopyDialog } from '@/features/keys/manual-copy-dialog'
import { buildTierData } from '@/features/astra-chat/tiers'
import { copyToClipboard } from '@/lib/copy-to-clipboard'
import { formatQuota } from '@/lib/format'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

const API_ORIGIN = 'https://astra.badhope.top'
const BASE_V1 = `${API_ORIGIN}/v1`

type Entry = {
  title: string
  desc: string
  to: string
  icon: typeof KeyRound
}

const ENTRIES: Entry[] = [
  { title: 'API 密钥', desc: '创建、停用与限制密钥；查看每个密钥的额度、分组与最近使用。', to: '/developer/keys', icon: KeyRound },
  { title: '用量日志', desc: '按模型、密钥核对 token、费用与耗时。', to: '/developer/usage', icon: FileText },
  { title: 'API 调试台', desc: '填入密钥直接发一次真实请求，查看首字延迟和返回。', to: '/developer/playground', icon: PlayCircle },
  { title: '接口文档', desc: '含 4 步图文接入截图；鉴权、流式输出、兼容说明与错误码。', to: '/docs', icon: BookOpen },
  { title: '模型广场', desc: '对比模型价格、缓存命中、速度与可用线路。', to: '/models', icon: LayoutGrid },
  { title: '客户端与工具', desc: '可搜索 86 个国内外客户端、IDE、API 与自动化平台接入说明。', to: '/apps', icon: Plug },
  { title: '速度榜', desc: '在模型广场里看真实输出速度排行，挑更快的线路。', to: '/models?board=speed', icon: Trophy },
]

const EXTRA_LINKS = [
  { title: '新手指南', desc: '6 步图文教程：从首页聊天到创建密钥、调试、充值', to: '/guide', icon: Terminal },
  { title: '帮助中心', desc: '卡密、余额、发票与售后问题，附界面截图', to: '/help', icon: RefreshCw },
  { title: '在线工具台', desc: '不装软件：文档解析、网页抓取、带密钥直接对话', to: '/tools', icon: Terminal },
]

type CodeTab = 'curl' | 'python' | 'js'
type ProtocolTab = 'openai' | 'anthropic' | 'responses'

const CODE_TABS: Array<{ key: CodeTab; label: string }> = [
  { key: 'curl', label: 'cURL' },
  { key: 'python', label: 'Python' },
  { key: 'js', label: 'OpenAI JS' },
]

const PROTOCOLS: Record<ProtocolTab, { label: string; url: string; hint: string }> = {
  openai: { label: 'OpenAI', url: BASE_V1, hint: 'Chat Completions / Responses 用这个；只填到 /v1。' },
  anthropic: { label: 'Anthropic', url: API_ORIGIN, hint: 'Claude Code / ZCode 的 Anthropic 协议用这个，不要带 /v1。' },
  responses: { label: 'Responses', url: BASE_V1, hint: 'Codex / Responses 客户端用这个；不要写 /responses 路径。' },
}

function keyStatusLabel(status: number) {
  if (status === API_KEY_STATUS.ENABLED) return '启用'
  if (status === API_KEY_STATUS.EXPIRED) return '已过期'
  if (status === API_KEY_STATUS.EXHAUSTED) return '额度用完'
  return '停用'
}

export function AccessCenterBody({ embedded = false }: { embedded?: boolean }) {
  const user = useAuthStore((s) => s.auth.user)
  const [copied, setCopied] = useState<CodeTab | null>(null)
  const [copiedBase, setCopiedBase] = useState<ProtocolTab | null>(null)
  const [protocol, setProtocol] = useState<ProtocolTab>('openai')
  const [codeTab, setCodeTab] = useState<CodeTab>('curl')
  const [manualOpen, setManualOpen] = useState(false)
  const [manualValue, setManualValue] = useState('')

  const keysQuery = useQuery({
    queryKey: ['developer-overview-keys'],
    queryFn: async () => {
      const res = await getApiKeys({ p: 1, size: 100 })
      if (!res.success) throw new Error(res.message || 'failed')
      return res.data?.items || []
    },
    staleTime: 15_000,
    retry: false,
  })

  const tierQuery = useQuery({
    queryKey: ['developer-example-model'],
    queryFn: buildTierData,
    staleTime: 5 * 60_000,
    retry: false,
  })

  const keys = keysQuery.data || []
  const enabledKeys = useMemo(
    () => keys.filter((k) => k.status === API_KEY_STATUS.ENABLED),
    [keys]
  )
  const defaultModel = useMemo(() => {
    const list = tierQuery.data?.all || []
    return (list.find((m) => !m.free) || list[0])?.model || ''
  }, [tierQuery.data])
  const exampleModel = defaultModel || '从模型广场复制的完整模型名'
  const snippetKey = 'sk-你的API密钥'
  const snippetText =
    codeTab === 'curl'
      ? buildCurl(exampleModel, snippetKey)
      : codeTab === 'python'
        ? buildPython(exampleModel, snippetKey)
        : buildJs(exampleModel, snippetKey)

  const flash = (kind: CodeTab) => {
    setCopied(kind)
    window.setTimeout(() => setCopied((cur) => (cur === kind ? null : cur)), 1800)
  }

  const showManual = (value: string) => {
    setManualValue(value)
    setManualOpen(true)
  }

  const copySnippet = async () => {
    if (await copyToClipboard(snippetText)) {
      flash(codeTab)
      toast.success('已复制示例代码，请把 sk-你的API密钥 替换成你的 API 密钥')
    } else {
      showManual(snippetText)
    }
  }

  const copyProtocolUrl = async () => {
    const url = PROTOCOLS[protocol].url
    if (await copyToClipboard(url)) {
      setCopiedBase(protocol)
      toast.success('已复制 Base URL')
      window.setTimeout(() => setCopiedBase((cur) => (cur === protocol ? null : cur)), 1800)
    } else {
      showManual(url)
    }
  }

  const activeKeyCount = enabledKeys.length
  const usedQuota = keys.reduce((sum, k) => sum + (k.used_quota || 0), 0)
  const visibleKeys = keys.slice(0, 3)

  return (
    <div className={cn('x6-page x6-dev-v2', embedded && 'x6-embedded')}>
      {!embedded && <DeveloperSubnav />}
      <header className='x6-page-head'>
        <div className='x6-page-head-main'>
          <span className='x6-kicker'>DEVELOPER HUB · 一个地址接入全部模型</span>
          <h1>接入中心</h1>
          <p>
            三步拿到密钥、填好 Base URL 并跑通第一条请求。兼容 OpenAI Chat / Responses、Anthropic Messages 与 Gemini 原生调用。
          </p>
        </div>
        <div className='x6-page-head-actions'>
          <Link to='/docs' className='x6-ghost-btn'>
            <BookOpen className='h-4 w-4' />
            API 文档
          </Link>
          <Link to='/developer/keys' className='x6-primary-btn'>
            <KeyRound className='h-4 w-4' />
            管理 API 密钥
          </Link>
        </div>
      </header>

      <div className='x6-dev-steps'>
        <article className='x6-dev-step'>
          <div className='n'>01 / CREATE KEY</div>
          <div>
            <h3>创建 API 密钥</h3>
            <p style={{ marginTop: 7 }}>默认分组即可调用全部在售模型；模型限制可随时在密钥详情修改。</p>
          </div>
          <div className='x6-dev-keypreview'>
            <code>{keysQuery.isLoading ? '正在读取密钥…' : activeKeyCount ? `已启用 ${activeKeyCount} 个密钥` : '还没有 API 密钥'}</code>
            <Link to='/developer/keys' className='x6-dev-copy'>
              {activeKeyCount ? '管理' : '去创建'}
            </Link>
          </div>
        </article>

        <article className='x6-dev-step'>
          <div className='n'>02 / PICK PROTOCOL</div>
          <div>
            <h3>选择协议与地址</h3>
            <p style={{ marginTop: 7 }}>同一把密钥，按客户端要求填对应 Base URL，不用重复建 Key。</p>
          </div>
          <div style={{ marginTop: 'auto', display: 'flex', flexDirection: 'column', gap: 8 }}>
            <div className='x6-dev-protocols' role='tablist' aria-label='协议选择'>
              {(Object.keys(PROTOCOLS) as ProtocolTab[]).map((key) => (
                <button
                  key={key}
                  type='button'
                  role='tab'
                  aria-selected={protocol === key}
                  className={protocol === key ? 'on' : ''}
                  onClick={() => setProtocol(key)}
                >
                  {PROTOCOLS[key].label}
                </button>
              ))}
            </div>
            <div className='x6-dev-keypreview'>
              <code>{PROTOCOLS[protocol].url}</code>
              <button type='button' className='x6-dev-copy' onClick={() => void copyProtocolUrl()}>
                {copiedBase === protocol ? <Check className='h-3 w-3' /> : <Copy className='h-3 w-3' />}
                {copiedBase === protocol ? '已复制' : '复制'}
              </button>
            </div>
            <p style={{ fontSize: 10.5 }}>{PROTOCOLS[protocol].hint}</p>
          </div>
        </article>

        <article className='x6-dev-step'>
          <div className='n'>03 / VERIFY</div>
          <div>
            <h3>发一条请求验证</h3>
            <p style={{ marginTop: 7 }}>用下面的代码或在调试台直接跑通，返回 200 就完成接入。</p>
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginTop: 'auto' }}>
            <div className='x6-code-tabs' role='tablist' aria-label='代码示例语言' style={{ marginTop: 0 }}>
              {CODE_TABS.map((tab) => (
                <button
                  key={tab.key}
                  type='button'
                  role='tab'
                  aria-selected={codeTab === tab.key}
                  className={cn(codeTab === tab.key && 'on')}
                  onClick={() => setCodeTab(tab.key)}
                >
                  {tab.label}
                </button>
              ))}
            </div>
          </div>
          <div className='x6-dev-code-card'>
            <button type='button' className='x6-dev-copy' onClick={() => void copySnippet()}>
              {copied === codeTab ? <Check className='h-3 w-3' /> : <Copy className='h-3 w-3' />}
              {copied === codeTab ? '已复制' : '复制'}
            </button>
            <pre><code>{snippetText}</code></pre>
          </div>
        </article>
      </div>

      <section className='x6-dev-stats' aria-label='账户概览'>
        <div className='x6-dev-stat'>
          <span>账户余额</span>
          <b>{formatQuota(user?.quota || 0)}</b>
          <small><Link to='/wallet' className='x6-inline-link'>去钱包充值</Link></small>
        </div>
        <div className='x6-dev-stat'>
          <span>累计消耗</span>
          <b>{formatQuota(user?.used_quota || 0)}</b>
          <small>账号历史总用量</small>
        </div>
        <div className='x6-dev-stat'>
          <span>启用中的密钥</span>
          <b>{keysQuery.isLoading ? '—' : activeKeyCount}</b>
          <small>共 {keys.length} 个 · <Link to='/developer/keys' className='x6-inline-link'>管理</Link></small>
        </div>
        <div className='x6-dev-stat'>
          <span>密钥累计消耗</span>
          <b>{formatQuota(usedQuota)}</b>
          <small>模型调用累计请求 {user?.request_count?.toLocaleString('zh-CN') || 0} 次</small>
        </div>
      </section>

      <div className='x6-dev-grid'>
        <section className='x6-dev-panel'>
          <div className='x6-dev-panel-head'>
            <h2>我的 API 密钥</h2>
            <Link to='/developer/keys'>管理全部密钥 <ArrowRight className='h-3.5 w-3.5' /></Link>
          </div>
          {keysQuery.isLoading ? (
            <div className='x6-dev-key-sub' style={{ padding: '10px 0' }}>正在读取密钥…</div>
          ) : visibleKeys.length ? (
            visibleKeys.map((k) => {
              const enabled = k.status === API_KEY_STATUS.ENABLED
              return (
                <div className='x6-dev-key-row' key={k.id}>
                  <div style={{ minWidth: 0 }}>
                    <div className='x6-dev-key-name'>
                      {k.name || '未命名密钥'}
                      <span className={cn('x6-dev-pill', enabled ? 'on' : 'off')}>{keyStatusLabel(k.status)}</span>
                    </div>
                    <div className='x6-dev-key-sub'>sk-astra-•••••••• · 创建于 {k.created_time ? new Date(k.created_time * 1000).toLocaleDateString('zh-CN') : '—'}</div>
                  </div>
                  <div style={{ minWidth: 0 }}>
                    <div className='x6-dev-key-group'>{k.group || '默认分组'}</div>
                    <div className='x6-dev-key-sub'>{k.unlimited_quota ? '不限额度' : `剩余 ${formatQuota(k.remain_quota || 0)}`}</div>
                  </div>
                  <div className='x6-dev-key-usage'>
                    已用 {formatQuota(k.used_quota || 0)}<br />{k.model_limits_enabled ? '已设模型限制' : '全部模型可用'}
                  </div>
                  <Link to='/developer/keys' className='x6-dev-copy'>查看</Link>
                </div>
              )
            })
          ) : (
            <div style={{ padding: '8px 0 4px' }}>
              <p style={{ fontSize: 11.5, lineHeight: 1.7, color: 'var(--astra-v-sub)' }}>
                还没有 API 密钥。创建一把默认分组密钥，就能调用模型广场里的全部在售模型。
              </p>
              <Link to='/developer/keys' className='x6-dev-copy' style={{ marginTop: 9, textDecoration: 'none' }}>
                去创建第一把密钥 <ChevronRight className='h-3 w-3' />
              </Link>
            </div>
          )}
          <div className='x6-dev-note'>密钥仅在创建时完整显示一次，泄露后可立即重置。</div>
        </section>

        <aside className='x6-dev-panel'>
          <div className='x6-dev-panel-head'>
            <h2>端点速查</h2>
            <span className='x6-dev-pill off'>Base URL 复制</span>
          </div>
          {[
            { method: 'POST /v1/chat/completions', desc: 'OpenAI Chat 兼容 · 最通用', tone: 'on', label: 'OpenAI' },
            { method: 'POST /v1/responses', desc: 'Codex / Responses 客户端', tone: 'blue', label: 'Responses' },
            { method: 'POST /v1/messages', desc: 'Claude 原生客户端', tone: 'amber', label: 'Anthropic' },
            { method: 'POST /v1/messages/count_tokens', desc: '本地 token 计数 · 不扣余额', tone: 'off', label: 'Anthropic' },
            { method: 'GET /v1/models', desc: '列出当前可用模型', tone: 'off', label: '只读' },
          ].map((item) => (
            <div className='x6-dev-endpoint' key={item.method}>
              <div style={{ minWidth: 0 }}>
                <code>{item.method}</code>
                <div className='d'>{item.desc}</div>
              </div>
              <span className={cn('x6-dev-pill', item.tone === 'on' ? 'on' : item.tone)}>{item.label}</span>
            </div>
          ))}
          <div className='x6-dev-note'>
            Claude 原生地址填 <code>{API_ORIGIN}</code>，不要带 <code>/v1</code>；OpenAI 客户端填 <code>/v1</code>。
          </div>
        </aside>
      </div>

      <section className='x6-dev-panel x6-dev-agent-proto'>
        <div className='x6-dev-panel-head'>
          <h2><Bot className='inline h-4 w-4 -translate-y-px' /> Agent 互操作协议</h2>
          <span className='x6-dev-pill on'>A2A v0.3 · 远程 MCP</span>
        </div>
        <p className='x6-dev-note'>
          把 Astra 托管 Agent 接入外部 AI 客户端或其它 Agent：A2A 使用标准 Agent Card 发现与 JSON-RPC 2.0；MCP 已支持工具发现与远程任务。两者都使用自己的 Bearer 令牌鉴权。
        </p>
        <div className='x6-dev-agent-grid'>
          <div className='x6-dev-agent-card'>
            <div>
              <b>A2A Agent Card</b>
              <small>浏览器或 A2A 客户端可直接读取公开展示能力、技能与鉴权方式</small>
            </div>
            <code>{API_ORIGIN}/.well-known/agent-card.json</code>
            <div className='x6-dev-agent-actions'>
              <button
                type='button'
                onClick={() => void copyToClipboard(`${API_ORIGIN}/.well-known/agent-card.json`).then((ok) => ok ? toast.success('已复制 A2A Agent Card 地址') : toast.error('复制失败'))}
              >
                <Copy className='h-3.5 w-3.5' /> 复制 Card 地址
              </button>
              <a href={`${API_ORIGIN}/.well-known/agent-card.json`} target='_blank' rel='noreferrer'>
                查看 JSON <ArrowRight className='h-3.5 w-3.5' />
              </a>
            </div>
          </div>
          <div className='x6-dev-agent-card'>
            <div>
              <b>JSON-RPC 2.0 Endpoint</b>
              <small>支持 message/send、tasks/get、tasks/cancel；任务复用同一套项目权限、队列与计费护栏</small>
            </div>
            <code>{API_ORIGIN}/api/astra/agent/a2a</code>
            <div className='x6-dev-agent-actions'>
              <button
                type='button'
                onClick={() => void copyToClipboard(`${API_ORIGIN}/api/astra/agent/a2a`).then((ok) => ok ? toast.success('已复制 A2A Endpoint') : toast.error('复制失败'))}
              >
                <Copy className='h-3.5 w-3.5' /> 复制 Endpoint
              </button>
              <Link to='/docs'>
                查看鉴权说明 <ArrowRight className='h-3.5 w-3.5' />
              </Link>
            </div>
          </div>
        </div>
      </section>

      <section className='x6-dev-panel'>
        <div className='x6-dev-panel-head'>
          <h2>常用入口</h2>
          <Link to='/developer/keys'>管理全部密钥 <ArrowRight className='h-3.5 w-3.5' /></Link>
        </div>
        <div className='x6-dev-links'>
          {ENTRIES.map((item) => {
            const Icon = item.icon
            return (
              <a key={item.to} href={item.to} className='x6-dev-link'>
                <Icon className='h-[16px] w-[16px]' />
                <span style={{ minWidth: 0 }}>
                  <b>{item.title}</b>
                  <small>{item.desc}</small>
                </span>
              </a>
            )
          })}
        </div>
        <div className='x6-dev-extra'>
          {EXTRA_LINKS.map((item) => {
            const Icon = item.icon
            return (
              <a key={item.to} href={item.to}>
                <Icon className='h-3.5 w-3.5' />
                {item.title}
              </a>
            )
          })}
        </div>
      </section>

      <ManualCopyDialog
        open={manualOpen}
        onOpenChange={setManualOpen}
        title='手动复制接入信息'
        description='浏览器阻止了自动复制。内容已选中，请按 Ctrl/⌘ + C 复制，或点击下方按钮再试一次。'
        value={manualValue}
      />
    </div>
  )
}

export function DeveloperCenter() {
  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>接入中心</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <AccessCenterBody />
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
