import { Bot, Copy, Loader2, Plus, RefreshCw, Trash2 } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'

import { copyToClipboard } from '@/lib/copy-to-clipboard'

import { agentJson } from './agent'
import type { AgentProject } from './projects'

interface InboundChannel {
  id: number
  name: string
  platform: string
  token: string
  has_secret: boolean
  model: string
  group: string
  permission_mode: string
  goal_mode: boolean
  enabled: boolean
  project_id: number
  task_count: number
  last_used_at: number
  endpoint: string
}

export function AgentInboundPanel({ projects, activeProjectId, showToast }: {
  projects: AgentProject[]
  activeProjectId: number
  showToast: (msg: string) => void
}) {
  const [items, setItems] = useState<InboundChannel[]>([])
  const [loading, setLoading] = useState(false)
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [name, setName] = useState('')
  const [platform, setPlatform] = useState('feishu')
  const [model, setModel] = useState('')
  const [group, setGroup] = useState('free')
  const [secret, setSecret] = useState('')
  const [projectId, setProjectId] = useState(activeProjectId || 0)
  const [goalMode, setGoalMode] = useState(false)

  const load = useCallback(async () => {
    setLoading(true)
    const r = await agentJson<InboundChannel[]>('/api/astra/agent/inbound-channels')
    if (r.ok && Array.isArray(r.data)) setItems(r.data)
    else if (!r.ok) showToast(r.message || '读取入站通道失败')
    setLoading(false)
  }, [showToast])

  useEffect(() => { void load() }, [load])
  useEffect(() => { if (activeProjectId) setProjectId(activeProjectId) }, [activeProjectId])

  const submit = async () => {
    if (!name.trim() || !model.trim() || !group.trim() || busy) return
    setBusy(true)
    const r = await agentJson<InboundChannel>('/api/astra/agent/inbound-channels', {
      method: 'POST',
      body: JSON.stringify({ name, platform, model, group, secret, project_id: projectId, goal_mode: goalMode }),
    })
    setBusy(false)
    if (!r.ok) { showToast(r.message || '创建失败'); return }
    setName(''); setSecret(''); setOpen(false)
    showToast('入站通道已创建，可复制回调地址到对应平台')
    void load()
  }

  const rotate = async (id: number) => {
    const r = await agentJson(`/api/astra/agent/inbound-channels/${id}/rotate-token`, { method: 'POST', body: JSON.stringify({}) })
    if (!r.ok) { showToast(r.message || '轮换失败'); return }
    showToast('回调令牌已轮换，旧地址立即失效')
    void load()
  }

  const toggle = async (ch: InboundChannel) => {
    const r = await agentJson(`/api/astra/agent/inbound-channels/${ch.id}`, { method: 'PUT', body: JSON.stringify({ enabled: !ch.enabled }) })
    if (!r.ok) { showToast(r.message || '更新失败'); return }
    void load()
  }

  const remove = async (id: number) => {
    const r = await agentJson(`/api/astra/agent/inbound-channels/${id}`, { method: 'DELETE' })
    if (!r.ok) { showToast(r.message || '删除失败'); return }
    showToast('入站通道已删除')
    void load()
  }

  const copy = async (text: string) => {
    const ok = await copyToClipboard(text)
    showToast(ok ? '已复制回调地址' : '复制失败，请手动复制')
  }

  return (
    <div className='space-y-3'>
      <div className='flex items-center justify-between gap-2'>
        <div className='text-[11.5px] leading-relaxed text-muted-foreground'>飞书 / 企微 / 钉钉群机器人或通用 Webhook 发消息即可触发 Agent 任务。一个通道绑定一个项目、模型与权限模式。</div>
        <button type='button' onClick={() => setOpen((v) => !v)} className='inline-flex shrink-0 items-center gap-1 rounded-lg border border-border px-2.5 py-1.5 text-[12px] hover:bg-muted/50'>
          <Plus className='h-3.5 w-3.5' /> 新建通道
        </button>
      </div>

      {open && (
        <div className='space-y-2 rounded-xl border border-border/80 bg-muted/20 p-3'>
          <input value={name} onChange={(e) => setName(e.target.value)} placeholder='通道名称，如：飞书研发群' className='w-full rounded-lg border border-border bg-background px-2.5 py-2 text-[12px] outline-none focus:border-foreground' />
          <div className='grid grid-cols-2 gap-2'>
            <select value={platform} onChange={(e) => setPlatform(e.target.value)} className='rounded-lg border border-border bg-background px-2 py-2 text-[12px] outline-none'>
              <option value='feishu'>飞书</option>
              <option value='wecom'>企业微信</option>
              <option value='dingtalk'>钉钉</option>
              <option value='generic'>通用 Webhook</option>
            </select>
            <select value={projectId} onChange={(e) => setProjectId(Number(e.target.value))} className='rounded-lg border border-border bg-background px-2 py-2 text-[12px] outline-none'>
              <option value={0}>不绑定项目（一次性任务）</option>
              {projects.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
            </select>
          </div>
          <div className='grid grid-cols-2 gap-2'>
            <input value={model} onChange={(e) => setModel(e.target.value)} placeholder='模型名，如 gpt-6.3-astra-A6' className='rounded-lg border border-border bg-background px-2.5 py-2 text-[12px] outline-none' />
            <input value={group} onChange={(e) => setGroup(e.target.value)} placeholder='分组，如 free' className='rounded-lg border border-border bg-background px-2.5 py-2 text-[12px] outline-none' />
          </div>
          <input value={secret} onChange={(e) => setSecret(e.target.value)} placeholder='验签密钥（可选；飞书 verification token / 钉钉签名密钥）' className='w-full rounded-lg border border-border bg-background px-2.5 py-2 text-[12px] outline-none' />
          <label className='flex items-center gap-2 text-[11.5px] text-muted-foreground'>
            <input type='checkbox' checked={goalMode} onChange={(e) => setGoalMode(e.target.checked)} /> 开启 Goal 模式（消息内容作为目标并走验收流程）
          </label>
          <div className='flex justify-end gap-2'>
            <button type='button' onClick={() => setOpen(false)} className='rounded-lg border border-border px-3 py-1.5 text-[12px]'>取消</button>
            <button type='button' disabled={!name.trim() || !model.trim() || !group.trim() || busy} onClick={() => void submit()} className='inline-flex items-center gap-1.5 rounded-lg bg-foreground px-3.5 py-1.5 text-[12px] font-medium text-background disabled:opacity-40'>
              {busy ? <Loader2 className='h-3.5 w-3.5 animate-spin' /> : <Plus className='h-3.5 w-3.5' />} 创建通道
            </button>
          </div>
        </div>
      )}

      {loading && <div className='flex items-center gap-2 py-4 text-[12px] text-muted-foreground'><Loader2 className='h-3.5 w-3.5 animate-spin' /> 加载中…</div>}
      {!loading && items.length === 0 && (
        <div className='rounded-xl border border-dashed border-border px-4 py-6 text-center text-[12px] text-muted-foreground'>
          <Bot className='mx-auto mb-2 h-5 w-5' />
          还没有入站通道。创建后把回调地址配置到机器人或 Webhook 即可远程派任务。
        </div>
      )}
      {items.map((ch) => (
        <div key={ch.id} className='rounded-xl border border-border/80 p-3'>
          <div className='flex items-start justify-between gap-2'>
            <div className='min-w-0'>
              <div className='flex items-center gap-1.5 text-[13px] font-semibold'><Bot className='h-3.5 w-3.5' /> {ch.name}</div>
              <div className='mt-0.5 text-[10.5px] text-muted-foreground'>{ch.platform} · {ch.model} / {ch.group} · {ch.permission_mode}{ch.goal_mode ? ' · Goal' : ''} · 已触发 {ch.task_count} 次</div>
            </div>
            <div className='flex shrink-0 items-center gap-1'>
              <button type='button' onClick={() => void toggle(ch)} className={`rounded-md border border-border px-1.5 py-1 text-[10.5px] ${ch.enabled ? 'text-emerald-600' : 'text-muted-foreground'}`}>{ch.enabled ? '已启用' : '已停用'}</button>
              <button type='button' title='轮换令牌' onClick={() => void rotate(ch.id)} className='rounded-md border border-border p-1.5 hover:bg-muted/50'><RefreshCw className='h-3.5 w-3.5' /></button>
              <button type='button' title='删除' onClick={() => void remove(ch.id)} className='rounded-md border border-border p-1.5 text-red-500 hover:bg-muted/50'><Trash2 className='h-3.5 w-3.5' /></button>
            </div>
          </div>
          <div className='mt-2 flex items-center gap-1 rounded-lg bg-muted/40 px-2 py-1.5'>
            <code className='min-w-0 flex-1 break-all font-mono text-[10.5px]'>{typeof window !== 'undefined' ? window.location.origin : ''}{ch.endpoint}</code>
            <button type='button' onClick={() => void copy(`${typeof window !== 'undefined' ? window.location.origin : ''}${ch.endpoint}`)} className='inline-flex shrink-0 items-center gap-1 rounded border border-border px-1.5 py-0.5 text-[10.5px] hover:bg-muted/60'><Copy className='h-3 w-3' />复制</button>
          </div>
          {ch.has_secret && <div className='mt-1 text-[10.5px] text-muted-foreground'>已配置验签密钥（不回显）</div>}
        </div>
      ))}
    </div>
  )
}
