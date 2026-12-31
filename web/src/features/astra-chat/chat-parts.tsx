import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { Check, ChevronDown, Copy, GitBranch, KeyRound, Layers, Paperclip, RefreshCw, RotateCcw, Search, Sparkles, Wallet, X } from 'lucide-react'
import { cn } from '@/lib/utils'
import { RouterLink } from '@/components/router-link'
import { groupLabel } from '@/features/pricing/lib/group-meta'
import { copyToClipboard } from '@/lib/copy-to-clipboard'
import { Markdown } from '@/components/ui/markdown'
import { ReasoningBlock } from './reasoning-block'
import { AgentTurnCard } from './agent-inline'
import type { AgentAccessMode } from './chat-utils'
import type { Conversation, Reply, TierKey, Turn } from './types'
import { pickCompareDefaults, TIER_META, TIER_ORDER, type TierData, type TierModel } from './tiers'
import { fmtCost, fmtDuration, fmtInt, fmtTps, getReplyMetrics } from './chat-utils'

export function ModelQuickPicker({
  tierData,
  conv,
  isLoggedIn,
  current,
  onSelect,
}: {
  tierData: TierData
  conv: Conversation
  isLoggedIn: boolean
  current: TierModel | null | undefined
  onSelect: (modelName?: string) => void
}) {
  const [open, setOpen] = useState(false)
  const [q, setQ] = useState('')
  const [filter, setFilter] = useState<'all' | 'free' | 'paid'>('all')

  const items = useMemo(() => {
    const kw = q.trim().toLowerCase()
    const list = tierData.all.filter((m) => {
      if (!isLoggedIn && !m.free) return false
      if (filter === 'free' && !m.free) return false
      if (filter === 'paid' && m.free) return false
      return !kw || m.model.toLowerCase().includes(kw)
    })
    const order: Record<TierKey, number> = { saving: 0, balanced: 1, strong: 2 }
    return list.sort((a, b) => {
      const aTier = a.tier === conv.tier ? 0 : 1
      const bTier = b.tier === conv.tier ? 0 : 1
      if (aTier !== bTier) return aTier - bTier
      const at = a.tps ?? -1
      const bt = b.tps ?? -1
      if (bt !== at) return bt - at
      return order[a.tier] - order[b.tier] || a.model.localeCompare(b.model)
    })
  }, [tierData, isLoggedIn, q, conv.tier, filter])

  const shortModel = current?.model || ''
  return (
    <div className='relative shrink-0'>
      <button
        type='button'
        onClick={() => setOpen(true)}
        title={current?.model ? `当前模型：${current.model} · 点击切换` : '选择模型'}
        className='astra-v-model-trigger'
      >
        <span className='astra-v-model-trigger-name'>{shortModel || '自动选择'}</span>
        {current ? (
          <span className={cn('astra-v-free-tag', !current.free && 'paid')}>
            {current.free ? '免费' : `¥${current.inputCNY.toFixed(2)}`}
          </span>
        ) : null}
        <ChevronDown className='h-3 w-3 shrink-0 opacity-55' />
      </button>

      {open && (
        <>
          <div className='astra-v-pop-backdrop' onClick={() => setOpen(false)} />
          <div className='astra-v-model-pop'>
            <div className='astra-v-sheet-grip md:hidden' />
            <div className='astra-v-pop-head'>
              <b>选择模型</b>
              <button type='button' aria-label='关闭' onClick={() => setOpen(false)} className='astra-v-icon-btn'>
                <X className='h-4 w-4' />
              </button>
            </div>
            <div className='astra-v-pop-search'>
              <Search className='h-[15px] w-[15px]' />
              <input
                value={q}
                onChange={(e) => setQ(e.target.value)}
                placeholder='搜索模型'
                autoFocus
              />
            </div>
            <div className='astra-v-pop-tabs'>
              {([
                ['all', '全部'],
                ['free', '免费'],
                ['paid', '付费'],
              ] as const).map(([key, label]) => (
                <button
                  key={key}
                  type='button'
                  onClick={() => setFilter(key)}
                  className={cn('astra-v-pop-tab', filter === key && 'on')}
                >
                  {label}
                </button>
              ))}
            </div>
            <div className='astra-v-pop-list astra-scrollbar-none'>
              <button
                type='button'
                onClick={() => {
                  onSelect(undefined)
                  setOpen(false)
                }}
                className={cn('astra-v-mrow', !conv.preferredModel && 'sel')}
              >
                <span className='astra-v-mletter'><Sparkles className='h-4 w-4' /></span>
                <span className='astra-v-mtxt'>
                  <span className='astra-v-mname'>自动选择</span>
                  <span className='astra-v-mmeta'>按问题自动匹配模型</span>
                </span>
                {!conv.preferredModel && <Check className='astra-v-check' />}
              </button>
              {items.map((m) => {
                const selected = conv.preferredModel === m.model
                return (
                  <button
                    key={m.model}
                    type='button'
                    onClick={() => {
                      onSelect(m.model)
                      setOpen(false)
                    }}
                    className={cn('astra-v-mrow', selected && 'sel')}
                  >
                    <span className='astra-v-mletter'>{m.model.slice(0, 1).toUpperCase()}</span>
                    <span className='astra-v-mtxt'>
                      <span className='astra-v-mname' title={m.model}>{m.model}</span>
                      <span className='astra-v-mmeta'>
                        {m.free ? <span className='astra-v-free-tag'>免费</span> : null}
                        {m.tps ? <span>{Math.round(m.tps)} tok/s</span> : null}
                        {m.tps && m.cachePct != null ? <span className='astra-v-dot' /> : null}
                        {m.cachePct != null ? <span>缓存 {m.cachePct}%</span> : null}
                      </span>
                    </span>
                    <span className='astra-v-mright'>
                      {m.free ? (
                        <b className='free'>免费</b>
                      ) : (
                        <>
                          <b>¥{m.inputCNY.toFixed(2)}</b>
                          <small>/ 1M 输入</small>
                        </>
                      )}
                    </span>
                    {selected && <Check className='astra-v-check' />}
                  </button>
                )
              })}
              {items.length === 0 && (
                <div className='px-3 py-8 text-center text-[11px] opacity-55'>
                  {!isLoggedIn && filter === 'paid'
                    ? '登录后可选择付费模型'
                    : q.trim()
                      ? '没有匹配的模型'
                      : '暂无可用模型'}
                </div>
              )}
            </div>
          </div>
        </>
      )}
    </div>
  )
}

