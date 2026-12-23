import { Boxes, Check, Download, Loader2, Plug, Workflow } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'

import { agentJson } from './agent'

interface MarketData {
  workflows: { id: string; name: string; description: string; steps: number }[]
  connectors: { id: string; name: string; category: string; kind: string; description: string }[]
  skills: { id: string; name: string; description: string; category: string; installed: boolean; content_preview: string }[]
}

export function AgentMarketplacePanel({ showToast }: { showToast: (msg: string) => void }) {
  const [data, setData] = useState<MarketData | null>(null)
  const [loading, setLoading] = useState(false)
  const [installing, setInstalling] = useState('')

  const load = useCallback(async () => {
    setLoading(true)
    const r = await agentJson<MarketData>('/api/xj/agent/marketplace')
    if (r.ok && r.data) setData(r.data)
    else if (!r.ok) showToast(r.message || '读取市场目录失败')
    setLoading(false)
  }, [showToast])

  useEffect(() => { void load() }, [load])

  const install = async (id: string) => {
    if (installing) return
    setInstalling(id)
    const r = await agentJson(`/api/xj/agent/marketplace/skills/${id}/install`, { method: 'POST', body: JSON.stringify({}) })
    setInstalling('')
    if (!r.ok) { showToast(r.message || '安装失败'); return }
    showToast('技能已安装到你的技能库')
    void load()
  }

  if (loading && !data) return <div className='flex items-center gap-2 py-6 text-[12px] text-muted-foreground'><Loader2 className='h-3.5 w-3.5 animate-spin' /> 加载市场目录…</div>
  if (!data) return null

  return (
    <div className='space-y-4'>
      <section>
        <div className='mb-2 flex items-center gap-1.5 text-[12px] font-semibold'><Boxes className='h-3.5 w-3.5' /> 技能市场</div>
        <div className='space-y-2'>
          {data.skills.map((s) => (
            <div key={s.id} className='flex items-start justify-between gap-3 rounded-xl border border-border/80 p-3'>
              <div className='min-w-0'>
                <div className='flex items-center gap-1.5 text-[12.5px] font-semibold'>{s.name}<span className='rounded bg-muted px-1.5 py-0.5 text-[10px] font-normal text-muted-foreground'>{s.category}</span></div>
                <div className='mt-1 text-[11.5px] leading-relaxed text-muted-foreground'>{s.description}</div>
              </div>
              <button type='button' disabled={!!installing || s.installed} onClick={() => void install(s.id)} className='inline-flex shrink-0 items-center gap-1 rounded-lg border border-border px-2.5 py-1.5 text-[11.5px] hover:bg-muted/50 disabled:opacity-50'>
                {installing === s.id ? <Loader2 className='h-3.5 w-3.5 animate-spin' /> : s.installed ? <Check className='h-3.5 w-3.5 text-emerald-600' /> : <Download className='h-3.5 w-3.5' />}
                {s.installed ? '已安装' : '安装'}
              </button>
            </div>
          ))}
        </div>
      </section>

      <section>
        <div className='mb-2 flex items-center gap-1.5 text-[12px] font-semibold'><Workflow className='h-3.5 w-3.5' /> 内置工作流</div>
        <div className='grid gap-2 sm:grid-cols-3'>
          {data.workflows.map((w) => (
            <div key={w.id} className='rounded-xl border border-border/80 p-3'>
              <div className='text-[12.5px] font-semibold'>{w.name}</div>
              <div className='mt-1 text-[11px] leading-relaxed text-muted-foreground'>{w.description}</div>
              <code className='mt-1.5 inline-block rounded bg-muted/60 px-1.5 py-0.5 text-[10.5px]'>{w.id}</code>
            </div>
          ))}
        </div>
      </section>

      <section>
        <div className='mb-2 flex items-center gap-1.5 text-[12px] font-semibold'><Plug className='h-3.5 w-3.5' /> 连接器目录</div>
        <div className='grid gap-2 sm:grid-cols-2'>
          {data.connectors.map((c) => (
            <div key={c.id} className='rounded-xl border border-border/80 p-2.5'>
              <div className='flex items-center gap-1.5 text-[12px] font-semibold'>{c.name}<span className='rounded bg-muted px-1.5 py-0.5 text-[10px] font-normal text-muted-foreground'>{c.category}</span></div>
              <div className='mt-1 text-[11px] leading-relaxed text-muted-foreground'>{c.description}</div>
            </div>
          ))}
        </div>
      </section>
    </div>
  )
}
