import { useQuery } from '@tanstack/react-query'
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
  Plus,
  RefreshCw,
  Terminal,
  Trophy,
} from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { toast } from 'sonner'

import { SectionPageLayout } from '@/components/layout'
import { Button } from '@/components/ui/button'
import { getApiKeys } from '@/features/keys/api'
import { API_KEY_STATUS } from '@/features/keys/constants'
import {
  API_BASE_URL,
  buildAccessText,
  buildCurl,
  buildJs,
  buildPython,
  copyText,
  resolveKey,
} from '@/features/keys/key-tools'
import { ManualCopyDialog } from '@/features/keys/manual-copy-dialog'
import { AccessTokensCard } from '@/features/security/components/access-tokens-card'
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
  { title: '速度榜', desc: '在模型广场里看真实输出速度排行，挑更快的线路。', to: '/models?board=speed', icon: Trophy },
]

const EXTRA_LINKS = [
  { title: '新手指南', desc: '6 步图文教程：从首页聊天到创建密钥、调试、充值', to: '/guide', icon: Terminal },
  { title: '帮助中心', desc: '卡密、余额、发票与售后问题，附界面截图', to: '/help', icon: RefreshCw },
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
  const [selectedKeyId, setSelectedKeyId] = useState('')
  const [model, setModel] = useState('')
  const [codeTab, setCodeTab] = useState<CodeTab>('curl')
  const [manualOpen, setManualOpen] = useState(false)
  const [manualValue, setManualValue] = useState('')
  const [busyKind, setBusyKind] = useState<CopyKind | null>(null)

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

  useEffect(() => {
    const preferred =
      enabledKeys.find((k) => (k.group || '').startsWith('universal-') && !k.model_limits_enabled) ||
      enabledKeys[0] ||
      keys[0]
    if (!preferred) return
    setSelectedKeyId((current) => {
      if (current && keys.some((k) => String(k.id) === current)) return current
      return String(preferred.id)
    })
  }, [keys, enabledKeys])

  useEffect(() => {
    if (model) return
    const list = tierQuery.data?.all || []
    const first = list.find((m) => !m.free) || list[0]
    if (first?.model) setModel(first.model)
  }, [tierQuery.data, model])

  const selectedKey = keys.find((k) => String(k.id) === selectedKeyId) || enabledKeys[0] || keys[0]

  const flash = (kind: CopyKind) => {
    setCopied(kind)
    window.setTimeout(() => setCopied((cur) => (cur === kind ? null : cur)), 1800)
  }

  const showManual = (value: string) => {
    setManualValue(value)
    setManualOpen(true)
  }

  const copyPlain = async (kind: CopyKind, value: string, successText: string) => {
    if (await copyText(value)) {
      flash(kind)
      toast.success(successText)
    } else {
      showManual(value)
    }
  }

  const copyWithKey = async (kind: CopyKind, build: (key: string) => string, successText: string) => {
    if (!selectedKey) {
      toast.error('还没有可用的 API 密钥，请先创建一个')
      return
    }
    if (busyKind) return
    setBusyKind(kind)
    try {
      const resolved = await resolveKey(selectedKey.id)
      if (!resolved.ok) {
        toast.error(resolved.error)
        return
      }
      const value = build(resolved.key)
      if (await copyText(value)) {
        flash(kind)
        toast.success(successText)
      } else {
        showManual(value)
      }
    } finally {
      setBusyKind(null)
    }
  }

  const selectedMask = selectedKey ? `sk-${selectedKey.key}` : ''
  const displayKey = selectedMask
  const snippetKey = 'sk-••••••••（复制时自动填入当前密钥）'
  const exampleModel = model || '从模型广场复制的完整模型名'
  const modelOptions = useMemo(
    () =>
      (tierQuery.data?.all || [])
        .slice()
        .sort((a, b) => a.model.localeCompare(b.model)),
    [tierQuery.data]
  )
  const snippetText =
    codeTab === 'curl'
      ? buildCurl(exampleModel, snippetKey)
      : codeTab === 'python'
        ? buildPython(exampleModel, snippetKey)
        : buildJs(exampleModel, snippetKey)
  const codeSuccessText =
    codeTab === 'curl'
      ? '已复制 cURL（含完整密钥）'
      : codeTab === 'python'
        ? '已复制 Python（含完整密钥）'
        : '已复制 OpenAI JS（含完整密钥）'
  const defaultModel = useMemo(() => {
    const list = tierQuery.data?.all || []
    return (list.find((m) => !m.free) || list[0])?.model || ''
  }, [tierQuery.data])
  const activeKeyCount = enabledKeys.length
  const usedQuota = keys.reduce((sum, k) => sum + (k.used_quota || 0), 0)

  return (
    <div className={cn('x6-page', embedded && 'x6-embedded')}>
      <header className='x6-page-head'>
        <div className='x6-page-head-main'>
          <span className='x6-kicker'>OpenAI 兼容接口</span>
          <h1>接入中心</h1>
          <p>Base URL、全局密钥、模型清单、代码示例和余额用量都在这一页；聊天与脚本共用同一个账号。</p>
        </div>
        <div className='x6-page-head-actions'>
          <Button
            type='button'
            className='x6-primary-btn'
            disabled={!selectedKey || busyKind === 'config'}
            onClick={() =>
              void copyWithKey(
                'config',
                (key) => buildAccessText(exampleModel, key),
                '已复制接入信息（含完整密钥）'
              )
            }
          >
            {busyKind === 'config' ? <RefreshCw className='h-4 w-4 animate-spin' /> : <Copy className='h-4 w-4' />}
            复制密钥信息
          </Button>
          <Button type='button' variant='outline' className='x6-ghost-btn' render={<Link to='/developer/keys' />}>
            <Plus className='h-4 w-4' />
            新建密钥
          </Button>
        </div>
      </header>

          <section className='x6-flow' aria-label='接入流程'>
            {[
              { n: 1, label: '充钱进去', hint: '账户余额里有钱，调用才会扣费', done: (user?.quota || 0) > 0, to: '/wallet', cta: '去钱包充值' },
              { n: 2, label: '创建密钥', hint: '一把全局密钥就能调全部模型', done: keys.length > 0, to: '/developer/keys', cta: '管理密钥' },
              { n: 3, label: '挑一个模型', hint: '看去模型广场的价格、缓存与速度', done: Boolean(model) && model !== defaultModel, to: '/models', cta: '去模型广场' },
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

          <section className='x6-card x6-access-panel' aria-label='接入信息'>
            <div className='x6-access-grid'>
              <div className='x6-field'>
                <span className='x6-field-label'>BASE URL</span>
                <div className='x6-code-row'>
                  <code>{API_BASE_URL}</code>
                  <button type='button' className='x6-mini-btn' onClick={() => void copyPlain('base', API_BASE_URL, '已复制 Base URL')}>
                    {copied === 'base' ? <Check className='h-3.5 w-3.5' /> : <Copy className='h-3.5 w-3.5' />}
                    {copied === 'base' ? '已复制' : '复制'}
                  </button>
                </div>
              </div>

              <div className='x6-field'>
                <span className='x6-field-label'>API 密钥</span>
                <div className='x6-key-pick'>
                  {keys.length > 0 ? (
                    <select
                      aria-label='选择 API 密钥'
                      value={selectedKey ? String(selectedKey.id) : ''}
                      onChange={(e) => setSelectedKeyId(e.target.value)}
                    >
                      {keys.map((k) => (
                        <option key={k.id} value={k.id}>
                          {k.name} · {k.status === API_KEY_STATUS.ENABLED ? '启用中' : '已停用'}
                        </option>
                      ))}
                    </select>
                  ) : (
                    <Link to='/developer/keys' className='x6-inline-link'>还没有密钥，去创建一个 →</Link>
                  )}
                  {selectedKey && (
                    <>
                      <code className='x6-mask-key' title='复制时才会取回完整密钥'>
                        {displayKey}
                      </code>
                      <small className='x6-key-kind'>
                        {(selectedKey.group || '').startsWith('universal-') && !selectedKey.model_limits_enabled
                          ? '全局密钥 · 全模型通用'
                          : selectedKey.group || '自定义分组'}
                      </small>
                    </>
                  )}
                </div>
              </div>

              <div className='x6-field'>
                <span className='x6-field-label'>
                  示例模型{modelOptions.length > 0 ? ` · 共 ${modelOptions.length} 个` : ''}
                </span>
                <input
                  aria-label='示例模型'
                  list='access-model-options'
                  value={model}
                  onChange={(e) => setModel(e.target.value)}
                  placeholder='搜索或输入模型名'
                />
                <a href='/models?from=access' className='x6-field-hint'>不知道填哪个？去模型广场挑一个 →</a>
                <datalist id='access-model-options'>
                  {modelOptions.map((m) => (
                    <option key={m.model} value={m.model}>
                      {m.free ? '免费' : `约 ${m.pct != null ? m.pct.toFixed(1) + '% 官价' : '付费'}`}
                    </option>
                  ))}
                </datalist>
              </div>
            </div>

            <div className='x6-access-actions'>
              <Button
                type='button'
                variant='outline'
                size='sm'
                disabled={!selectedKey || busyKind === 'key'}
                onClick={() => void copyWithKey('key', (key) => key, '已复制完整密钥，请妥善保管')}
              >
                {busyKind === 'key' ? <RefreshCw className='h-3.5 w-3.5 animate-spin' /> : <KeyRound className='h-3.5 w-3.5' />}
                复制密钥
              </Button>
              <Button type='button' variant='outline' size='sm' render={<Link to='/developer/keys' />}>
                <KeyRound className='h-3.5 w-3.5' />
                管理密钥
              </Button>
              <Button type='button' variant='outline' size='sm' render={<Link to='/developer/playground' />}>
                <PlayCircle className='h-3.5 w-3.5' />
                去调试台
              </Button>
              <span className='x6-access-hint'>
                {selectedKey
                  ? '「复制密钥信息」包含 Base URL、完整 API Key 与示例模型；若浏览器拦截剪贴板，会弹出可手动复制的文本框。'
                  : '创建密钥后可一键复制完整接入配置。'}
              </span>
            </div>
          </section>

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
                <p>直接复制当前密钥可运行的示例。模型名可在上方修改，切换语言查看对应写法。</p>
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
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  disabled={!selectedKey || busyKind === codeTab}
                  onClick={() =>
                    void copyWithKey(
                      codeTab,
                      (key) =>
                        codeTab === 'curl'
                          ? buildCurl(model, key)
                          : codeTab === 'python'
                            ? buildPython(model, key)
                            : buildJs(model, key),
                      codeSuccessText
                    )
                  }
                >
                  {busyKind === codeTab ? (
                    <RefreshCw className='h-3.5 w-3.5 animate-spin' />
                  ) : copied === codeTab ? (
                    <Check className='h-3.5 w-3.5' />
                  ) : (
                    <Copy className='h-3.5 w-3.5' />
                  )}
                  复制代码
                </Button>
              </div>
            </div>
            <pre className='x6-code-block'><code>{snippetText}</code></pre>
            <div className='x6-steps'>
              <div><b>1</b><span>新建密钥并选分组</span></div>
              <div><b>2</b><span>从模型清单选一个模型名</span></div>
              <div><b>3</b><span>Base URL 只填到 /v1，不需要自己拼路径</span></div>
            </div>
          </section>

          <section className='x6-access-center-tokens' aria-label='全局访问令牌'>
            <div className='x6-card-head'>
              <div>
                <h2>全局访问令牌</h2>
                <p>用于脚本、CLI 或外部工具调用本站管理 API；权限按需勾选，和模型调用用的 API 密钥分开管理。</p>
              </div>
            </div>
            <div className='x6-access-tokens'>
              <AccessTokensCard />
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
      <SectionPageLayout.Title>接入中心</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <AccessCenterBody />
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