export function ToggleChip({
  active,
  onClick,
  icon,
  label,
  shortLabel,
  disabled,
  className,
  haspopup,
  expanded,
}: {
  active: boolean
  onClick: () => void
  icon?: ReactNode
  label: string
  shortLabel?: string
  disabled?: boolean
  className?: string
  haspopup?: boolean
  expanded?: boolean
}) {
  return (
    <button
      type='button'
      onClick={onClick}
      disabled={disabled}
      title={label}
      aria-label={label}
      aria-pressed={haspopup ? undefined : active}
      aria-haspopup={haspopup ? 'dialog' : undefined}
      aria-expanded={haspopup ? Boolean(expanded) : undefined}
      className={cn('astra-v-chip', active && 'on', className, disabled && 'opacity-40')}
    >
      {icon}
      <span>{shortLabel || label}</span>
    </button>
  )
}

export function ModelAccessSwitch({
  mode,
  onChange,
}: {
  mode: AgentAccessMode
  onChange: (mode: AgentAccessMode) => void
}) {
  return (
    <div className='inline-flex shrink-0 items-center rounded-xl border border-border/80 bg-muted/35 p-0.5' role='group' aria-label='模型调用方式'>
      <button
        type='button'
        onClick={() => onChange('site')}
        className={cn(
          'inline-flex items-center gap-1 rounded-[10px] px-2.5 py-1 text-[11.5px] font-medium transition-colors',
          mode === 'site' ? 'bg-background text-foreground shadow-sm' : 'text-muted-foreground hover:text-foreground'
        )}
        title='使用站内余额调用本站模型'
      >
        <Wallet className='h-3.5 w-3.5' />站内余额
      </button>
      <button
        type='button'
        onClick={() => onChange('provider')}
        className={cn(
          'inline-flex items-center gap-1 rounded-[10px] px-2.5 py-1 text-[11.5px] font-medium transition-colors',
          mode === 'provider' ? 'bg-background text-foreground shadow-sm' : 'text-muted-foreground hover:text-foreground'
        )}
        title='使用自己配置的中转地址与 API Key'
      >
        <KeyRound className='h-3.5 w-3.5' />自带密钥
      </button>
    </div>
  )
}

