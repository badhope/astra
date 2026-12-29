import { Cpu, HardDrive, RefreshCw, Save, Server } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { api } from '@/lib/api'

function unwrap(res: any) {
  const body = res?.data ?? res
  return body?.data ?? body
}

function errMsg(e: any): string {
  return e?.response?.data?.message || e?.message || '请求失败'
}

type PolicyForm = {
  total_concurrency: string
  paid_concurrency: string
  free_concurrency: string
  max_active_per_user: string
  free_user_concurrency: string
  paid_user_concurrency: string
  free_daily_tasks: string
  paid_daily_tasks: string
  byok_daily_tasks: string
  max_projects_per_user: string
}

const POLICY_FIELDS: Array<{ key: keyof PolicyForm; label: string; hint: string; allowUnlimited?: boolean }> = [
  { key: 'total_concurrency', label: '全站总并发', hint: '同时运行的 Agent 任务总数；0 自动估算' },
  { key: 'paid_concurrency', label: '付费预留槽位', hint: '付费/BYOK 最多占用；0 跟随总并发' },
  { key: 'free_concurrency', label: '免费槽位上限', hint: '免费任务最多占用；0 自动折半' },
  { key: 'max_active_per_user', label: '每用户活跃上限', hint: '排队/运行/待审批合计默认值' },
  { key: 'free_user_concurrency', label: '免费用户并发', hint: '每用户同时 running 的免费任务数' },
  { key: 'paid_user_concurrency', label: '付费用户并发', hint: '每用户付费/BYOK 同时 running 数' },
  { key: 'free_daily_tasks', label: '免费每日任务', hint: '每日创建+追问额度；-1 不限', allowUnlimited: true },
  { key: 'paid_daily_tasks', label: '付费每日任务', hint: '每日创建+追问额度；-1 不限', allowUnlimited: true },
  { key: 'byok_daily_tasks', label: 'BYOK 每日任务', hint: '自带 Key 每日创建+追问；-1 不限', allowUnlimited: true },
  { key: 'max_projects_per_user', label: '每用户项目上限', hint: '个人项目默认上限；0 自动默认' },
]

function formFromPolicy(p: any): PolicyForm {
  const num = (v: any) => String(Number(v ?? 0))
  return {
    total_concurrency: num(p?.total_concurrency),
    paid_concurrency: num(p?.paid_concurrency),
    free_concurrency: num(p?.free_concurrency),
    max_active_per_user: num(p?.max_active_per_user),
    free_user_concurrency: num(p?.free_user_concurrency),
    paid_user_concurrency: num(p?.paid_user_concurrency),
    free_daily_tasks: num(p?.free_daily_tasks),
    paid_daily_tasks: num(p?.paid_daily_tasks),
    byok_daily_tasks: num(p?.byok_daily_tasks),
    max_projects_per_user: num(p?.max_projects_per_user),
  }
}

