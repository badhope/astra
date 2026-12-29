import { confirmAction } from '@/components/ui/confirm-host'
import { Boxes, Check, Copy, Download, Loader2, Plug, Share2, Sparkles, Trash2, Workflow } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'

import { copyToClipboard } from '@/lib/copy-to-clipboard'

import { agentJson } from './agent'
import type { AgentProject } from './projects'

interface MarketTemplate {
  id: string
  name: string
  category: string
  description: string
  problem: string
  requirements: string
  acceptance: string
  prompt: string
  steps: number
}

interface MarketSkill {
  id: string
  name: string
  description: string
  category: string
  category_label?: string
  installed: boolean
  content_preview: string
  source?: string
}

interface CommunitySkill extends MarketSkill {
  share_id: number
  author_name: string
  install_count: number
  owned: boolean
  updated_at: number
}

interface MarketData {
  workflows: { id: string; name: string; description: string; steps: number }[]
  connectors: { id: string; name: string; category: string; kind: string; description: string }[]
  skills: MarketSkill[]
  community_skills: CommunitySkill[]
  templates: MarketTemplate[]
}

interface OwnSkill {
  id: number
  name: string
  description: string
  source?: string
}

const SHARE_CATEGORIES = [
  { value: 'general', label: '通用' },
  { value: 'quality', label: '质量' },
  { value: 'docs', label: '文档' },
  { value: 'security', label: '安全' },
  { value: 'data', label: '数据' },
  { value: 'ops', label: '运维' },
  { value: 'research', label: '调研' },
  { value: 'frontend', label: '前端' },
  { value: 'backend', label: '后端' },
]