export function ModelPicker({
  models,
  current,
  onPick,
  onOpen,
  footerLabel,
}: {
  models: string[]
  current: string
  onPick: (name: string) => void
  onOpen: () => void
  footerLabel?: string
}) {
  const [open, setOpen] = useState(false)
  const [q, setQ] = useState('')
  const filtered = q.trim() ? models.filter((m) => m.toLowerCase().includes(q.trim().toLowerCase())) : models
  useEffect(() => {
    if (!open) setQ('')
  }, [open])
  return (
    <div className='relative shrink-0'>
      <button
        type='button'
        onClick={() => setOpen((v) => !v)}
        className='astra-v-model-trigger inline-flex max-w-[190px] items-center gap-1.5 rounded-xl border border-border/80 bg-background px-2.5 py-1.5 text-[12px] font-medium text-foreground transition-colors hover:bg-muted/60 sm:max-w-[240px]'
        title={current}
      >
        <span className='astra-v-model-trigger-name truncate'>{current || '选择模型'}</span>
        <ChevronDown className='h-3.5 w-3.5 shrink-0 opacity-55' />
      </button>
      {open && (
        <>
          <div className='astra-v-model-backdrop fixed inset-0 z-30' onClick={() => setOpen(false)} />
          <div className='astra-v-model-pop absolute bottom-full left-0 z-40 mb-2 w-[min(88vw,320px)] overflow-hidden rounded-2xl border border-border bg-card shadow-2xl'>
            <div className='flex items-center justify-between gap-2 border-b border-border/70 px-3 py-2'>
              <span className='text-[11.5px] font-semibold text-foreground'>选择模型</span>
              <span className='text-[10.5px] text-muted-foreground'>{models.length} 个可用</span>
            </div>
            {models.length > 8 && (
              <div className='border-b border-border/60 px-2.5 py-2'>
                <input
                  value={q}
                  onChange={(e) => setQ(e.target.value)}
                  placeholder='搜索模型'
                  className='w-full rounded-lg border border-border bg-background px-2.5 py-1.5 text-[12px] text-foreground outline-none focus:border-foreground/50'
                />
              </div>
            )}
            <div className='max-h-[260px] overflow-y-auto p-1.5'>
              {filtered.map((name) => (
                <button
                  key={name}
                  type='button'
                  onClick={() => {
                    onPick(name)
                    setOpen(false)
                  }}
                  className={cn(
                    'flex w-full items-center gap-2 rounded-xl px-2.5 py-2 text-left text-[12px] transition-colors',
                    name === current ? 'bg-muted/70 font-medium text-foreground' : 'text-foreground hover:bg-muted/50'
                  )}
                >
                  <span className='min-w-0 flex-1 break-all'>{name}</span>
                  {name === current && <Check className='h-3.5 w-3.5 shrink-0' />}
                </button>
              ))}
              {filtered.length === 0 && <div className='px-2 py-4 text-center text-[12px] text-muted-foreground'>没有匹配的模型</div>}
            </div>
            <div className='border-t border-border/70 p-1.5'>
              <button
                type='button'
                onClick={() => {
                  setOpen(false)
                  onOpen()
                }}
                className='flex w-full items-center gap-2 rounded-xl px-2.5 py-2 text-left text-[12px] text-muted-foreground hover:bg-muted/50 hover:text-foreground'
              >
                {footerLabel?.includes('管理') ? <KeyRound className='h-3.5 w-3.5' /> : <Layers className='h-3.5 w-3.5' />}{footerLabel || '管理模型接入'}
              </button>
            </div>
          </div>
        </>
      )}
    </div>
  )
}

export function TierBar({
  tierData,
  conv,
  isLoggedIn,
  onTierChange,
  onExitCompare,
  onOpenCompare,
}: {
  tierData: TierData
  conv: Conversation
  isLoggedIn: boolean
  onTierChange: (k: TierKey) => void
  onExitCompare: () => void
  onOpenCompare: () => void
}) {
  return (
    <div className='astra-v-tierbar-inner'>
      <div className='astra-v-tier-seg'>
        {TIER_ORDER.map((k) => {
          const disabled = !isLoggedIn && !tierData.buckets[k].some((m) => m.free)
          return (
            <button
              key={k}
              type='button'
              disabled={disabled}
              title={disabled ? '这个档位没有游客可用的免费线路，登录后解锁' : TIER_META[k].hint}
              onClick={() => onTierChange(k)}
              className={cn('astra-v-tier-btn', conv.mode === 'single' && conv.tier === k && 'on', disabled && 'opacity-40')}
            >
              {TIER_META[k].label}
            </button>
          )
        })}
      </div>
      <button
        type='button'
        onClick={() => (conv.mode === 'compare' ? onExitCompare() : onOpenCompare())}
        className={cn('astra-v-compare-btn', conv.mode === 'compare' && 'on')}
      >
        <Layers className='h-3 w-3' />
        {conv.mode === 'compare' ? `正在对比 ${conv.compareModels.length} 个模型` : '多模型对比'}
      </button>
    </div>
  )
}

