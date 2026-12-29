import { Activity, Gauge } from 'lucide-react'
import { useEffect, useState } from 'react'

import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { api } from '@/lib/api'

function unwrap(res: any) {
  const body = res?.data ?? res
  return body?.data ?? body
}

function quotaText(v: any) {
  const n = Number(v ?? 0)
  return n <= 0 ? '不限' : String(n)
}

export function AgentQuotaCard() {
  const [data, setData] = useState<any | null>(null)

  useEffect(() => {
    api.get('/api/astra/agent/quota')
      .then((res) => setData(unwrap(res)))
      .catch(() => setData(null))
  }, [])

  if (!data) return null
  const limits = data.limits || {}
  const usage = data.usage || {}

  return (
    <Card className='rounded-2xl gap-0 overflow-hidden py-0 shadow-sm'>
      <CardHeader className='border-b p-4 !pb-4'>
        <CardTitle className='flex items-center gap-2 text-base'>
          <Gauge className='size-4' /> Agent 资源额度
        </CardTitle>
        <p className='text-muted-foreground text-xs'>
          当前资源档位：{limits.plan || 'default'}。额度由管理员按套餐/资源档位分配，新任务和队列调度立即按此生效。
        </p>
      </CardHeader>
      <CardContent className='grid gap-3 p-4 sm:grid-cols-2 lg:grid-cols-4'>
        <div className='rounded-xl border p-3'>
          <div className='text-muted-foreground flex items-center gap-1.5 text-xs'>
            <Activity className='size-3.5' /> 活跃任务
          </div>
          <div className='mt-1.5 text-xl font-semibold tabular-nums'>
            {Number(usage.active_tasks || 0)} / {Number(limits.max_active_tasks) < 0 ? '不限' : Number(limits.max_active_tasks || 0)}
          </div>
          <div className='text-muted-foreground mt-1 text-[11px]'>
            运行 {Number(usage.running_tasks || 0)} · 排队 {Number(usage.queued_tasks || 0)} · 待审批 {Number(usage.waiting_approval || 0)}
          </div>
        </div>
        <div className='rounded-xl border p-3'>
          <div className='text-muted-foreground text-xs'>同时运行并发</div>
          <div className='mt-1.5 text-xl font-semibold tabular-nums'>
            免费 {Number(limits.free_running) < 0 ? '不限' : Number(limits.free_running || 0)} · 付费 {Number(limits.paid_running) < 0 ? '不限' : Number(limits.paid_running || 0)}
          </div>
          <div className='text-muted-foreground mt-1 text-[11px]'>每个任务独立沙箱运行，达到并发后自动排队</div>
        </div>
        <div className='rounded-xl border p-3'>
          <div className='text-muted-foreground text-xs'>今日已用 / 每日额度</div>
          <div className='mt-1.5 text-xl font-semibold tabular-nums'>
            {Number(usage.today_total || 0)} 次
          </div>
          <div className='text-muted-foreground mt-1 text-[11px]'>
            创建 {Number(usage.today_tasks || 0)} · 追问 {Number(usage.today_followups || 0)}；
            免费 {quotaText(limits.free_daily_tasks)} / 付费 {quotaText(limits.paid_daily_tasks)} / BYOK {quotaText(limits.byok_daily_tasks)}
          </div>
        </div>
        <div className='rounded-xl border p-3'>
          <div className='text-muted-foreground text-xs'>个人项目</div>
          <div className='mt-1.5 text-xl font-semibold tabular-nums'>
            {Number(usage.projects || 0)} / {Number(limits.max_projects) < 0 ? '不限' : Number(limits.max_projects || 0)}
          </div>
          <div className='text-muted-foreground mt-1 text-[11px]'>额度按北京时间零点重置；需要更高配额请联系管理员调整资源档位</div>
        </div>
      </CardContent>
    </Card>
  )
}