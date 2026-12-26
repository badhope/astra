import { useQuery } from '@tanstack/react-query'
import { copyToClipboard } from '@/lib/copy-to-clipboard'
import { Link } from '@tanstack/react-router'
import {
  ArrowUpRight,
  BookOpen,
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

import { SectionPageLayout } from '@/components/layout'
import { Button } from '@/components/ui/button'
import { getApiKeys } from '@/features/keys/api'
import { API_KEY_STATUS } from '@/features/keys/constants'
import {
  buildCurl,
  buildJs,
  buildPython,
} from '@/features/keys/key-tools'
import { ManualCopyDialog } from '@/features/keys/manual-copy-dialog'
import { buildTierData } from '@/features/xj-chat/tiers'
import { cn } from '@/lib/utils'
import { formatQuota } from '@/lib/format'
import { useAuthStore } from '@/stores/auth-store'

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
  { title: '客户端与工具', desc: '可搜索 80+ 国内外客户端、IDE、API 与自动化平台接入说明。', to: '/apps', icon: Plug },
  { title: '速度榜', desc: '在模型广场里看真实输出速度排行，挑更快的线路。', to: '/models?board=speed', icon: Trophy },
]

const EXTRA_LINKS = [
  { title: '新手指南', desc: '6 步图文教程：从首页聊天到创建密钥、调试、充值', to: '/guide', icon: Terminal },
  { title: '帮助中心', desc: '卡密、余额、发票与售后问题，附界面截图', to: '/help', icon: RefreshCw },
  { title: '在线工具台', desc: '不装软件：文档解析、网页抓取、带密钥直接对话', to: '/tools', icon: Terminal },
]

type CopyKind = 'base' | 'key' | 'config' | 'curl' | 'python' | 'js'
type CodeTab = 'curl' | 'python' | 'js'

const CODE_TABS: Array<{ key: CodeTab; label: string }> = [
  { key: 'curl', label: 'cURL' },
  { key: 'python', label: 'Python' },
  { key: 'js', label: 'OpenAI JS' },
]