export function ComparePicker({
  tierData,
  initial,
  isLoggedIn,
  onCancel,
  onConfirm,
}: {
  tierData: TierData
  initial: string[]
  isLoggedIn: boolean
  onCancel: () => void
  onConfirm: (models: string[]) => void
}) {
  const [selected, setSelected] = useState<string[]>(initial)
  const [q, setQ] = useState('')

  const toggle = (name: string) => {
    setSelected((prev) =>
      prev.includes(name) ? prev.filter((x) => x !== name) : prev.length >= 4 ? prev : [...prev, name]
    )
  }

  const groups: Array<{ label: string; models: TierModel[] }> = TIER_ORDER.map((k) => ({
    label: TIER_META[k].label,
    models: tierData.buckets[k].filter((m) => isLoggedIn || m.free),
  }))
  const kw = q.trim().toLowerCase()

  return (
    <div className='fixed inset-0 z-50 flex items-center justify-center bg-black/30 p-4' onClick={onCancel}>
      <div
        className='flex max-h-[82vh] w-full max-w-2xl flex-col overflow-hidden rounded-2xl bg-card shadow-2xl'
        onClick={(e) => e.stopPropagation()}
      >
        <div className='flex items-center justify-between border-b border-border px-4 py-3'>
          <div>
            <div className='text-sm font-medium text-foreground'>选择要对比的模型</div>
            <div className='text-xs text-muted-foreground'>
              最多 4 个，已选 {selected.length}/4{!isLoggedIn ? '；未登录只能用免费模型' : ''}
            </div>
          </div>
          <button type='button' onClick={onCancel} className='rounded-lg p-1 text-muted-foreground/70 hover:bg-accent'>
            <X className='h-4 w-4' />
          </button>
        </div>
        <div className='border-b border-border px-4 py-2'>
          <div className='flex items-center gap-2 rounded-lg bg-muted px-2.5 py-1.5'>
            <Search className='h-3.5 w-3.5 text-muted-foreground/70' />
            <input
              value={q}
              onChange={(e) => setQ(e.target.value)}
              placeholder='搜索模型名'
              className='w-full bg-transparent text-sm outline-none'
            />
          </div>
        </div>
        <div className='flex-1 overflow-y-auto px-4 py-2'>
          {groups.map((g) => {
            const list = kw ? g.models.filter((m) => m.model.toLowerCase().includes(kw)) : g.models
            if (!list.length) return null
            return (
              <div key={g.label} className='mb-3'>
                <div className='mb-1 text-xs font-medium text-muted-foreground/70'>{g.label}</div>
                <div className='grid gap-1 sm:grid-cols-2'>
                  {list.map((m) => {
                    const on = selected.includes(m.model)
                    return (
                      <button
                        key={m.model}
                        type='button'
                        onClick={() => toggle(m.model)}
                        className={cn(
                          'flex items-center gap-2 rounded-lg border px-2.5 py-1.5 text-left text-xs',
                          on ? 'border-primary bg-muted/40' : 'border-border hover:border-primary/40'
                        )}
                      >
                        <span
                          className={cn(
                            'flex h-4 w-4 shrink-0 items-center justify-center rounded border',
                            on ? 'border-primary bg-primary text-primary-foreground' : 'border-border'
                          )}
                        >
                          {on ? <Check className='h-3 w-3' /> : null}
                        </span>
                        <span className='min-w-0 flex-1 truncate font-mono text-[11px] text-foreground'>
                          {m.model}
                        </span>
                        <span className='shrink-0 text-[10px] text-muted-foreground/70'>
                          {m.free ? '免费' : m.pct != null ? `${m.pct.toFixed(1)}%` : ''}
                        </span>
                      </button>
                    )
                  })}
                </div>
              </div>
            )
          })}
        </div>
        <div className='flex items-center justify-between border-t border-border px-4 py-3'>
          <button
            type='button'
            className='text-xs text-muted-foreground hover:text-foreground'
            onClick={() => setSelected(pickCompareDefaults(tierData, !isLoggedIn))}
          >
            恢复默认
          </button>
          <div className='flex gap-2'>
            <button
              type='button'
              onClick={onCancel}
              className='rounded-lg border border-border px-3 py-1.5 text-sm text-muted-foreground hover:bg-muted/60'
            >
              取消
            </button>
            <button
              type='button'
              disabled={selected.length < 2}
              onClick={() => onConfirm(selected)}
              className='rounded-lg bg-primary px-3 py-1.5 text-sm text-primary-foreground disabled:opacity-30'
            >
              开始对比
            </button>
          </div>
        </div>
      </div>
    </div>
  )
}

