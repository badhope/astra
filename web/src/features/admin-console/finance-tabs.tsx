import { useCallback, useEffect, useMemo, useState } from 'react'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { api } from '@/lib/api'

function unwrap(res: any) {
  const body = res?.data ?? res
  return body?.data ?? body
}
function errMsg(e: any): string {
  return (
    e?.response?.data?.message ||
    e?.response?.data?.message_key ||
    e?.message ||
    '请求失败'
  )
}
function fmtTime(sec?: number) {
  if (!sec) return '—'
  const d = new Date(sec * 1000)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}
function fmtMoney(v: any, digits = 2) {
  const n = Number(v)
  if (!Number.isFinite(n)) return '—'
  return `¥${n.toLocaleString('zh-CN', { minimumFractionDigits: digits, maximumFractionDigits: digits })}`
}
function fmtNative(cur: string, v: any) {
  const prefix = cur === 'CNY' ? '¥' : '$'
  const n = Number(v)
  return prefix + (Number.isFinite(n) ? n.toFixed(2) : '—')
}

function ToneBadge(props: { tone: 'green' | 'red' | 'amber' | 'gray' | 'blue'; children: any }) {
  const map: Record<string, string> = {
    green: 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400',
    red: 'bg-red-500/10 text-red-600 dark:text-red-400',
    amber: 'bg-amber-500/10 text-amber-600 dark:text-amber-400',
    blue: 'bg-sky-500/10 text-sky-600 dark:text-sky-400',
    gray: 'bg-muted text-muted-foreground',
  }
  return (
    <span className={`inline-flex shrink-0 items-center rounded-full px-2 py-0.5 text-[11px] font-medium ${map[props.tone]}`}>
      {props.children}
    </span>
  )
}

function Kpi(props: { label: string; value: string; sub?: string; tone?: string }) {
  return (
    <div className='bg-card rounded-xl border p-3.5'>
      <div className='text-muted-foreground text-xs'>{props.label}</div>
      <div className='mt-1.5 font-mono text-xl font-bold tracking-tight tabular-nums sm:text-2xl'>
        {props.value}
      </div>
      {props.sub ? <div className={`mt-1 text-[11px] ${props.tone || 'text-muted-foreground'}`}>{props.sub}</div> : null}
    </div>
  )
}

function SectionHead(props: { title: string; desc?: string; extra?: any }) {
  return (
    <div className='flex flex-wrap items-start justify-between gap-2 border-b px-4 py-3'>
      <div className='min-w-0'>
        <div className='text-sm font-semibold'>{props.title}</div>
        {props.desc ? <div className='text-muted-foreground mt-0.5 text-xs'>{props.desc}</div> : null}
      </div>
      {props.extra}
    </div>
  )
}