export function AgentMarketplacePanel({
  showToast,
  projects = [],
  activeProjectId = 0,
}: {
  showToast: (msg: string) => void
  projects?: AgentProject[]
  activeProjectId?: number
}) {
  const [data, setData] = useState<MarketData | null>(null)
  const [ownSkills, setOwnSkills] = useState<OwnSkill[]>([])
  const [loading, setLoading] = useState(false)
  const [installing, setInstalling] = useState('')
  const [shareOpen, setShareOpen] = useState(false)
  const [shareSkillId, setShareSkillId] = useState(0)
  const [shareCategory, setShareCategory] = useState('general')
  const [publishing, setPublishing] = useState(false)
  const [unpublishing, setUnpublishing] = useState(0)
  const [templateProjectId, setTemplateProjectId] = useState(activeProjectId)
  const [writingTemplate, setWritingTemplate] = useState('')
  const [copiedTemplate, setCopiedTemplate] = useState('')

  const projectsWithAccess = useMemo(
    () => projects.filter((p) => !p.access_role || !['viewer'].includes(p.access_role)),
    [projects],
  )

  useEffect(() => {
    if (activeProjectId && projectsWithAccess.some((p) => p.id === activeProjectId)) setTemplateProjectId(activeProjectId)
  }, [activeProjectId, projectsWithAccess])

  useEffect(() => {
    if (templateProjectId && !projectsWithAccess.some((p) => p.id === templateProjectId)) {
      setTemplateProjectId(projectsWithAccess[0]?.id || 0)
    }
  }, [projectsWithAccess, templateProjectId])

  const load = useCallback(async () => {
    setLoading(true)
    const [market, skills] = await Promise.all([
      agentJson<MarketData>('/api/astra/agent/marketplace'),
      agentJson<{ items?: OwnSkill[] }>('/api/astra/agent/skills'),
    ])
    if (market.ok && market.data) setData(market.data)
    else if (!market.ok) showToast(market.message || '读取市场目录失败')
    if (skills.ok && skills.data?.items) {
      const mine = skills.data.items.filter((s) => s.id > 0 && (s.source === 'user' || !s.source))
      setOwnSkills(mine)
      setShareSkillId((cur) => (mine.some((s) => s.id === cur) ? cur : (mine[0]?.id || 0)))
    }
    setLoading(false)
  }, [showToast])

  useEffect(() => { void load() }, [load])

  const install = async (id: string, community = false) => {
    if (installing) return
    setInstalling(id)
    const r = await agentJson(`/api/astra/agent/marketplace/skills/${id}/install`, { method: 'POST', body: JSON.stringify({}) })
    setInstalling('')
    if (!r.ok) { showToast(r.message || '安装失败'); return }
    showToast(community ? '社区技能已安装到你的技能库' : '技能已安装到你的技能库')
    void load()
  }

  const publish = async () => {
    if (publishing || !shareSkillId) return
    setPublishing(true)
    const r = await agentJson<CommunitySkill>('/api/astra/agent/marketplace/skills/publish', {
      method: 'POST',
      body: JSON.stringify({ skill_id: shareSkillId, category: shareCategory }),
    })
    setPublishing(false)
    if (!r.ok) { showToast(r.message || '分享失败'); return }
    showToast('已分享到技能市场，本次内容与参考文件已生成快照')
    setShareOpen(false)
    void load()
  }

  const unpublish = async (row: CommunitySkill) => {
    if (unpublishing) return
    if (!(await confirmAction({ title: '取消分享', description: `取消分享「${row.name}」？其他用户已安装的副本不会被删除，但市场中不再展示。`, confirmLabel: '取消分享' }))) return
    setUnpublishing(row.share_id)
    const r = await agentJson(`/api/astra/agent/marketplace/community-skills/${row.share_id}`, { method: 'DELETE' })
    setUnpublishing(0)
    if (!r.ok) { showToast(r.message || '取消分享失败'); return }
    showToast('已取消分享')
    void load()
  }

  const copyTemplate = async (tpl: MarketTemplate) => {
    const ok = await copyToClipboard(tpl.prompt)
    if (!ok) {
      showToast('复制失败，请展开「查看提示词与验收标准」后手动选择文案')
      return
    }
    setCopiedTemplate(tpl.id)
    window.setTimeout(() => setCopiedTemplate((cur) => (cur === tpl.id ? '' : cur)), 1800)
    showToast('已复制模板提示词，可直接粘贴到对话中发起任务')
  }

  const writeSpec = async (tpl: MarketTemplate) => {
    if (writingTemplate) return
    if (!templateProjectId) { showToast('请先选择要写入的项目'); return }
    setWritingTemplate(tpl.id)
    const r = await agentJson(`/api/astra/agent/projects/${templateProjectId}/specs`, {
      method: 'POST',
      body: JSON.stringify({
        title: tpl.name,
        problem: tpl.problem,
        requirements: tpl.requirements,
        acceptance: tpl.acceptance,
      }),
    })
    setWritingTemplate('')
    if (!r.ok) { showToast(r.message || '写入 Spec 失败'); return }
    showToast('已写入项目 Spec 草稿，可到「需求 Spec」页签补充后审批执行')
  }

  if (loading && !data) return <div className='flex items-center gap-2 py-6 text-[12px] text-muted-foreground'><Loader2 className='h-3.5 w-3.5 animate-spin' /> 加载市场目录…</div>
  if (!data) return null

  const templates = data.templates || []
  const community = data.community_skills || []

  return (
    <div className='space-y-5'>
      <section>
        <div className='mb-1 flex items-center gap-1.5 text-[12px] font-semibold'><Sparkles className='h-3.5 w-3.5' /> 行业模板</div>
        <div className='mb-2 text-[11px] leading-relaxed text-muted-foreground'>覆盖研发、排障、安全、数据、运维与调研场景。可复制提示词发起任务，或一键写入项目 Spec 走审批与验收流程。</div>
        {projectsWithAccess.length === 0 ? (
          <div className='mb-2.5 rounded-xl border border-dashed border-border/80 bg-muted/20 px-3 py-2 text-[11px] leading-relaxed text-muted-foreground'>
            还没有持久化项目：可直接「复制提示词」发起对话，或先在「项目工作区」新建项目，再回来一键写入 Spec。
          </div>
        ) : (
          <div className='mb-2.5 flex items-center gap-2 rounded-xl border border-border/70 bg-muted/20 px-2.5 py-2'>
            <span className='shrink-0 text-[11px] text-muted-foreground'>写入项目</span>
            <select
              value={templateProjectId}
              onChange={(e) => setTemplateProjectId(Number(e.target.value))}
              className='min-w-0 flex-1 rounded-lg border border-border bg-background px-2 py-1.5 text-[11.5px] outline-none'
            >
              <option value={0}>选择项目</option>
              {projectsWithAccess.map((p) => (
                <option key={p.id} value={p.id}>{p.name}</option>
              ))}
            </select>
          </div>
        )}
        <div className='grid gap-2 sm:grid-cols-2'>
          {templates.map((tpl) => (
            <div key={tpl.id} className='flex flex-col rounded-xl border border-border/80 p-3'>
              <div className='min-w-0'>
                <div className='text-[12.5px] font-semibold'>{tpl.name}</div>
                <div className='mt-0.5 flex flex-wrap items-center gap-1.5 text-[10.5px] text-muted-foreground'>
                  <span className='rounded bg-muted px-1.5 py-0.5'>{tpl.category}</span>
                  <span>约 {tpl.steps} 步</span>
                </div>
              </div>
              <div className='mt-1.5 text-[11.5px] leading-relaxed text-muted-foreground'>{tpl.description}</div>
              <details className='mt-2 text-[11px] text-muted-foreground'>
                <summary className='cursor-pointer select-none py-0.5 text-foreground/70'>查看提示词与验收标准</summary>
                <div className='mt-1.5 rounded-lg bg-muted/30 p-2 leading-relaxed'>
                  <div className='whitespace-pre-line'>{tpl.prompt}</div>
                </div>
              </details>
              <div className='mt-2.5 flex flex-wrap gap-1.5'>
                <button
                  type='button'
                  disabled={!templateProjectId || writingTemplate === tpl.id}
                  title={!templateProjectId ? '先在「项目工作区」新建项目并选择，或直接复制提示词发起对话' : ''}
                  onClick={() => void writeSpec(tpl)}
                  className='inline-flex min-h-9 items-center gap-1 rounded-lg bg-foreground px-3 py-2 text-[11px] font-medium text-background disabled:opacity-40'
                >
                  {writingTemplate === tpl.id ? <Loader2 className='h-3.5 w-3.5 animate-spin' /> : <Sparkles className='h-3.5 w-3.5' />}
                  写入 Spec
                </button>
                <button
                  type='button'
                  onClick={() => void copyTemplate(tpl)}
                  className='inline-flex min-h-9 items-center gap-1 rounded-lg border border-border px-3 py-2 text-[11px] hover:bg-muted/50'
                >
                  {copiedTemplate === tpl.id ? <Check className='h-3.5 w-3.5 text-emerald-600' /> : <Copy className='h-3.5 w-3.5' />}
                  {copiedTemplate === tpl.id ? '已复制' : '复制提示词'}
                </button>
              </div>
            </div>
          ))}
        </div>
      </section>

      <section>
        <div className='mb-1 flex items-center justify-between gap-2'>
          <div className='flex items-center gap-1.5 text-[12px] font-semibold'><Share2 className='h-3.5 w-3.5' /> 社区技能</div>
          <button
            type='button'
            onClick={() => setShareOpen((v) => !v)}
            className='inline-flex items-center gap-1 rounded-lg border border-border px-2.5 py-1.5 text-[11px] hover:bg-muted/50'
          >
            <Share2 className='h-3.5 w-3.5' /> {shareOpen ? '收起分享' : '分享我的技能'}
          </button>
        </div>
        <div className='mb-2 text-[11px] leading-relaxed text-muted-foreground'>用户主动分享的技能快照，安装后会写入你的技能库（含参考文件），安装量按用户去重统计。</div>

        {shareOpen && (
          <div className='mb-2.5 space-y-2 rounded-xl border border-border/80 bg-muted/20 p-3'>
            {ownSkills.length === 0 ? (
              <div className='text-[11.5px] text-muted-foreground'>你的技能库里还没有自建技能，请先到「技能」页签新建一条，再回来分享。</div>
            ) : (
              <>
                <div className='grid gap-2 sm:grid-cols-[minmax(0,1fr)_130px]'>
                  <div>
                    <label className='mb-1 block text-[10.5px] text-muted-foreground'>选择要分享的技能</label>
                    <select
                      value={shareSkillId}
                      onChange={(e) => setShareSkillId(Number(e.target.value))}
                      className='w-full rounded-lg border border-border bg-background px-2.5 py-2 text-[12px] outline-none'
                    >
                      {ownSkills.map((s) => (
                        <option key={s.id} value={s.id}>{s.name}</option>
                      ))}
                    </select>
                  </div>
                  <div>
                    <label className='mb-1 block text-[10.5px] text-muted-foreground'>分类</label>
                    <select
                      value={shareCategory}
                      onChange={(e) => setShareCategory(e.target.value)}
                      className='w-full rounded-lg border border-border bg-background px-2.5 py-2 text-[12px] outline-none'
                    >
                      {SHARE_CATEGORIES.map((c) => (
                        <option key={c.value} value={c.value}>{c.label}</option>
                      ))}
                    </select>
                  </div>
                </div>
                <div className='text-[10.5px] leading-relaxed text-muted-foreground'>发布后生成独立快照，技能名称全市场唯一；同名再次分享会更新市场版本，不会影响他人已安装的副本。</div>
                <div className='flex justify-end'>
                  <button
                    type='button'
                    disabled={!shareSkillId || publishing}
                    onClick={() => void publish()}
                    className='inline-flex items-center gap-1.5 rounded-lg bg-foreground px-3 py-1.5 text-[11.5px] font-medium text-background disabled:opacity-40'
                  >
                    {publishing ? <Loader2 className='h-3.5 w-3.5 animate-spin' /> : <Share2 className='h-3.5 w-3.5' />}
                    发布到技能市场
                  </button>
                </div>
              </>
            )}
          </div>
        )}

        {community.length === 0 ? (
          <div className='rounded-xl border border-dashed border-border px-3 py-4 text-center text-[11.5px] text-muted-foreground'>还没有人分享技能，欢迎发布第一条。</div>
        ) : (
          <div className='space-y-2'>
            {community.map((s) => (
              <div key={s.id} className='flex items-start justify-between gap-3 rounded-xl border border-border/80 p-3'>
                <div className='min-w-0'>
                  <div className='flex flex-wrap items-center gap-1.5 text-[12.5px] font-semibold'>
                    {s.name}
                    <span className='rounded bg-muted px-1.5 py-0.5 text-[10px] font-normal text-muted-foreground'>{s.category_label || s.category}</span>
                    {s.owned && <span className='rounded bg-emerald-50 px-1.5 py-0.5 text-[10px] font-normal text-emerald-700'>我分享的</span>}
                  </div>
                  <div className='mt-0.5 text-[10.5px] text-muted-foreground'>by {s.author_name || '匿名用户'} · 已安装 {s.install_count || 0} 次</div>
                  <div className='mt-1 text-[11.5px] leading-relaxed text-muted-foreground'>{s.description}</div>
                </div>
                <div className='flex shrink-0 flex-col items-end gap-1.5'>
                  <button
                    type='button'
                    disabled={!!installing || s.installed}
                    onClick={() => void install(s.id, true)}
                    className='inline-flex items-center gap-1 rounded-lg border border-border px-2.5 py-1.5 text-[11.5px] hover:bg-muted/50 disabled:opacity-50'
                  >
                    {installing === s.id ? <Loader2 className='h-3.5 w-3.5 animate-spin' /> : s.installed ? <Check className='h-3.5 w-3.5 text-emerald-600' /> : <Download className='h-3.5 w-3.5' />}
                    {s.installed ? '已安装' : '安装'}
                  </button>
                  {s.owned && (
                    <button
                      type='button'
                      disabled={unpublishing === s.share_id}
                      onClick={() => void unpublish(s)}
                      className='inline-flex items-center gap-1 rounded-lg border border-border px-2.5 py-1.5 text-[11px] text-muted-foreground hover:bg-muted/50 hover:text-red-600 disabled:opacity-50'
                    >
                      {unpublishing === s.share_id ? <Loader2 className='h-3.5 w-3.5 animate-spin' /> : <Trash2 className='h-3.5 w-3.5' />}
                      取消分享
                    </button>
                  )}
                </div>
              </div>
            ))}
          </div>
        )}
      </section>

      <section>
        <div className='mb-2 flex items-center gap-1.5 text-[12px] font-semibold'><Boxes className='h-3.5 w-3.5' /> 内置技能</div>
        <div className='space-y-2'>
          {data.skills.map((s) => (
            <div key={s.id} className='flex items-start justify-between gap-3 rounded-xl border border-border/80 p-3'>
              <div className='min-w-0'>
                <div className='flex items-center gap-1.5 text-[12.5px] font-semibold'>{s.name}<span className='rounded bg-muted px-1.5 py-0.5 text-[10px] font-normal text-muted-foreground'>{s.category_label || s.category}</span></div>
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