function ReplyMetaLine({ reply, info, hideModel = false }: { reply: Reply; info?: TierModel; hideModel?: boolean }) {
  const metrics = getReplyMetrics(reply)
  const hasUsage = metrics.promptTokens != null || metrics.completionTokens != null
  const cacheHit = (metrics.cachedTokens ?? 0) > 0

  return (
    <details className='astra-v-reply-details'>
      <summary className='astra-v-reply-meta' title='展开调用明细'>
        {!hideModel && <span className='astra-v-reply-model'>{reply.model}</span>}
        {metrics.firstTokenMs != null && (
          <span className='astra-v-reply-meta-item astra-v-meta-secondary'>
            <i>首字</i>
            {fmtDuration(metrics.firstTokenMs)}
          </span>
        )}
        {metrics.totalMs != null && (
          <span className='astra-v-reply-meta-item astra-v-meta-secondary'>
            <i>总耗时</i>
            {fmtDuration(metrics.totalMs)}
          </span>
        )}
        {metrics.tps != null && (
          <span className='astra-v-reply-meta-item astra-v-meta-secondary'>
            <i>速度</i>
            {fmtTps(metrics.tps)}
          </span>
        )}
        {hasUsage && (
          <span className='astra-v-reply-meta-item astra-v-meta-secondary'>
            <i>Tokens</i>
            {fmtInt(metrics.promptTokens ?? 0)} 入 / {fmtInt(metrics.completionTokens ?? 0)} 出
          </span>
        )}
        {info?.free ? (
          <span className='astra-v-reply-meta-item'>
            <i>费用</i>免费
          </span>
        ) : metrics.cost != null ? (
          <span className='astra-v-reply-meta-item'>
            <i>费用</i>约 {fmtCost(metrics.cost)}
          </span>
        ) : null}
        {metrics.cacheRate != null ? (
          <span className={cn('astra-v-reply-meta-item astra-v-meta-cache', metrics.cacheRate > 0 && 'on')}>
            <i>{cacheHit ? '命中缓存' : '缓存'}</i>
            {metrics.cacheRate}%
          </span>
        ) : info?.cachePct != null ? (
          <span
            className='astra-v-reply-meta-item astra-v-meta-cache ref'
            title='本条用量未返回缓存明细，展示模型/线路参考值'
          >
            <i>参考缓存</i>
            {info.cachePct}%
          </span>
        ) : (
          <span className='astra-v-reply-meta-item' title='上游没有返回本条请求的缓存明细'>
            <i>缓存</i>未上报
          </span>
        )}
        <ChevronDown className='astra-v-reply-chevron h-3 w-3' />
      </summary>
      <div className='astra-v-reply-meta-detail'>
        {reply.group && <span>线路分组：{groupLabel(reply.group)}</span>}
        {metrics.firstTokenMs != null && <span>首字延迟：{fmtDuration(metrics.firstTokenMs)}</span>}
        {metrics.totalMs != null && <span>总耗时：{fmtDuration(metrics.totalMs)}</span>}
        {hasUsage && (
          <span>
            输入 {fmtInt(metrics.promptTokens ?? 0)} tokens · 输出 {fmtInt(metrics.completionTokens ?? 0)} tokens
          </span>
        )}
        {metrics.cachedTokens != null ? (
          <span>
            命中缓存 {fmtInt(metrics.cachedTokens)} tokens
            {metrics.cacheRate != null ? `（${metrics.cacheRate}%）` : ''}
          </span>
        ) : info?.cachePct != null ? (
          <span>
            参考缓存：{info.cachePct}%{info.cacheSource === 'probe' ? '（探针）' : '（日志）'}，本条未返回明细
          </span>
        ) : (
          <span>缓存明细：上游未上报</span>
        )}
        {metrics.cachedTokens != null && info?.cachePct != null ? (
          <span>
            线路参考缓存：{info.cachePct}%{info.cacheSource === 'probe' ? '（探针）' : '（日志）'}
          </span>
        ) : null}
        {info && !info.free && info.pct != null && (
          <span>官方价占比：约 {info.pct.toFixed(1)}%（按最低价分组）</span>
        )}
        {info?.tps ? <span>模型参考速度：{Math.round(info.tps)} tok/s</span> : null}
        {reply.tier && <span>档位：{TIER_META[reply.tier].label}</span>}
      </div>
    </details>
  )
}