export function AccessCenterBody({ embedded = false }: { embedded?: boolean }) {
  const user = useAuthStore((s) => s.auth.user)
  const [copied, setCopied] = useState<CopyKind | null>(null)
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

  const flash = (kind: CopyKind) => {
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

  const activeKeyCount = enabledKeys.length
  const usedQuota = keys.reduce((sum, k) => sum + (k.used_quota || 0), 0)

  return (
    <div className={cn('x6-page', embedded && 'x6-embedded')}>
      <header className='x6-page-head'>
        <div className='x6-page-head-main'>
          <span className='x6-kicker'>模型 API 接入</span>
          <h1>API 接入</h1>
          <p>这里只汇总接入流程、代码示例、余额用量和常用入口；API 密钥的创建、复制与接入配置，统一在「API 密钥」页管理。</p>
        </div>
        <div className='x6-page-head-actions'>
          <Button type='button' className='x6-primary-btn' render={<Link to='/developer/keys' />}>
            <KeyRound className='h-4 w-4' />
            管理 API 密钥
          </Button>
        </div>
      </header>

          <section className='x6-flow' aria-label='接入流程'>
            {[
              { n: 1, label: '充钱进去', hint: '账户余额里有钱，调用才会扣费', done: (user?.quota || 0) > 0, to: '/wallet', cta: '去钱包充值' },
              { n: 2, label: '创建密钥', hint: '在 API 密钥页创建一把，就能调全部模型', done: keys.length > 0, to: '/developer/keys', cta: '管理密钥' },
              { n: 3, label: '挑一个模型', hint: '去模型广场看价格、缓存与速度', done: keys.length > 0, to: '/models', cta: '去模型广场' },
              { n: 4, label: '发第一次请求', hint: '调试台里填密钥点发送，看到回复就算通', done: (user?.request_count || 0) > 0, to: '/developer/playground', cta: '去调试台' },
            ].map((step) => (
              <Link key={step.n} to={step.to} className={cn('x6-flow-step', step.done && 'is-done')}>
                <span className='x6-flow-n'>{step.done ? <Check className='h-3.5 w-3.5' /> : step.n}</span>
                <span className='x6-flow-copy'>
                  <b>{step.label}</b>
                  <small>{step.hint}</small>
                </span>
              </Link>
            ))}
          </section>

          <Link
            to='/apps'
            className='mt-3 flex flex-wrap items-center justify-between gap-2 rounded-2xl border border-border bg-card/70 px-4 py-3 text-xs text-muted-foreground shadow-sm transition-colors hover:border-primary/35 hover:text-foreground'
          >
            <span className='inline-flex items-center gap-2'>
              <Plug className='h-3.5 w-3.5' />
              想接进 WorkBuddy、ZCode、Codex、Claude Code、Cherry Studio、Cursor、Dify 等工具？
            </span>
            <span className='font-semibold text-foreground'>查看 80+ 客户端与工具接入 →</span>
          </Link>

          <section className='x6-stats' aria-label='账户概览'>
            <div className='x6-stat'>
              <span>账户余额</span>
              <b>{formatQuota(user?.quota || 0)}</b>
              <small><Link to='/wallet' className='x6-inline-link'>去钱包充值</Link></small>
            </div>
            <div className='x6-stat'>
              <span>累计消耗</span>
              <b>{formatQuota(user?.used_quota || 0)}</b>
              <small>账号历史总用量</small>
            </div>
            <div className='x6-stat'>
              <span>启用中的密钥</span>
              <b>{keysQuery.isLoading ? '—' : activeKeyCount}</b>
              <small>共 {keys.length} 个 · <Link to='/developer/keys' className='x6-inline-link'>管理</Link></small>
            </div>
            <div className='x6-stat'>
              <span>密钥累计消耗</span>
              <b>{formatQuota(usedQuota)}</b>
              <small>模型调用累计请求 {user?.request_count?.toLocaleString('zh-CN') || 0} 次</small>
            </div>
          </section>

          <section className='x6-card x6-quickstart'>
            <div className='x6-card-head'>
              <div>
                <h2>快速开始</h2>
                <p>示例里用占位密钥演示。去「API 密钥」页复制真实密钥，或在该页每行的「接入配置」里直接复制含完整密钥的代码。</p>
              </div>
              <div className='x6-quickstart-tools'>
                <div className='x6-code-tabs' role='tablist' aria-label='代码示例语言'>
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
                <Button type='button' variant='outline' size='sm' onClick={() => void copySnippet()}>
                  {copied === codeTab ? <Check className='h-3.5 w-3.5' /> : <Copy className='h-3.5 w-3.5' />}
                  {copied === codeTab ? '已复制' : '复制示例代码'}
                </Button>
              </div>
            </div>
            <pre className='x6-code-block'><code>{snippetText}</code></pre>
            <div className='x6-steps'>
              <div><b>1</b><span>去 API 密钥页新建或复制密钥</span></div>
              <div><b>2</b><span>从模型清单选一个模型名</span></div>
              <div><b>3</b><span>Base URL 只填到 /v1，不需要自己拼路径</span></div>
            </div>
          </section>

          <section className='x6-card x6-link-section'>
            <div className='x6-card-head'>
              <div>
                <h2>常用入口</h2>
                <p>管理密钥、查看日志、测试请求与查阅模型。</p>
              </div>
              <Link to='/developer/keys' className='x6-inline-link'>管理全部密钥 <ArrowUpRight className='inline h-3.5 w-3.5' /></Link>
            </div>
            <div className='x6-link-list'>
              {ENTRIES.map((item) => {
                const Icon = item.icon
                return (
                  <a key={item.to} href={item.to} className='x6-link-row'>
                    <span className='x6-ico'><Icon className='h-[17px] w-[17px]' /></span>
                    <span className='x6-link-copy'>
                      <b>{item.title}</b>
                      <small>{item.desc}</small>
                    </span>
                    <ChevronRight className='x6-chevron h-4 w-4' />
                  </a>
                )
              })}
            </div>
          </section>

          <div className='x6-foot-links'>
            {EXTRA_LINKS.map((item) => {
              const Icon = item.icon
              return (
                <Link key={item.to} to={item.to} className='x6-foot-link'>
                  <Icon className='h-4 w-4' />
                  <span><b>{item.title}</b><small>{item.desc}</small></span>
                  <ChevronRight className='h-3.5 w-3.5' />
                </Link>
              )
            })}
          </div>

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
      <SectionPageLayout.Title>API 接入</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <AccessCenterBody />
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