// ---------------------------------------------------------------------------
// 财务与护栏
// ---------------------------------------------------------------------------
export function FinanceTab() {
  const [days, setDays] = useState(7)
  const [data, setData] = useState<any>(null)
  const [loading, setLoading] = useState(true)
  const [preview, setPreview] = useState<any>(null)

  const [cfg, setCfg] = useState<any>({
    enabled: true, autoApply: false, floorMarginPct: 20,
    targetMarginPct: 35, officialCapPct: 100, checkIntervalMin: 30,
  })
  const [previewing, setPreviewing] = useState(false)
  const [savingCfg, setSavingCfg] = useState(false)
  const [applying, setApplying] = useState(false)
  const [selected, setSelected] = useState<Record<string, boolean>>({})
  const [showAllSuggestions, setShowAllSuggestions] = useState(false)

  const [openUp, setOpenUp] = useState<number | null>(null)
  const [upBal, setUpBal] = useState('')
  const [upThr, setUpThr] = useState('')
  const [txnKind, setTxnKind] = useState('topup')
  const [txnAmt, setTxnAmt] = useState('')
  const [txnNote, setTxnNote] = useState('')
  const [upBusy, setUpBusy] = useState(false)

  const [chQuery, setChQuery] = useState('')
  const [showAllChannels, setShowAllChannels] = useState(false)
  const [editChId, setEditChId] = useState<number | null>(null)
  const [chFactor, setChFactor] = useState('')
  const [chRules, setChRules] = useState('')
  const [chNote, setChNote] = useState('')
  const [chUp, setChUp] = useState('0')
  const [chSaving, setChSaving] = useState(false)

  const [riskOnly, setRiskOnly] = useState(true)
  const [showAllRisks, setShowAllRisks] = useState(false)
  const [showLedger, setShowLedger] = useState(false)
  const [refreshingCosts, setRefreshingCosts] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await api.get('/api/astra/admin/finance/overview', { params: { days } })
      const d = unwrap(res)
      setData(d)
      setPreview(null)
      setSelected({})
      if (d?.guardrail?.config) setCfg({ ...d.guardrail.config })
    } catch (e) {
      toast.error(`加载财务数据失败：${  errMsg(e)}`)
    } finally {
      setLoading(false)
    }
  }, [days])

  useEffect(() => { void load() }, [load])

  const margin = preview?.margin || data?.margin
  const suggestions: any[] = margin?.suggestions || []
  const selectedModels = useMemo(
    () => suggestions.filter((s) => selected[s.model]).map((s) => s.model),
    [suggestions, selected]
  )

  const refreshCosts = async () => {
    setRefreshingCosts(true)
    try {
      await api.post('/api/astra/admin/finance/channel-costs/refresh')
      toast.success('已同步新渠道成本行')
      await load()
    } catch (e) {
      toast.error(`同步失败：${  errMsg(e)}`)
    } finally {
      setRefreshingCosts(false)
    }
  }

  const openUpstream = (u: any) => {
    if (openUp === u.id) { setOpenUp(null); return }
    setOpenUp(u.id)
    setUpBal(String(u.balance ?? ''))
    setUpThr(String(u.lowThreshold ?? ''))
    setTxnKind('topup'); setTxnAmt(''); setTxnNote('')
  }
  const saveUpStream = async (u: any) => {
    const balance = Number(upBal)
    const lowThreshold = Number(upThr)
    if (!Number.isFinite(balance) || balance < 0) { toast.error('请输入正确的余额'); return }
    if (!Number.isFinite(lowThreshold) || lowThreshold < 0) { toast.error('请输入正确的阈值'); return }
    setUpBusy(true)
    try {
      await api.patch(`/api/astra/admin/finance/upstreams/${u.id}`, { balance, lowThreshold })
      toast.success(`${u.name} 余额快照已更新`)
      await load()
    } catch (e) { toast.error(`保存失败：${  errMsg(e)}`) } finally { setUpBusy(false) }
  }
  const addTxn = async (u: any) => {
    const amount = Number(txnAmt)
    if (!Number.isFinite(amount) || Math.abs(amount) < 1e-6) { toast.error('请输入金额'); return }
    setUpBusy(true)
    try {
      await api.post(`/api/astra/admin/finance/upstreams/${u.id}/txns`, {
        kind: txnKind, amount, note: txnNote,
      })
      toast.success(`${u.name} 已记一笔 ${txnKind === 'topup' ? '充值' : txnKind === 'spend' ? '消耗' : '调整'}`)
      setTxnAmt(''); setTxnNote('')
      await load()
    } catch (e) { toast.error(`记账失败：${  errMsg(e)}`) } finally { setUpBusy(false) }
  }

  const startEditChannel = (c: any) => {
    if (editChId === c.channelId) { setEditChId(null); return }
    setEditChId(c.channelId)
    setChFactor(String(c.costFactor ?? -1))
    setChRules(c.rules || '')
    setChNote(c.note || '')
    setChUp(String(c.upstreamId || 0))
  }
  const saveChannelCost = async (c: any) => {
    const factor = Number(chFactor)
    if (!Number.isFinite(factor) || factor < -1 || factor > 5) { toast.error('成本系数需在 -1 到 5 之间'); return }
    if (chRules.trim()) {
      try { JSON.parse(chRules) } catch { toast.error('规则不是合法 JSON'); return }
    }
    setChSaving(true)
    try {
      await api.patch(`/api/astra/admin/finance/channel-costs/${c.channelId}`, {
        costFactor: factor, rules: chRules.trim(), upstreamId: Number(chUp) || 0, note: chNote,
      })
      toast.success(`${c.channelName} 成本已保存`)
      setEditChId(null)
      await load()
    } catch (e) { toast.error(`保存失败：${  errMsg(e)}`) } finally { setChSaving(false) }
  }

  const saveCfg = async () => {
    setSavingCfg(true)
    try {
      const res = await api.put('/api/astra/admin/finance/guardrail/config', {
        enabled: !!cfg.enabled, autoApply: !!cfg.autoApply,
        floorMarginPct: Number(cfg.floorMarginPct), targetMarginPct: Number(cfg.targetMarginPct),
        officialCapPct: Number(cfg.officialCapPct), checkIntervalMin: Number(cfg.checkIntervalMin),
      })
      setCfg({ ...(unwrap(res) || cfg) })
      toast.success('护栏配置已保存')
      await load()
    } catch (e) { toast.error(`保存失败：${  errMsg(e)}`) } finally { setSavingCfg(false) }
  }

  const runPreview = async () => {
    setPreviewing(true)
    try {
      const res = await api.post('/api/astra/admin/finance/guardrail/preview')
      const d = unwrap(res)
      setPreview(d)
      setSelected({})
      const n = d?.margin?.suggestions?.length || 0
      toast.success(n > 0 ? `测算完成：${n} 个模型低于护栏下限` : '测算完成：没有低于护栏下限的模型')
    } catch (e) { toast.error(`测算失败：${  errMsg(e)}`) } finally { setPreviewing(false) }
  }

  const applySelected = async () => {
    if (selectedModels.length === 0) { toast.error('请先勾选要调价的模型'); return }
    setApplying(true)
    try {
      const res = await api.post('/api/astra/admin/finance/guardrail/apply', { models: selectedModels })
      const d = unwrap(res)
      toast.success(`已上调 ${d?.changes?.length || 0} 个模型倍率，价格备份：${d?.backupId || '已生成'}`)
      setSelected({})
      await load()
    } catch (e) { toast.error(`应用失败：${  errMsg(e)}`) } finally { setApplying(false) }
  }

  if (loading && !data) {
    return <div className='text-muted-foreground py-16 text-center text-sm'>正在加载财务账本…</div>
  }
  if (!data) {
    return <div className='text-muted-foreground py-16 text-center text-sm'>暂无数据</div>
  }

  const summary = data.summary || {}
  const upstreams: any[] = data.upstreams || []
  const alerts: any[] = data.alerts || []
  const channelCosts: any[] = data.channelCosts || []
  const q = chQuery.trim().toLowerCase()
  const filteredChannels = channelCosts.filter(
    (c) => !q || String(c.channelName || '').toLowerCase().includes(q) || String(c.upstreamName || '').includes(q)
  )
  const visibleChannels = showAllChannels ? filteredChannels : filteredChannels.slice(0, 16)
  const riskRowsAll: any[] = margin?.rows || []
  const riskRows = riskOnly ? riskRowsAll.filter((r) => r.status !== 'ok') : riskRowsAll
  const visibleRisks = showAllRisks ? riskRows : riskRows.slice(0, 25)
  const visibleSuggestions = showAllSuggestions ? suggestions : suggestions.slice(0, 20)
  const logs: any[] = data.guardrail?.logs || []
  const ledger: any[] = data.ledger || []
  const counts = margin?.counts || {}

  return (
    <div className='space-y-4'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='text-muted-foreground text-xs leading-5'>
          财务按「真实售价 vs 上游成本系数」估算；护栏默认只建议、不自动改价，应用前自动生成可回滚价格备份。
        </div>
        <div className='flex items-center gap-2'>
          <div className='flex gap-1 rounded-lg border p-1'>
            {[7, 30].map((d) => (
              <button key={d} type='button' onClick={() => setDays(d)}
                className={`rounded-md px-3 py-1 text-xs font-medium ${days === d ? 'bg-foreground text-background' : 'text-muted-foreground hover:bg-muted'}`}>
                近 {d} 天
              </button>
            ))}
          </div>
          <Button size='sm' variant='outline' onClick={() => void load()} disabled={loading}>刷新</Button>
        </div>
      </div>

      {alerts.length > 0 && (
        <div className='space-y-2'>
          {alerts.map((a, i) => (
            <div key={i} className={`rounded-xl border px-3.5 py-2.5 text-xs ${
              a.level === 'danger' ? 'border-red-500/30 bg-red-500/5 text-red-700 dark:text-red-300'
                : a.level === 'warn' ? 'border-amber-500/30 bg-amber-500/5 text-amber-700 dark:text-amber-300'
                  : 'border-sky-500/30 bg-sky-500/5 text-sky-700 dark:text-sky-300'
            }`}>
              <div className='font-semibold'>{a.title}</div>
              <div className='mt-0.5 opacity-90'>{a.detail}</div>
            </div>
          ))}
        </div>
      )}

      <div className='grid grid-cols-2 gap-3 lg:grid-cols-4'>
        <Kpi label={`近 ${summary.days || days} 天营收`} value={fmtMoney(summary.revenueCny)}
          sub={`${summary.requests || 0} 次调用${Number(summary.unknownCostRevenueCny) > 0 ? ` · 未计成本 ${fmtMoney(summary.unknownCostRevenueCny)}` : ''}`} />
        <Kpi label='估算上游成本' value={fmtMoney(summary.costCny)}
          sub={`按渠道成本系数估算（汇率 ${data.fxCny}）`} />
        <Kpi label='估算毛利' value={fmtMoney(summary.profitCny)}
          tone={Number(summary.profitCny) < 0 ? 'text-red-600' : 'text-emerald-600'}
          sub='营收 − 上游成本' />
        <Kpi label='毛利率' value={`${Number(summary.marginPct || 0).toFixed(1)}%`}
          tone={Number(summary.marginPct) < 20 ? 'text-amber-600' : 'text-emerald-600'}
          sub={`上游余额折合 ${fmtMoney(data.totalBalanceCny)}（估算）`} />
      </div>

      {/* 上游余额账本 */}
      <div className='bg-card rounded-xl border'>
        <SectionHead title='上游余额账本' desc='余额快照 - 快照后的估算消耗 = 估算剩余；点「记账」登记充值、消耗或校准余额。' />
        <div className='grid gap-3 p-4 lg:grid-cols-2'>
          {upstreams.map((u) => {
            const opened = openUp === u.id
            return (
              <div key={u.id} className={`rounded-xl border p-3.5 ${u.low ? 'border-amber-500/50' : ''}`}>
                <div className='flex items-start justify-between gap-2'>
                  <div className='min-w-0'>
                    <div className='flex flex-wrap items-center gap-2'>
                      <span className='text-sm font-semibold'>{u.name}</span>
                      {u.low ? <ToneBadge tone='amber'>低余额</ToneBadge> : <ToneBadge tone='green'>正常</ToneBadge>}
                      {u.channelCount > 0 ? <span className='text-muted-foreground text-[11px]'>{u.channelCount} 条渠道</span> : null}
                    </div>
                    <div className='text-muted-foreground mt-0.5 text-[11px]'>{u.host || '—'} · 快照 {fmtTime(u.balanceAt)}</div>
                  </div>
                  <Button size='sm' variant='outline' onClick={() => openUpstream(u)}>{opened ? '收起' : '记账 / 校准'}</Button>
                </div>
                <div className='mt-2 flex flex-wrap items-end gap-x-4 gap-y-1'>
                  <div>
                    <div className='text-muted-foreground text-[11px]'>估算剩余</div>
                    <div className='font-mono text-lg font-bold tabular-nums'>{fmtNative(u.currency, u.estimatedBalance)}</div>
                  </div>
                  <div className='text-muted-foreground text-xs'>
                    账面 {fmtNative(u.currency, u.balance)} · 折合 {fmtMoney(u.estimatedCny)}
                    <span className='ml-1'>· 阈值 {fmtNative(u.currency, u.lowThreshold)}</span>
                  </div>
                </div>
                {opened && (
                  <div className='mt-3 space-y-2 rounded-lg border bg-muted/20 p-3 text-xs'>
                    <div className='flex flex-wrap items-end gap-2'>
                      <label className='flex flex-col gap-1'>
                        <span className='text-muted-foreground text-[11px]'>余额快照（{u.currency}）</span>
                        <Input className='h-8 w-28 text-xs' value={upBal} onChange={(e) => setUpBal(e.target.value)} />
                      </label>
                      <label className='flex flex-col gap-1'>
                        <span className='text-muted-foreground text-[11px]'>低余额阈值</span>
                        <Input className='h-8 w-24 text-xs' value={upThr} onChange={(e) => setUpThr(e.target.value)} />
                      </label>
                      <Button size='sm' variant='outline' disabled={upBusy} onClick={() => void saveUpStream(u)}>保存校准</Button>
                    </div>
                    <div className='flex flex-wrap items-end gap-2 border-t pt-2'>
                      <label className='flex flex-col gap-1'>
                        <span className='text-muted-foreground text-[11px]'>记一笔</span>
                        <select value={txnKind} onChange={(e) => setTxnKind(e.target.value)}
                          className='bg-background h-8 rounded-md border px-2 text-xs'>
                          <option value='topup'>充值</option>
                          <option value='spend'>消耗</option>
                          <option value='adjust'>调整</option>
                        </select>
                      </label>
                      <label className='flex flex-col gap-1'>
                        <span className='text-muted-foreground text-[11px]'>金额（{u.currency}）</span>
                        <Input className='h-8 w-24 text-xs' value={txnAmt} onChange={(e) => setTxnAmt(e.target.value)} placeholder='如 50' />
                      </label>
                      <label className='flex min-w-[120px] flex-1 flex-col gap-1'>
                        <span className='text-muted-foreground text-[11px]'>备注</span>
                        <Input className='h-8 text-xs' value={txnNote} onChange={(e) => setTxnNote(e.target.value)} placeholder='可选' />
                      </label>
                      <Button size='sm' disabled={upBusy} onClick={() => void addTxn(u)}>记入流水</Button>
                    </div>
                  </div>
                )}
              </div>
            )
          })}
        </div>
      </div>

      {/* 渠道成本 */}
      <div className='bg-card rounded-xl border'>
        <SectionHead
          title='渠道成本系数'
          desc='成本系数 = 上游进货价 ÷ 官方价；支持模型家族规则（如 OpenLux 混合线），-1 表示待设置。'
          extra={
            <div className='flex items-center gap-2'>
              <Input className='h-8 w-36 text-xs sm:w-44' placeholder='搜索渠道 / 上游' value={chQuery} onChange={(e) => setChQuery(e.target.value)} />
              <Button size='sm' variant='outline' disabled={refreshingCosts} onClick={() => void refreshCosts()}>同步新渠道</Button>
            </div>
          }
        />
        <div className='divide-y'>
          {visibleChannels.map((c) => {
            const editing = editChId === c.channelId
            return (
              <div key={c.channelId} className='px-4 py-2.5 text-xs'>
                <div className='flex flex-wrap items-center gap-x-3 gap-y-1'>
                  <span className='min-w-[140px] font-medium text-sm'>{c.channelName}</span>
                  <ToneBadge tone={c.known ? 'gray' : 'amber'}>{c.upstreamName || '未映射上游'}</ToneBadge>
                  <span className={`font-mono text-sm font-semibold ${c.known ? '' : 'text-amber-600'}`}>
                    {c.known ? `${Number(c.costFactor).toFixed(4).replace(/0+$/, '').replace(/\.$/, '')}x` : '待设置'}
                  </span>
                  <span className='text-muted-foreground min-w-0 flex-1 truncate'>{c.note || '—'}{c.rules ? ' · 含家族规则' : ''}</span>
                  <Button size='sm' variant='outline' onClick={() => startEditChannel(c)}>{editing ? '收起' : '编辑'}</Button>
                </div>
                {editing && (
                  <div className='mt-2 grid gap-2 rounded-lg border bg-muted/20 p-3 sm:grid-cols-[100px_110px_1fr_auto]'>
                    <label className='flex flex-col gap-1'>
                      <span className='text-muted-foreground text-[11px]'>成本系数</span>
                      <Input className='h-8 text-xs' value={chFactor} onChange={(e) => setChFactor(e.target.value)} placeholder='0.13 或 -1' />
                    </label>
                    <label className='flex flex-col gap-1'>
                      <span className='text-muted-foreground text-[11px]'>所属上游</span>
                      <select value={chUp} onChange={(e) => setChUp(e.target.value)}
                        className='bg-background h-8 rounded-md border px-2 text-xs'>
                        <option value='0'>未映射</option>
                        {upstreams.map((u) => <option key={u.id} value={u.id}>{u.name}</option>)}
                      </select>
                    </label>
                    <label className='flex flex-col gap-1'>
                      <span className='text-muted-foreground text-[11px]'>模型家族规则 JSON（可选）</span>
                      <Input className='h-8 text-xs font-mono' value={chRules} onChange={(e) => setChRules(e.target.value)}
                        placeholder='{"claude":0.176,"gpt":0.037,"default":0.144}' />
                    </label>
                    <label className='flex flex-col gap-1'>
                      <span className='text-muted-foreground text-[11px]'>备注</span>
                      <Input className='h-8 w-36 text-xs' value={chNote} onChange={(e) => setChNote(e.target.value)} />
                    </label>
                    <div className='sm:col-span-4 flex justify-end gap-2'>
                      <Button size='sm' variant='outline' onClick={() => setEditChId(null)}>取消</Button>
                      <Button size='sm' disabled={chSaving} onClick={() => void saveChannelCost(c)}>保存成本</Button>
                    </div>
                  </div>
                )}
              </div>
            )
          })}
          {filteredChannels.length === 0 && <div className='text-muted-foreground px-4 py-8 text-center text-xs'>没有匹配的渠道</div>}
        </div>
        {filteredChannels.length > 16 && (
          <div className='border-t px-4 py-2 text-center'>
            <button type='button' className='text-muted-foreground hover:text-foreground text-xs' onClick={() => setShowAllChannels((v) => !v)}>
              {showAllChannels ? '收起' : `展开全部 ${filteredChannels.length} 条渠道`}
            </button>
          </div>
        )}
      </div>

      {/* 毛利风险 */}
      <div className='bg-card rounded-xl border'>
        <SectionHead
          title='利润风险（按模型最差付费分组）'
          desc='只统计在用渠道和分组倍率 ≥ 0.08 的付费主力分组（省钱/超低价促销分组不计入护栏）；毛利率为负标红。'
          extra={
            <div className='flex flex-wrap items-center gap-1.5 text-xs'>
              <ToneBadge tone='red'>亏损 {counts.loss || 0}</ToneBadge>
              <ToneBadge tone='amber'>薄利 {counts.thin || 0}</ToneBadge>
              <ToneBadge tone='green'>正常 {counts.ok || 0}</ToneBadge>
              {margin?.unknownCost > 0 ? <ToneBadge tone='gray'>成本未登记 {margin.unknownCost}</ToneBadge> : null}
              <button type='button' onClick={() => setRiskOnly((v) => !v)} className='ml-1 rounded-md border px-2 py-1 text-[11px]'>
                {riskOnly ? '只看异常' : '看全部'}
              </button>
            </div>
          }
        />
        <div className='divide-y'>
          {visibleRisks.map((r) => (
            <div key={`${r.model}-${r.group}`} className='flex flex-wrap items-center gap-x-3 gap-y-1 px-4 py-2.5 text-xs'>
              <div className='min-w-[160px] flex-1'>
                <div className='truncate font-mono text-[12px] font-medium'>{r.model}</div>
                <div className='text-muted-foreground mt-0.5 text-[11px]'>
                  {r.group} · {r.channelName || `渠道 #${r.channelId}`} · 售价为官价 {Number(r.saleDiscountPct).toFixed(1)}%
                </div>
              </div>
              <div className='text-right'>
                <div className='text-muted-foreground text-[11px]'>成本系数 / 毛利</div>
                <div className='font-mono'>
                  {Number(r.costFactor).toFixed(4).replace(/0+$/, '').replace(/\.$/, '')}x /{' '}
                  <span className={r.status === 'loss' ? 'text-red-600 font-semibold' : r.status === 'thin' ? 'text-amber-600 font-semibold' : 'text-emerald-600'}>
                    {Number(r.marginPct).toFixed(1)}%
                  </span>
                </div>
              </div>
              <ToneBadge tone={r.status === 'loss' ? 'red' : r.status === 'thin' ? 'amber' : 'green'}>
                {r.status === 'loss' ? '亏损' : r.status === 'thin' ? '毛利偏薄' : '正常'}
              </ToneBadge>
            </div>
          ))}
          {riskRows.length === 0 && <div className='text-muted-foreground px-4 py-8 text-center text-xs'>没有低于护栏下限的模型 🎉</div>}
        </div>
        {riskRows.length > 25 && (
          <div className='border-t px-4 py-2 text-center'>
            <button type='button' className='text-muted-foreground hover:text-foreground text-xs' onClick={() => setShowAllRisks((v) => !v)}>
              {showAllRisks ? '收起' : `展开全部 ${riskRows.length} 条`}
            </button>
          </div>
        )}
      </div>

      {/* 自动调价护栏 */}
      <div className='bg-card rounded-xl border'>
        <SectionHead
          title='自动调价护栏'
          desc='默认「只建议、不改价」。开启自动应用后后台按间隔巡检：仅对低于毛利下限的模型上调 ModelRatio，并自动保存可回滚快照。'
          extra={<ToneBadge tone={cfg.autoApply ? 'amber' : 'blue'}>{cfg.autoApply ? '会自动改价' : '仅建议模式'}</ToneBadge>}
        />
        <div className='space-y-4 p-4'>
          <div className='grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-6'>
            <label className='flex flex-col gap-1 text-xs'>
              <span className='text-muted-foreground'>总开关</span>
              <span className='flex h-8 items-center gap-2'>
                <input type='checkbox' className='size-4 accent-current' checked={!!cfg.enabled} onChange={(e) => setCfg({ ...cfg, enabled: e.target.checked })} />
                <span>{cfg.enabled ? '已启用巡检' : '已停用'}</span>
              </span>
            </label>
            <label className='flex flex-col gap-1 text-xs'>
              <span className='text-muted-foreground'>自动应用</span>
              <span className='flex h-8 items-center gap-2'>
                <input type='checkbox' className='size-4 accent-current' checked={!!cfg.autoApply} onChange={(e) => setCfg({ ...cfg, autoApply: e.target.checked })} />
                <span>{cfg.autoApply ? '开启' : '关闭'}</span>
              </span>
            </label>
            <label className='flex flex-col gap-1 text-xs'>
              <span className='text-muted-foreground'>毛利下限 %</span>
              <Input className='h-8 text-xs' value={cfg.floorMarginPct} onChange={(e) => setCfg({ ...cfg, floorMarginPct: e.target.value })} />
            </label>
            <label className='flex flex-col gap-1 text-xs'>
              <span className='text-muted-foreground'>目标毛利 %</span>
              <Input className='h-8 text-xs' value={cfg.targetMarginPct} onChange={(e) => setCfg({ ...cfg, targetMarginPct: e.target.value })} />
            </label>
            <label className='flex flex-col gap-1 text-xs'>
              <span className='text-muted-foreground'>官价上限 %</span>
              <Input className='h-8 text-xs' value={cfg.officialCapPct} onChange={(e) => setCfg({ ...cfg, officialCapPct: e.target.value })} />
            </label>
            <label className='flex flex-col gap-1 text-xs'>
              <span className='text-muted-foreground'>巡检间隔（分钟）</span>
              <Input className='h-8 text-xs' value={cfg.checkIntervalMin} onChange={(e) => setCfg({ ...cfg, checkIntervalMin: e.target.value })} />
            </label>
          </div>
          <div className='flex flex-wrap items-center gap-2'>
            <Button size='sm' variant='outline' disabled={savingCfg} onClick={() => void saveCfg()}>保存护栏配置</Button>
            <Button size='sm' variant='outline' disabled={previewing} onClick={() => void runPreview()}>{previewing ? '测算中…' : '重新测算'}</Button>
            <span className='text-muted-foreground text-xs'>当前将针对 {suggestions.length} 个低于下限的模型给出建议</span>
          </div>

          <div className='rounded-lg border'>
            <div className='flex flex-wrap items-center justify-between gap-2 border-b px-3 py-2'>
              <div className='text-xs font-medium'>调价建议（勾选后应用）</div>
              <div className='flex items-center gap-2'>
                <button type='button' className='text-muted-foreground hover:text-foreground text-[11px]'
                  onClick={() => {
                    const next: Record<string, boolean> = {}
                    const all = suggestions.every((s) => selected[s.model])
                    suggestions.forEach((s) => { next[s.model] = !all })
                    setSelected(next)
                  }}>
                  {suggestions.length > 0 && suggestions.every((s) => selected[s.model]) ? '取消全选' : '全选'}
                </button>
                <Button size='sm' disabled={applying || selectedModels.length === 0} onClick={() => void applySelected()}>
                  {applying ? '应用中…' : `应用所选（${selectedModels.length}）`}
                </Button>
              </div>
            </div>
            <div className='divide-y'>
              {visibleSuggestions.map((s) => (
                <label key={s.model} className='flex cursor-pointer items-start gap-2.5 px-3 py-2.5 text-xs'>
                  <input type='checkbox' className='mt-0.5 size-4 accent-current' checked={!!selected[s.model]}
                    onChange={(e) => setSelected({ ...selected, [s.model]: e.target.checked })} />
                  <div className='min-w-0 flex-1'>
                    <div className='flex flex-wrap items-center gap-x-2 gap-y-1'>
                      <span className='font-mono text-[12px] font-medium'>{s.model}</span>
                      {s.capped ? <ToneBadge tone='amber'>受官价上限约束</ToneBadge> : null}
                    </div>
                    <div className='text-muted-foreground mt-0.5 text-[11px]'>
                      {s.group} · {s.channelName} · 倍率 {Number(s.currentMr).toFixed(2)} → <span className='font-mono text-foreground'>{Number(s.suggestedMr).toFixed(2)}</span>
                      {' '}· 毛利 {Number(s.marginPct).toFixed(1)}% → 预计 {Number(s.projectedMarginPct).toFixed(1)}%
                      {' '}· 官价折扣 {Number(s.saleDiscountPct).toFixed(1)}% → {Number(s.newSaleDiscountPct).toFixed(1)}%
                    </div>
                    <div className='text-muted-foreground mt-0.5 text-[11px]'>{s.reason}</div>
                  </div>
                </label>
              ))}
              {suggestions.length === 0 && (
                <div className='text-muted-foreground px-3 py-8 text-center text-xs'>当前没有低于毛利下限的模型，无需调价。</div>
              )}
            </div>
            {suggestions.length > 20 && (
              <div className='border-t px-3 py-2 text-center'>
                <button type='button' className='text-muted-foreground hover:text-foreground text-[11px]' onClick={() => setShowAllSuggestions((v) => !v)}>
                  {showAllSuggestions ? '收起' : `展开全部 ${suggestions.length} 条建议`}
                </button>
              </div>
            )}
          </div>

          {logs.length > 0 && (
            <div className='text-xs'>
              <div className='text-muted-foreground mb-1.5'>护栏记录</div>
              <div className='space-y-1.5'>
                {logs.slice(0, 6).map((l) => (
                  <div key={l.id} className='text-muted-foreground flex flex-wrap gap-x-2 gap-y-0.5'>
                    <span className='tabular-nums'>{fmtTime(l.createdAt)}</span>
                    <ToneBadge tone={l.action === 'apply' ? 'green' : l.action === 'alert' ? 'amber' : 'gray'}>{l.action}</ToneBadge>
                    <span className='min-w-0 flex-1 text-foreground/80'>{l.summary}</span>
                    {l.backupId ? <span className='font-mono text-[10px]'>备份 {l.backupId}</span> : null}
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>
      </div>

      {/* 资金流水 */}
      {ledger.length > 0 && (
        <div className='bg-card rounded-xl border'>
          <SectionHead title='上游资金流水' desc='手工校准与充值/消耗登记都会留痕。'
            extra={<Button size='sm' variant='outline' onClick={() => setShowLedger((v) => !v)}>{showLedger ? '收起' : `展开 ${ledger.length} 条`}</Button>} />
          {showLedger && (
            <div className='divide-y'>
              {ledger.map((t) => (
                <div key={t.id} className='flex flex-wrap items-center gap-x-3 gap-y-1 px-4 py-2 text-xs'>
                  <span className='text-muted-foreground w-24 tabular-nums'>{fmtTime(t.createdAt)}</span>
                  <span className='min-w-[80px] font-medium'>{t.upstreamName || `上游 #${t.upstreamId}`}</span>
                  <ToneBadge tone={t.amount > 0 ? 'green' : 'red'}>{t.kind === 'topup' || t.kind === 'seed_topup' ? '充值' : t.kind === 'spend' ? '消耗' : '调整'}</ToneBadge>
                  <span className='font-mono'>{t.amount > 0 ? '+' : ''}{Number(t.amount).toFixed(2)} {t.currency}</span>
                  <span className='text-muted-foreground min-w-0 flex-1 truncate'>{t.note || '—'}</span>
                  <span className='text-muted-foreground text-[11px]'>{t.actor}</span>
                </div>
              ))}
            </div>
          )}
        </div>
      )}
    </div>
  )
}

// ---------------------------------------------------------------------------
// 风控
// ---------------------------------------------------------------------------
const EVENT_LABEL: Record<string, { label: string; tone: 'green' | 'red' | 'amber' | 'blue' | 'gray' }> = {
  login_success: { label: '登录成功', tone: 'green' },
  login_failed: { label: '登录失败', tone: 'red' },
  login_blocked: { label: '登录拦截', tone: 'amber' },
  register_success: { label: '注册成功', tone: 'green' },
  register_failed: { label: '注册失败', tone: 'red' },
  register_blocked: { label: '注册拦截', tone: 'amber' },
  block_manual: { label: '手动限制', tone: 'amber' },
  block_lifted: { label: '解除限制', tone: 'blue' },
}

export function RiskTab() {
  const [data, setData] = useState<any>(null)
  const [loading, setLoading] = useState(true)
  const [filter, setFilter] = useState('all')
  const [showAllEvents, setShowAllEvents] = useState(false)
  const [scope, setScope] = useState('username')
  const [key, setKey] = useState('')
  const [minutes, setMinutes] = useState('60')
  const [reason, setReason] = useState('')
  const [busy, setBusy] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await api.get('/api/astra/admin/finance/risk/overview', { params: { limit: 120 } })
      setData(unwrap(res))
    } catch (e) {
      toast.error(`加载风控数据失败：${  errMsg(e)}`)
    } finally { setLoading(false) }
  }, [])

  useEffect(() => { void load() }, [load])

  const createBlock = async (s: string, k: string, mins: number, r: string) => {
    if (!k.trim()) { toast.error('请填写账号或 IP'); return }
    setBusy(true)
    try {
      await api.post('/api/astra/admin/finance/risk/blocks', { scope: s, key: k.trim(), minutes: mins, reason: r })
      toast.success('已添加登录 / 注册限制')
      await load()
    } catch (e) { toast.error(`限制失败：${  errMsg(e)}`) } finally { setBusy(false) }
  }
  const removeBlock = async (id: number) => {
    setBusy(true)
    try {
      await api.delete(`/api/astra/admin/finance/risk/blocks/${id}`)
      toast.success('已解除限制')
      await load()
    } catch (e) { toast.error(`解除失败：${  errMsg(e)}`) } finally { setBusy(false) }
  }

  if (loading && !data) {
    return <div className='text-muted-foreground py-16 text-center text-sm'>正在加载风控数据…</div>
  }
  if (!data) return <div className='text-muted-foreground py-16 text-center text-sm'>暂无数据</div>

  const summary = data.summary || {}
  const events: any[] = data.events || []
  const blocks: any[] = data.blocks || []
  const autoUsers: any[] = data.autoLockedUsers || []
  const autoIps: any[] = data.autoLockedIps || []
  const filteredEvents = events.filter((e) => {
    if (filter === 'all') return true
    if (filter === 'login') return String(e.event).startsWith('login')
    if (filter === 'register') return String(e.event).startsWith('register')
    if (filter === 'block') return String(e.event).includes('block')
    return true
  })
  const visibleEvents = showAllEvents ? filteredEvents : filteredEvents.slice(0, 30)

  return (
    <div className='space-y-4'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='text-muted-foreground text-xs leading-5'>
          登录/注册异常自动频控：同一账号 15 分钟内失败 {data.rules?.loginUserMax} 次、同一 IP 失败 {data.rules?.loginIpMax} 次自动拦截；
          同一 IP 1 小时内注册操作超过 {data.rules?.registerIpMax} 次拦截。管理员可手动封禁账号或 IP。
        </div>
        <Button size='sm' variant='outline' onClick={() => void load()} disabled={loading}>刷新</Button>
      </div>

      <div className='grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-6'>
        <Kpi label='24h 登录成功' value={String(summary.loginSuccess24h || 0)} />
        <Kpi label='24h 登录失败' value={String(summary.loginFailed24h || 0)} tone={Number(summary.loginFailed24h) > 10 ? 'text-amber-600' : undefined} />
        <Kpi label='24h 登录拦截' value={String(summary.loginBlocked24h || 0)} tone={Number(summary.loginBlocked24h) > 0 ? 'text-amber-600' : undefined} />
        <Kpi label='24h 注册成功' value={String(summary.registerSuccess24h || 0)} />
        <Kpi label='24h 注册失败' value={String(summary.registerFailed24h || 0)} />
        <Kpi label='生效中的限制' value={String(blocks.length + autoUsers.length + autoIps.length)} />
      </div>

      <div className='grid gap-4 lg:grid-cols-2'>
        <div className='bg-card rounded-xl border'>
          <SectionHead title='手动添加限制' desc='账号限制不区分大小写；到期后自动失效。' />
          <div className='grid gap-2 p-4 sm:grid-cols-[100px_1fr]'>
            <label className='flex flex-col gap-1 text-xs'>
              <span className='text-muted-foreground'>范围</span>
              <select value={scope} onChange={(e) => setScope(e.target.value)}
                className='bg-background h-8 rounded-md border px-2 text-xs'>
                <option value='username'>账号</option>
                <option value='ip'>IP</option>
              </select>
            </label>
            <label className='flex flex-col gap-1 text-xs'>
              <span className='text-muted-foreground'>{scope === 'username' ? '用户名' : 'IP 地址'}</span>
              <Input className='h-8 text-xs' value={key} onChange={(e) => setKey(e.target.value)} placeholder={scope === 'username' ? '输入用户名' : '如 1.2.3.4'} />
            </label>
            <label className='flex flex-col gap-1 text-xs'>
              <span className='text-muted-foreground'>时长（分钟）</span>
              <Input className='h-8 text-xs' value={minutes} onChange={(e) => setMinutes(e.target.value)} />
            </label>
            <label className='flex flex-col gap-1 text-xs'>
              <span className='text-muted-foreground'>原因</span>
              <Input className='h-8 text-xs' value={reason} onChange={(e) => setReason(e.target.value)} placeholder='如：疑似批量尝试密码' />
            </label>
            <div className='sm:col-span-2 flex justify-end'>
              <Button size='sm' disabled={busy} onClick={() => {
                const mins = Number(minutes)
                if (!Number.isFinite(mins) || mins <= 0) { toast.error('请输入正确的分钟数'); return }
                void createBlock(scope, key, mins, reason).then(() => { setKey(''); setReason('') })
              }}>添加限制</Button>
            </div>
          </div>
        </div>

        <div className='bg-card rounded-xl border'>
          <SectionHead title='生效中的限制' desc='包含手动封禁；自动频控锁定期满会自动解除。' />
          <div className='divide-y'>
            {blocks.map((b) => (
              <div key={b.id} className='flex flex-wrap items-center gap-2 px-4 py-2.5 text-xs'>
                <ToneBadge tone={b.scope === 'username' ? 'amber' : 'blue'}>{b.scope === 'username' ? '账号' : 'IP'}</ToneBadge>
                <span className='font-mono font-medium'>{b.key}</span>
                <span className='text-muted-foreground min-w-0 flex-1 truncate'>{b.reason} · 至 {fmtTime(b.until)}</span>
                <Button size='sm' variant='outline' disabled={busy} onClick={() => void removeBlock(b.id)}>解除</Button>
              </div>
            ))}
            {autoUsers.map((a) => (
              <div key={`u-${a.key}`} className='flex flex-wrap items-center gap-2 px-4 py-2.5 text-xs'>
                <ToneBadge tone='amber'>自动锁定账号</ToneBadge>
                <span className='font-mono font-medium'>{a.key}</span>
                <span className='text-muted-foreground min-w-0 flex-1 truncate'>15 分钟内失败 {a.failures} 次 · 预计 {fmtTime(a.until)} 自动解封</span>
                <Button size='sm' variant='outline' disabled={busy} onClick={() => void createBlock('username', a.key, 60, '自动频控锁定后转人工封禁')}>转手动 60 分钟</Button>
              </div>
            ))}
            {autoIps.map((a) => (
              <div key={`i-${a.key}`} className='flex flex-wrap items-center gap-2 px-4 py-2.5 text-xs'>
                <ToneBadge tone='blue'>自动锁定 IP</ToneBadge>
                <span className='font-mono font-medium'>{a.key}</span>
                <span className='text-muted-foreground min-w-0 flex-1 truncate'>15 分钟内失败 {a.failures} 次 · 预计 {fmtTime(a.until)} 自动解封</span>
              </div>
            ))}
            {blocks.length + autoUsers.length + autoIps.length === 0 && (
              <div className='text-muted-foreground px-4 py-8 text-center text-xs'>当前没有生效中的登录 / 注册限制</div>
            )}
          </div>
        </div>
      </div>

      <div className='bg-card rounded-xl border'>
        <SectionHead title='登录 / 注册风控事件' desc='只记录事件与元信息，不记录密码；失败原因仅用于运营排查。'
          extra={
            <select value={filter} onChange={(e) => setFilter(e.target.value)}
              className='bg-background h-8 rounded-md border px-2 text-xs'>
              <option value='all'>全部事件</option>
              <option value='login'>登录事件</option>
              <option value='register'>注册事件</option>
              <option value='block'>封禁 / 解除</option>
            </select>
          } />
        <div className='divide-y'>
          {visibleEvents.map((e) => {
            const meta = EVENT_LABEL[e.event] || { label: e.event, tone: 'gray' as const }
            return (
              <div key={e.id} className='flex flex-wrap items-center gap-x-3 gap-y-1 px-4 py-2 text-xs'>
                <span className='text-muted-foreground w-24 tabular-nums'>{fmtTime(e.createdAt)}</span>
                <ToneBadge tone={meta.tone}>{meta.label}</ToneBadge>
                {e.username ? <span className='font-mono'>{e.username}</span> : null}
                {e.ip ? <span className='text-muted-foreground font-mono text-[11px]'>{e.ip}</span> : null}
                <span className='text-muted-foreground min-w-0 flex-1 truncate'>{e.detail || '—'}</span>
              </div>
            )
          })}
          {filteredEvents.length === 0 && <div className='text-muted-foreground px-4 py-8 text-center text-xs'>暂无事件记录</div>}
        </div>
        {filteredEvents.length > 30 && (
          <div className='border-t px-4 py-2 text-center'>
            <button type='button' className='text-muted-foreground hover:text-foreground text-xs' onClick={() => setShowAllEvents((v) => !v)}>
              {showAllEvents ? '收起' : `展开全部 ${filteredEvents.length} 条事件`}
            </button>
          </div>
        )}
      </div>
    </div>
  )
}