function StreamHint({ label, compact = false }: { label: string; compact?: boolean }) {
  return (
    <span className={cn('astra-v-stream-hint', compact && 'compact')} role='status'>
      <span className='astra-v-stream-dots' aria-hidden='true'>
        <i />
        <i />
        <i />
      </span>
      {label}
    </span>
  )
}

function ReplyContent({
  reply,
  info,
  conv,
  onRetry,
  onRetryFree,
  onRegenerate,
  compact,
}: {
  reply: Reply
  info?: TierModel
  conv: Conversation
  onRetry: (replyId: string) => void
  onRetryFree?: (replyId: string) => void
  onRegenerate?: (replyId: string) => void
  compact?: boolean
}) {
  const [copied, setCopied] = useState(false)
  const isErr = reply.status === 'error'
  const isStopped = reply.status === 'stopped'
  const needFree =
    isErr && /余额|额度|quota|insufficient/i.test(`${reply.error || ''} ${reply.errorCode || ''}`)
  const showReasoning = conv.deepThink && reply.reasoning

  return (
    <div>
      {showReasoning && reply.reasoning ? (
        <ReasoningBlock text={reply.reasoning} streaming={reply.status === 'streaming'} />
      ) : null}
      {isErr ? (
        <div className='astra-v-error-card rounded-xl border border-red-200 bg-red-50 px-3 py-2 text-sm text-red-700'>
          <div className='whitespace-pre-wrap break-words'>{reply.error || '请求失败'}</div>
          <div className='mt-2 flex flex-wrap gap-2'>
            <button
              type='button'
              onClick={() => onRetry(reply.id)}
              className='rounded-lg border border-red-300 bg-card px-2.5 py-1 text-xs text-red-700 hover:bg-red-100'
            >
              重试
            </button>
            {needFree && (
              <RouterLink href='/wallet' className='rounded-lg bg-red-600 px-2.5 py-1 text-xs text-primary-foreground hover:bg-red-700'>
                去充值
              </RouterLink>
            )}
            {needFree && onRetryFree && (
              <button
                type='button'
                onClick={() => onRetryFree(reply.id)}
                className='rounded-lg border border-red-300 bg-card px-2.5 py-1 text-xs text-red-700 hover:bg-red-100'
              >
                换免费模型继续
              </button>
            )}
          </div>
        </div>
      ) : (
        <div className={cn(compact ? 'text-[13.5px] leading-relaxed' : 'text-[15px] leading-relaxed')}>
          {reply.content ? (
            <Markdown breaks className='max-w-none'>
              {reply.content}
            </Markdown>
          ) : reply.status === 'streaming' ? (
            <StreamHint label={reply.reasoning ? '思考中…' : '正在生成…'} />
          ) : isStopped ? (
            <span className='text-muted-foreground/70'>已停止生成</span>
          ) : (
            <span className='text-muted-foreground/70'>（没有内容）</span>
          )}
          {reply.status === 'streaming' && reply.content ? <span className='astra-v-caret' aria-hidden='true' /> : null}
        </div>
      )}
      {reply.status !== 'streaming' && (
        <div className='mt-2 flex items-start gap-2'>
          <div className='min-w-0 flex-1'>
            <ReplyMetaLine reply={reply} info={info} hideModel={compact} />
          </div>
          {!isErr && reply.content ? (
            <div className='flex shrink-0 items-center gap-0.5'>
              {onRegenerate && (reply.status === 'done' || reply.status === 'stopped') && (
                <button
                  type='button'
                  title='重新生成'
                  aria-label='重新生成'
                  onClick={() => onRegenerate(reply.id)}
                  className='rounded-lg p-1.5 text-muted-foreground/70 transition-colors hover:bg-accent hover:text-foreground'
                >
                  <RefreshCw className='h-3.5 w-3.5' />
                </button>
              )}
              <button
                type='button'
                title={copied ? '已复制' : '复制回答'}
                aria-label={copied ? '已复制' : '复制回答'}
                onClick={() => {
                  void copyToClipboard(reply.content).then((ok) => {
                    if (!ok) return
                    setCopied(true)
                    window.setTimeout(() => setCopied(false), 1600)
                  })
                }}
                className={cn(
                  'inline-flex items-center gap-1 rounded-lg p-1.5 transition-colors hover:bg-accent',
                  copied ? 'text-emerald-600 dark:text-emerald-400' : 'text-muted-foreground/70 hover:text-foreground'
                )}
              >
                {copied ? <Check className='h-3.5 w-3.5' /> : <Copy className='h-3.5 w-3.5' />}
                {copied ? <span className='text-[10px] font-medium'>已复制</span> : null}
              </button>
            </div>
          ) : null}
        </div>
      )}
    </div>
  )
}