export function AgentResourcesCard() {
  const [data, setData] = useState<any | null>(null)
  const [form, setForm] = useState<PolicyForm>(formFromPolicy({}))
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState('')
  const [saving, setSaving] = useState(false)

  const load = useCallback(async (manual = false) => {
    try {
      const res = await api.get('/api/astra/admin/agent/resources')
      const d = unwrap(res)
      setData(d)
      setForm(formFromPolicy(d?.policy || {}))
      setLoadError('')
    } catch (e) {
      setLoadError(errMsg(e))
      if (manual) toast.error(`加载资源策略失败：${  errMsg(e)}`)
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  const save = async () => {
    const payload: any = {}
    for (const f of POLICY_FIELDS) {
      const raw = String(form[f.key]).trim()
      const n = raw === '' ? 0 : Number(raw)
      if (!Number.isFinite(n) || !Number.isInteger(n)) {
        toast.error(`${f.label} 请输入整数`)
        return
      }
      if (f.allowUnlimited ? n < -1 : n < 0) {
        toast.error(f.allowUnlimited ? `${f.label} 不能小于 -1` : `${f.label} 不能为负数`)
        return
      }
      payload[f.key] = n
    }
    setSaving(true)
    try {
      const res = await api.put('/api/astra/admin/agent/resources', payload)
      const body = res?.data ?? res
      if (body?.success === false) throw new Error(body.message || '保存失败')
      toast.success('资源策略已保存，新任务与队列调度立即生效')
      await load(true)
    } catch (e) {
      toast.error(errMsg(e))
    } finally {
      setSaving(false)
    }
  }

  const host = data?.host || {}
  const eff = data?.effective || {}
  const usage = data?.usage || {}
  const memPct = Number(host.memory_usage_percent || 0)
  const diskPct = Number(host.disk_usage_percent || 0)

  if (loadError) {
    return (
      <Card className='p-4'>
        <div className='flex items-center gap-2 text-sm font-medium'>
          <Server className='size-4' /> 服务器容量与全局资源策略
        </div>
        <div className='text-muted-foreground mt-2 text-xs'>
          当前账号无权查看或调整全局资源策略（需超级管理员）；单个用户的 Agent 资源配额可在「用户 → 资源」中维护。
          {loadError ? <span className='ml-1'>（{loadError}）</span> : null}
        </div>
      </Card>
    )
  }

  return (
    <Card className='p-4'>
      <div className='flex flex-wrap items-start justify-between gap-2'>
        <div>
          <div className='flex items-center gap-2 text-sm font-medium'>
            <Server className='size-4' /> 服务器容量与全局资源策略
          </div>
          <div className='text-muted-foreground mt-1 text-xs'>
            统一管理全站并发、每用户默认额度与宿主机容量；单个用户可在「用户 → 资源」中覆盖。
          </div>
        </div>
        <div className='flex gap-2'>
          <Button variant='outline' size='sm' onClick={() => void load(true)} disabled={loading}>
            {loading ? '加载中…' : <><RefreshCw className='size-3.5' /> 刷新</>}
          </Button>
          <Button size='sm' onClick={() => void save()} disabled={saving || loading}>
            <Save className='size-3.5' /> {saving ? '保存中…' : '保存策略'}
          </Button>
        </div>
      </div>

      <div className='mt-4 grid grid-cols-2 gap-3 lg:grid-cols-4'>
        <div className='rounded-lg border p-3'>
          <div className='text-muted-foreground flex items-center gap-1.5 text-xs'><Cpu className='size-3.5' /> CPU</div>
          <div className='mt-1 text-lg font-semibold tabular-nums'>{host.cpu_count ?? '—'} 核</div>
          <div className='text-muted-foreground text-[11px]'>并发容量按 CPU 与内存自动估算，可手动覆盖</div>
        </div>
        <div className='rounded-lg border p-3'>
          <div className='text-muted-foreground text-xs'>内存（已用 {memPct.toFixed(1)}%）</div>
          <div className='mt-1 text-lg font-semibold tabular-nums'>
            {Number(host.memory_available_mb || 0).toFixed(0)} / {Number(host.memory_total_mb || 0).toFixed(0)} MB
          </div>
          <div className='text-muted-foreground text-[11px]'>每个 Agent 任务按约 1.5GB 预算估算</div>
        </div>
        <div className='rounded-lg border p-3'>
          <div className='text-muted-foreground flex items-center gap-1.5 text-xs'><HardDrive className='size-3.5' /> 磁盘（已用 {diskPct.toFixed(1)}%）</div>
          <div className='mt-1 text-lg font-semibold tabular-nums'>
            {Number(host.disk_free_gb || 0).toFixed(1)} / {Number(host.disk_total_gb || 0).toFixed(1)} GB
          </div>
          <div className='text-muted-foreground text-[11px]'>工作区、任务产物与日志共用根分区</div>
        </div>
        <div className='rounded-lg border p-3'>
          <div className='text-muted-foreground text-xs'>当前并发占用</div>
          <div className='mt-1 text-lg font-semibold tabular-nums'>
            {Number(usage.running || 0)} / {Number(eff.total_concurrency || 0)}
          </div>
          <div className='text-muted-foreground text-[11px]'>
            付费槽 {eff.paid_concurrency ?? '—'} · 免费槽 {eff.free_concurrency ?? '—'} · 排队 {Number(usage.queued || 0)}
          </div>
        </div>
      </div>

      <div className='mt-4 grid gap-3 sm:grid-cols-2 xl:grid-cols-5'>
        {POLICY_FIELDS.map((f) => (
          <div key={f.key}>
            <label className='text-muted-foreground mb-1.5 block text-xs'>
              {f.label}
              <span className='ml-1 text-[10px]'>（生效：{f.allowUnlimited ? (Number(eff[f.key]) <= 0 ? '不限' : eff[f.key]) : eff[f.key] ?? '—'}）</span>
            </label>
            <Input
              type='number'
              min={f.allowUnlimited ? -1 : 0}
              step='1'
              value={form[f.key]}
              onChange={(e) => setForm((old) => ({ ...old, [f.key]: e.target.value }))}
              className='h-9'
            />
            <div className='text-muted-foreground mt-1 text-[10.5px]'>{f.hint}</div>
          </div>
        ))}
      </div>

      <div className='text-muted-foreground mt-3 text-[11px] leading-relaxed'>
        规则：0 表示继承环境变量/自动默认；每日额度 -1 表示不限制。修改后立即作用于新任务创建与队列领取，
        运行中的任务不会被中断。用户级覆盖入口：上方「用户」页 → 操作列「资源」。
      </div>
    </Card>
  )
}