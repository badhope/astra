import { useCallback, useEffect, useState } from 'react'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { api } from '@/lib/api'
import { formatQuota, parseQuotaFromDollars } from '@/lib/format'
import { useAuthStore } from '@/stores/auth-store'

function unwrap(res: any) {
  const body = res?.data ?? res
  return body?.data ?? body
}

function bodyOf(res: any) {
  return res?.data ?? res
}

function errMsg(e: any): string {
  return e?.response?.data?.message || e?.response?.data?.message_key || e?.message || '请求失败'
}

function StatusPill(props: { ok: boolean; okText?: string; badText?: string }) {
  return (
    <span
      className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium ${
        props.ok
          ? 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400'
          : 'bg-red-500/10 text-red-600 dark:text-red-400'
      }`}
    >
      <span className={`size-1.5 rounded-full ${props.ok ? 'bg-emerald-500' : 'bg-red-500'}`} />
      {props.ok ? props.okText || '正常' : props.badText || '停用'}
    </span>
  )
}

type ResourceForm = {
  plan: string
  max_active_tasks: string
  free_running: string
  paid_running: string
  free_daily_tasks: string
  paid_daily_tasks: string
  byok_daily_tasks: string
  max_projects: string
  note: string
}

const emptyResourceForm = (): ResourceForm => ({
  plan: 'default',
  max_active_tasks: '0',
  free_running: '0',
  paid_running: '0',
  free_daily_tasks: '0',
  paid_daily_tasks: '0',
  byok_daily_tasks: '0',
  max_projects: '0',
  note: '',
})

const RESOURCE_PRESETS: Record<string, { label: string; values: Partial<ResourceForm> }> = {
  inherit: { label: '继承全局', values: { ...emptyResourceForm(), plan: 'default' } },
  free: {
    label: '免费档',
    values: {
      plan: 'free', max_active_tasks: '2', free_running: '1', paid_running: '1',
      free_daily_tasks: '10', paid_daily_tasks: '10', byok_daily_tasks: '20', max_projects: '10',
    },
  },
  standard: {
    label: '标准档',
    values: {
      plan: 'standard', max_active_tasks: '3', free_running: '1', paid_running: '2',
      free_daily_tasks: '30', paid_daily_tasks: '30', byok_daily_tasks: '30', max_projects: '20',
    },
  },
  pro: {
    label: '专业档',
    values: {
      plan: 'pro', max_active_tasks: '5', free_running: '2', paid_running: '3',
      free_daily_tasks: '100', paid_daily_tasks: '100', byok_daily_tasks: '120', max_projects: '50',
    },
  },
  enterprise: {
    label: '企业档',
    values: {
      plan: 'enterprise', max_active_tasks: '10', free_running: '3', paid_running: '5',
      free_daily_tasks: '-1', paid_daily_tasks: '-1', byok_daily_tasks: '-1', max_projects: '200',
    },
  },
}

const RESOURCE_FIELDS: Array<{
  key: keyof ResourceForm
  label: string
  hint: string
  allowUnlimited?: boolean
}> = [
  { key: 'max_active_tasks', label: '活跃任务上限', hint: '排队/运行/待审批合计；0 继承默认' },
  { key: 'free_running', label: '免费并发槽位', hint: '同时 running 的免费任务数；0 继承默认' },
  { key: 'paid_running', label: '付费并发槽位', hint: '付费/BYOK 同时 running 数；0 继承默认' },
  { key: 'free_daily_tasks', label: '免费每日额度', hint: '每日免费任务+追问；-1 不限', allowUnlimited: true },
  { key: 'paid_daily_tasks', label: '付费每日额度', hint: '每日付费任务+追问；-1 不限', allowUnlimited: true },
  { key: 'byok_daily_tasks', label: 'BYOK 每日额度', hint: '自带 Key 每日任务+追问；-1 不限', allowUnlimited: true },
  { key: 'max_projects', label: '个人项目上限', hint: '可创建的个人项目数；0 继承默认' },
]

function fmtQuotaLabel(v?: number) {
  const n = Number(v ?? 0)
  return n <= 0 ? '不限' : String(n)
}

function fmtCapLabel(v?: number, current = 0) {
  const n = Number(v ?? 0)
  return n < 0 ? `${current} / 不限` : `${current}/${n}`
}

export function UsersTab() {
  const me = useAuthStore((state) => state.auth.user)
  const myRole = Number(me?.role || 0)
  const [items, setItems] = useState<any[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [keyword, setKeyword] = useState('')
  const [loading, setLoading] = useState(true)
  const [busyId, setBusyId] = useState<number | null>(null)
  const [quotaTarget, setQuotaTarget] = useState<any | null>(null)
  const [quotaMode, setQuotaMode] = useState<'add' | 'subtract' | 'override'>('add')
  const [quotaAmount, setQuotaAmount] = useState('')
  const [savingQuota, setSavingQuota] = useState(false)
  const [resourceTarget, setResourceTarget] = useState<any | null>(null)
  const [resourceForm, setResourceForm] = useState<ResourceForm>(emptyResourceForm())
  const [resourceDefaults, setResourceDefaults] = useState<any | null>(null)
  const [savingResource, setSavingResource] = useState(false)
  const pageSize = 30

  const load = useCallback(
    async (p = page, kw = keyword) => {
      setLoading(true)
      try {
        const res = await api.get('/api/astra/admin/agent/user-limits', {
          params: { keyword: kw.trim(), p, page_size: pageSize },
        })
        const data = unwrap(res)
        setItems(Array.isArray(data?.items) ? data.items : [])
        setTotal(Number(data?.total) || 0)
      } catch (e) {
        toast.error(`加载用户失败：${  errMsg(e)}`)
      } finally {
        setLoading(false)
      }
    },
    [page, keyword]
  )

  useEffect(() => {
    load(page, keyword)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [page])

  useEffect(() => {
    api.get('/api/astra/admin/agent/resources')
      .then((res) => setResourceDefaults(unwrap(res)?.effective || null))
      .catch(() => {})
  }, [])

  const search = () => {
    setPage(1)
    load(1, keyword)
  }

  const toggleUser = async (u: any) => {
    const disabling = Number(u.status) === 1
    if (
      !window.confirm(
        `${disabling ? '禁用' : '启用'}用户「${u.username}」？${disabling ? '禁用后该用户无法登录和调用。' : ''}`
      )
    )
      {return}
    setBusyId(u.id)
    try {
      const res = await api.post('/api/user/manage', {
        id: u.id,
        action: disabling ? 'disable' : 'enable',
      })
      const body = bodyOf(res)
      if (body?.success === false) throw new Error(body.message || '操作失败')
      toast.success(disabling ? '已禁用' : '已启用')
      await load(page, keyword)
    } catch (e) {
      toast.error(errMsg(e))
    } finally {
      setBusyId(null)
    }
  }

  const submitQuota = async () => {
    if (!quotaTarget) return
    const amount = Number(quotaAmount)
    if (!Number.isFinite(amount) || amount < 0 || (quotaMode !== 'override' && amount <= 0) || (quotaMode === 'override' && amount < 0)) {
      toast.error('请输入正确的金额')
      return
    }
    const value = parseQuotaFromDollars(amount)
    if (quotaMode !== 'override' && value <= 0) {
      toast.error('金额太小，换算后额度为 0')
      return
    }
    setSavingQuota(true)
    try {
      const res = await api.post('/api/user/manage', {
        id: quotaTarget.id,
        action: 'add_quota',
        mode: quotaMode,
        value: Math.abs(value),
      })
      const body = bodyOf(res)
      if (body?.success === false) throw new Error(body.message || '调整失败')
      toast.success(
        `已${quotaMode === 'add' ? '增加' : quotaMode === 'subtract' ? '扣除' : '设置'} ${quotaTarget.username} 的额度`
      )
      setQuotaTarget(null)
      setQuotaAmount('')
      setQuotaMode('add')
      await load(page, keyword)
    } catch (e) {
      toast.error(errMsg(e))
    } finally {
      setSavingQuota(false)
    }
  }

  const openResources = (u: any) => {
    const ov = u.overrides || {}
    setResourceTarget(u)
    setResourceForm({
      plan: String(u.plan || ov.plan || 'default'),
      max_active_tasks: String(ov.max_active_tasks || 0),
      free_running: String(ov.free_running || 0),
      paid_running: String(ov.paid_running || 0),
      free_daily_tasks: String(ov.free_daily_tasks || 0),
      paid_daily_tasks: String(ov.paid_daily_tasks || 0),
      byok_daily_tasks: String(ov.byok_daily_tasks || 0),
      max_projects: String(ov.max_projects || 0),
      note: String(ov.note || ''),
    })
  }

  const applyResourcePreset = (key: string) => {
    const preset = RESOURCE_PRESETS[key]
    if (!preset) return
    setResourceForm((f) => ({ ...f, ...preset.values }))
  }

  const saveResources = async () => {
    if (!resourceTarget) return
    const num = (v: string) => {
      if (String(v).trim() === '') return 0
      const n = Number(v)
      return Number.isFinite(n) ? Math.trunc(n) : Number.NaN
    }
    const payload: any = {
      plan: resourceForm.plan.trim() || 'default',
      note: resourceForm.note.trim(),
    }
    for (const f of RESOURCE_FIELDS) {
      const n = num(resourceForm[f.key])
      if (!Number.isFinite(n)) {
        toast.error(`${f.label} 请输入整数`)
        return
      }
      const min = f.allowUnlimited ? -1 : 0
      if (n < min) {
        toast.error(f.allowUnlimited ? `${f.label} 不能小于 -1（-1 表示不限）` : `${f.label} 不能为负数`)
        return
      }
      payload[f.key] = n
    }
    setSavingResource(true)
    try {
      const res = await api.put(`/api/astra/admin/agent/user-limits/${resourceTarget.id}`, payload)
      const body = bodyOf(res)
      if (body?.success === false) throw new Error(body.message || '保存失败')
      toast.success(`已更新 ${resourceTarget.username} 的 Agent 资源配额`)
      setResourceTarget(null)
      await load(page, keyword)
    } catch (e) {
      toast.error(errMsg(e))
    } finally {
      setSavingResource(false)
    }
  }

  const resetResources = async () => {
    if (!resourceTarget) return
    if (!window.confirm(`将「${resourceTarget.username}」的 Agent 配额恢复为全局默认？`)) return
    setSavingResource(true)
    try {
      const res = await api.delete(`/api/astra/admin/agent/user-limits/${resourceTarget.id}`)
      const body = bodyOf(res)
      if (body?.success === false) throw new Error(body.message || '重置失败')
      toast.success('已恢复全局默认配额')
      setResourceTarget(null)
      await load(page, keyword)
    } catch (e) {
      toast.error(errMsg(e))
    } finally {
      setSavingResource(false)
    }
  }

  const totalPages = Math.max(1, Math.ceil(total / pageSize))
  const previewQuota = parseQuotaFromDollars(Number(quotaAmount) || 0)

  return (
    <div className='space-y-3'>
      <div className='rounded-xl border bg-muted/30 px-3.5 py-3 text-xs leading-relaxed'>
        <div className='font-semibold text-foreground'>用户管理说明</div>
        <div className='text-muted-foreground mt-1'>
          这里集中管理用户账号、余额与 Agent 资源配额。查看使用总量、消费排行和用户 × 模型行为，请到「使用总览」；查看每次请求明细，请到「调用与审计」。
        </div>
        <div className='text-muted-foreground mt-1'>
          权限边界：仅管理员及以上可见本页；同级或更高级账号只能查看、不能调额/禁用/改配额。普通用户看不到管理后台入口。
        </div>
      </div>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='flex w-full gap-2 sm:max-w-md'>
          <Input
            value={keyword}
            onChange={(e) => setKeyword(e.target.value)}
            onKeyDown={(e) => e.key === 'Enter' && search()}
            placeholder='搜索用户名 / 邮箱 / ID…'
            className='h-9'
          />
          <Button size='sm' className='h-9' onClick={search}>
            搜索
          </Button>
        </div>
        <div className='flex items-center gap-2'>
          <Button variant='outline' size='sm' onClick={() => load(page, keyword)} disabled={loading}>
            刷新
          </Button>
        </div>
      </div>

      <Card className='gap-0 overflow-hidden py-0'>
        <div className='overflow-auto'>
          <table className='w-full text-sm'>
            <thead className='text-muted-foreground bg-muted/30 text-left text-xs'>
              <tr>
                <th className='px-3 py-2.5 font-medium'>用户</th>
                <th className='px-3 py-2.5 font-medium'>分组</th>
                <th className='px-3 py-2.5 font-medium'>Agent 资源</th>
                <th className='px-3 py-2.5 text-right font-medium'>余额</th>
                <th className='px-3 py-2.5 text-right font-medium'>累计消费</th>
                <th className='px-3 py-2.5 text-right font-medium'>请求数</th>
                <th className='px-3 py-2.5 font-medium'>状态</th>
                <th className='px-3 py-2.5 text-right font-medium'>操作</th>
              </tr>
            </thead>
            <tbody>
              {loading && (
                <tr>
                  <td colSpan={8} className='text-muted-foreground py-10 text-center text-sm'>
                    加载中…
                  </td>
                </tr>
              )}
              {!loading &&
                items.map((u) => {
                  const enabled = Number(u.status) === 1
                  const eff = u.effective || {}
                  const canManage = myRole > Number(u.role || 0)
                  const roleLabel =
                    Number(u.role) >= 100 ? '超级管理员' : Number(u.role) >= 10 ? '管理员' : ''
                  return (
                    <tr key={u.id} className='border-t align-top'>
                      <td className='px-3 py-2.5'>
                        <div className='flex flex-wrap items-center gap-1.5'>
                          <span className='text-xs font-medium'>{u.username}</span>
                          {roleLabel ? (
                            <span className='bg-primary/10 text-primary rounded px-1.5 py-0.5 text-[10px]'>
                              {roleLabel}
                            </span>
                          ) : null}
                        </div>
                        <div className='text-muted-foreground mt-0.5 text-[11px]'>
                          #{u.id} · {u.email || u.display_name || '未填邮箱'}
                        </div>
                      </td>
                      <td className='text-muted-foreground px-3 py-2.5 text-xs'>{u.group || '—'}</td>
                      <td className='px-3 py-2.5 text-xs'>
                        <div className='flex flex-wrap items-center gap-1.5'>
                          <span className='rounded bg-muted px-1.5 py-0.5 text-[10.5px] font-medium'>
                            {u.plan || 'default'}
                          </span>
                          <span className='text-muted-foreground tabular-nums'>
                            活跃 {fmtCapLabel(eff.max_active_tasks, Number(u.active_tasks || 0))}
                          </span>
                          <span className='text-muted-foreground tabular-nums'>
                            运行 {Number(u.running_tasks || 0)}
                          </span>
                        </div>
                        <div className='text-muted-foreground mt-1 text-[11px] tabular-nums'>
                          今日 {Number(u.today_tasks || 0) + Number(u.today_followups || 0)} ·
                          项目 {fmtCapLabel(eff.max_projects, Number(u.projects || 0))} ·
                          免费日额 {fmtQuotaLabel(eff.free_daily_tasks)} · 付费日额 {fmtQuotaLabel(eff.paid_daily_tasks)}
                        </div>
                      </td>
                      <td className='px-3 py-2.5 text-right font-mono text-xs'>
                        {formatQuota(Number(u.quota) || 0)}
                      </td>
                      <td className='px-3 py-2.5 text-right font-mono text-xs'>
                        {formatQuota(Number(u.used_quota) || 0)}
                      </td>
                      <td className='px-3 py-2.5 text-right font-mono text-xs'>
                        {Number(u.request_count || 0).toLocaleString()}
                      </td>
                      <td className='whitespace-nowrap px-3 py-2.5'>
                        <StatusPill ok={enabled} okText='正常' badText='禁用' />
                      </td>
                      <td className='whitespace-nowrap px-3 py-2.5'>
                        {canManage ? (
                          <div className='flex flex-nowrap justify-end gap-1'>
                            <Button
                              variant='outline'
                              size='sm'
                              className='h-7 px-2 text-xs'
                              onClick={() => {
                                setQuotaTarget(u)
                                setQuotaMode('add')
                                setQuotaAmount('')
                              }}
                            >
                              调额
                            </Button>
                            <Button
                              variant='outline'
                              size='sm'
                              className='h-7 px-2 text-xs'
                              onClick={() => openResources(u)}
                            >
                              资源
                            </Button>
                            <Button
                              variant='outline'
                              size='sm'
                              className='h-7 px-2 text-xs'
                              disabled={busyId === u.id}
                              onClick={() => toggleUser(u)}
                            >
                              {enabled ? '禁用' : '启用'}
                            </Button>
                          </div>
                        ) : (
                          <div className='text-muted-foreground text-right text-[11px]'>
                            仅查看
                            <div className='text-[10px]'>同级或更高权限</div>
                          </div>
                        )}
                      </td>
                    </tr>
                  )
                })}
              {!loading && items.length === 0 && (
                <tr>
                  <td colSpan={8} className='text-muted-foreground py-10 text-center text-sm'>
                    没有匹配的用户
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </Card>

      <div className='flex items-center justify-between text-xs'>
        <span className='text-muted-foreground'>
          共 {total} 个用户 · 第 {page}/{totalPages} 页
        </span>
        <div className='flex gap-2'>
          <Button
            variant='outline'
            size='sm'
            className='h-8'
            disabled={page <= 1}
            onClick={() => setPage((p) => Math.max(1, p - 1))}
          >
            上一页
          </Button>
          <Button
            variant='outline'
            size='sm'
            className='h-8'
            disabled={page >= totalPages}
            onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
          >
            下一页
          </Button>
        </div>
      </div>

      {quotaTarget && (
        <div
          className='fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4'
          onClick={() => !savingQuota && setQuotaTarget(null)}
        >
          <div
            className='bg-background w-full max-w-md rounded-xl border p-5 shadow-lg'
            onClick={(e) => e.stopPropagation()}
          >
            <div className='text-base font-semibold'>调整额度 · {quotaTarget.username}</div>
            <div className='text-muted-foreground mt-1 text-xs'>
              当前余额 {formatQuota(Number(quotaTarget.quota) || 0)}；金额按站内额度换算。
            </div>
            <div className='mt-4 space-y-3'>
              <div className='grid grid-cols-3 gap-2'>
                {(
                  [
                    ['add', '增加'],
                    ['subtract', '扣除'],
                    ['override', '设为'],
                  ] as const
                ).map(([mode, label]) => (
                  <button
                    key={mode}
                    type='button'
                    onClick={() => setQuotaMode(mode)}
                    className={`rounded-md border px-3 py-2 text-sm ${
                      quotaMode === mode ? 'bg-foreground text-background border-foreground' : 'hover:bg-muted'
                    }`}
                  >
                    {label}
                  </button>
                ))}
              </div>
              <div>
                <label className='text-muted-foreground mb-1.5 block text-xs'>
                  {quotaMode === 'override' ? '设为余额（元）' : '调整金额（元）'}
                </label>
                <Input
                  type='number'
                  min={0}
                  step='0.01'
                  value={quotaAmount}
                  onChange={(e) => setQuotaAmount(e.target.value)}
                  placeholder='例如 20'
                  className='h-9'
                />
                <div className='text-muted-foreground mt-1 text-xs'>
                  换算后约 {formatQuota(previewQuota)} 额度
                </div>
              </div>
            </div>
            <div className='mt-5 flex justify-end gap-2'>
              <Button variant='outline' size='sm' disabled={savingQuota} onClick={() => setQuotaTarget(null)}>
                取消
              </Button>
              <Button size='sm' disabled={savingQuota} onClick={submitQuota}>
                {savingQuota ? '保存中…' : '确认调整'}
              </Button>
            </div>
          </div>
        </div>
      )}

      {resourceTarget && (
        <div
          className='fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4'
          onClick={() => !savingResource && setResourceTarget(null)}
        >
          <div
            className='bg-background max-h-[90vh] w-full max-w-2xl overflow-y-auto rounded-xl border p-5 shadow-lg'
            onClick={(e) => e.stopPropagation()}
          >
            <div className='text-base font-semibold'>Agent 资源配额 · {resourceTarget.username}</div>
            <div className='text-muted-foreground mt-1 text-xs'>
              按档位快速填充或单独设置；0 表示继承全局默认，每日额度 -1 表示不限制。保存后新任务与队列调度立即生效。
            </div>
            <div className='mt-3 flex flex-wrap gap-1.5'>
              {Object.entries(RESOURCE_PRESETS).map(([key, preset]) => (
                <Button
                  key={key}
                  type='button'
                  variant='outline'
                  size='sm'
                  className='h-7 px-2 text-xs'
                  onClick={() => applyResourcePreset(key)}
                >
                  {preset.label}
                </Button>
              ))}
            </div>
            <div className='mt-4 grid gap-3 sm:grid-cols-2'>
              <div>
                <label className='text-muted-foreground mb-1.5 block text-xs'>资源档位名称</label>
                <Input
                  value={resourceForm.plan}
                  onChange={(e) => setResourceForm((f) => ({ ...f, plan: e.target.value }))}
                  placeholder='default / free / standard / pro / enterprise / custom'
                  className='h-9'
                />
              </div>
              {RESOURCE_FIELDS.map((f) => (
                <div key={f.key}>
                  <label className='text-muted-foreground mb-1.5 block text-xs'>
                    {f.label}
                    <span className='ml-1 text-[10px]'>
                      {resourceDefaults
                        ? `（全局默认：${f.allowUnlimited ? fmtQuotaLabel(resourceDefaults[f.key]) : resourceDefaults[f.key]}）`
                        : ''}
                    </span>
                  </label>
                  <Input
                    type='number'
                    min={f.allowUnlimited ? -1 : 0}
                    step='1'
                    value={resourceForm[f.key]}
                    onChange={(e) => setResourceForm((form) => ({ ...form, [f.key]: e.target.value }))}
                    className='h-9'
                  />
                  <div className='text-muted-foreground mt-1 text-[10.5px]'>{f.hint}</div>
                </div>
              ))}
            </div>
            <div className='mt-3'>
              <label className='text-muted-foreground mb-1.5 block text-xs'>备注（仅管理员可见）</label>
              <Input
                value={resourceForm.note}
                onChange={(e) => setResourceForm((f) => ({ ...f, note: e.target.value }))}
                placeholder='例如：已购专业档 / 合作客户 / 临时提额'
                className='h-9'
                maxLength={500}
              />
            </div>
            <div className='mt-5 flex flex-wrap justify-between gap-2'>
              <Button variant='outline' size='sm' disabled={savingResource} onClick={() => void resetResources()}>
                恢复全局默认
              </Button>
              <div className='flex gap-2'>
                <Button variant='outline' size='sm' disabled={savingResource} onClick={() => setResourceTarget(null)}>
                  取消
                </Button>
                <Button size='sm' disabled={savingResource} onClick={() => void saveResources()}>
                  {savingResource ? '保存中…' : '保存配额'}
                </Button>
              </div>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}