export function TurnView({
  turn,
  conv,
  tierData,
  isLast,
  busy,
  onRetry,
  onRetryFree,
  onRegenerate,
  onDownloadAgent,
  onAgentResult,
  onToast,
  onForkTurn,
  onRewindTurn,
}: {
  turn: Turn
  conv: Conversation
  tierData: TierData | null
  isLast?: boolean
  busy?: boolean
  onRetry: (turnId: string, replyId: string) => void
  onRetryFree?: (turnId: string, replyId: string) => void
  onRegenerate?: (turnId: string, replyId: string) => void
  onDownloadAgent?: (taskId: number, name: string) => void
  onAgentResult?: (taskId: number, result: string, error: string) => void
  onToast?: (msg: string) => void
  onForkTurn?: (turnId: string) => void
  onRewindTurn?: (turnId: string) => void
}) {
  const [col, setCol] = useState(0)
  const isCompare = conv.mode === 'compare' && turn.replies.length > 1
  const n = turn.replies.length

  let fasterId: string | null = null
  let cheaperId: string | null = null
  if (isCompare) {
    const done = turn.replies.filter((r) => r.status === 'done')
    const timed = done
      .map((r) => {
        const m = getReplyMetrics(r)
        return { id: r.id, value: m.firstTokenMs ?? m.totalMs }
      })
      .filter((x): x is { id: string; value: number } => x.value != null && Number.isFinite(x.value))
    if (timed.length >= 2) {
      const min = Math.min(...timed.map((x) => x.value))
      const max = Math.max(...timed.map((x) => x.value))
      if (max - min >= 30) fasterId = timed.find((x) => x.value === min)?.id ?? null
    }
    const withCost = done.filter((r) => r.costCNY != null)
    if (withCost.length >= 2) {
      const min = Math.min(...withCost.map((r) => r.costCNY as number))
      const max = Math.max(...withCost.map((r) => r.costCNY as number))
      if (max - min > 1e-9) cheaperId = withCost.find((r) => r.costCNY === min)?.id ?? null
    }
  }

  return (
    <div className='mb-6'>
      <div className='flex flex-col items-end gap-1.5'>
        {turn.attachments.length > 0 && (
          <div className='flex flex-wrap justify-end gap-1.5'>
            {turn.attachments.map((a) =>
              a.kind === 'image' && a.dataUrl ? (
                <img
                  key={a.id}
                  src={a.dataUrl}
                  alt={a.name}
                  className='h-16 w-16 rounded-lg border border-border object-cover'
                />
              ) : (
                <span
                  key={a.id}
                  className='inline-flex items-center gap-1 rounded-lg bg-muted px-2 py-1 text-[11px] text-muted-foreground'
                >
                  <Paperclip className='h-3 w-3' />
                  {a.name}
                </span>
              )
            )}
          </div>
        )}
        {turn.userText && (
          <div className='max-w-[88%] whitespace-pre-wrap break-words rounded-[20px] rounded-br-md bg-[#f4f5f7] px-4 py-2.5 text-[14.5px] leading-relaxed text-[#101828] dark:bg-white/10 dark:text-white'>
            {turn.userText}
          </div>
        )}
      </div>

      {(onForkTurn || onRewindTurn) && turn.userText && (
        <div className='astra-v-turn-actions'>
          {onForkTurn && (
            <button type='button' disabled={busy} title='从这一轮创建分支对话' onClick={() => onForkTurn(turn.id)}>
              <GitBranch className='h-3 w-3' />
              分支
            </button>
          )}
          {onRewindTurn && !isLast && (
            <button
              type='button'
              disabled={busy}
              title='回退到这一轮，删除其后的对话'
              onClick={() => onRewindTurn(turn.id)}
            >
              <RotateCcw className='h-3 w-3' />
              回退到此处
            </button>
          )}
        </div>
      )}

      {turn.agentTaskId ? (
        <div className='mt-3'>
          <AgentTurnCard
            taskId={turn.agentTaskId}
            fallbackModel={turn.agentModel}
            onDownload={onDownloadAgent || (() => {})}
            onResult={onAgentResult}
            onToast={onToast || (() => {})}
          />
        </div>
      ) : isCompare ? (
        <div className='mt-4'>
          <div className='mb-2 flex gap-1 overflow-x-auto md:hidden'>
            {turn.replies.map((r, i) => (
              <button
                key={r.id}
                type='button'
                onClick={() => setCol(i)}
                className={cn(
                  'max-w-[160px] shrink-0 truncate rounded-full border px-2.5 py-1 font-mono text-[11px]',
                  i === col ? 'border-primary bg-primary text-primary-foreground' : 'border-border bg-card text-muted-foreground'
                )}
              >
                {r.model}
              </button>
            ))}
          </div>
          <div
            className={cn(
              'grid grid-cols-1 gap-3',
              n === 2 ? 'md:grid-cols-2' : n === 3 ? 'md:grid-cols-3' : 'md:grid-cols-4'
            )}
          >
            {turn.replies.map((r, i) => {
              const metrics = getReplyMetrics(r)
              const badges: string[] = []
              if (fasterId === r.id) badges.push('首字更快')
              if (cheaperId === r.id) badges.push('更省')
              if (metrics.cacheRate != null && metrics.cacheRate > 0) badges.push(`命中缓存 ${metrics.cacheRate}%`)
              else if (metrics.cacheRate == null) {
                const refPct = tierData?.byName[r.model]?.cachePct
                if (refPct != null && refPct > 0) badges.push(`参考缓存 ${refPct}%`)
              }
              return (
                <div
                  key={r.id}
                  className={cn(
                    'min-w-0 rounded-2xl border border-border bg-card p-3',
                    i === col ? 'block' : 'hidden md:block'
                  )}
                >
                  <div className='mb-2 flex items-start justify-between gap-2'>
                    <div className='min-w-0'>
                      <span className='block truncate font-mono text-[11px] text-muted-foreground'>{r.model}</span>
                      {badges.length > 0 && (
                        <div className='astra-v-compare-badges'>
                          {badges.map((b) => (
                            <span key={b} className={cn('astra-v-compare-badge', b.startsWith('命中缓存') && 'cache')}>
                              {b}
                            </span>
                          ))}
                        </div>
                      )}
                    </div>
                    {r.status === 'streaming' && <StreamHint label='生成中…' compact />}
                  </div>
                  <ReplyContent
                    reply={r}
                    info={tierData?.byName[r.model]}
                    conv={conv}
                    compact
                    onRetry={(replyId) => onRetry(turn.id, replyId)}
                    onRetryFree={onRetryFree ? (replyId) => onRetryFree(turn.id, replyId) : undefined}
                    onRegenerate={onRegenerate ? (replyId) => onRegenerate(turn.id, replyId) : undefined}
                  />
                </div>
              )
            })}
          </div>
        </div>
      ) : (
        <div className='mt-3'>
          {turn.replies.map((r) => (
            <ReplyContent
              key={r.id}
              reply={r}
              info={tierData?.byName[r.model]}
              conv={conv}
              onRetry={(replyId) => onRetry(turn.id, replyId)}
              onRetryFree={onRetryFree ? (replyId) => onRetryFree(turn.id, replyId) : undefined}
              onRegenerate={onRegenerate ? (replyId) => onRegenerate(turn.id, replyId) : undefined}
            />
          ))}
        </div>
      )}
    </div>
  )
}
