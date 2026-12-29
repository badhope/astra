import { openExternalUrl } from '@/lib/open-external-url'
import {
  AlertTriangle,
  Bell,
  CheckCircle2,
  ExternalLink,
  FlaskConical,
  Loader2,
  Pencil,
  Plus,
  RefreshCw,
  Save,
  ShieldCheck,
  Trash2,
  Webhook,
  X,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { api } from '@/lib/api'

function unwrap(res: any) {
  const body = res?.data ?? res
  return body?.data ?? body
}

function errMsg(e: any): string {
  return e?.response?.data?.message || e?.message || '请求失败'
}

function fmtTime(sec?: number) {
  if (!sec) return '—'
  const d = new Date(sec * 1000)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}

type Pair = { k: string; v: string }
const MASK = '••••••'

function mapToPairs(m?: Record<string, string> | null): Pair[] {
  const entries = Object.entries(m || {})
  if (!entries.length) return [{ k: '', v: '' }]
  return entries.map(([k, v]) => ({ k, v: v || '' }))
}

function pairsToMap(rows: Pair[]): Record<string, string> {
  const out: Record<string, string> = {}
  for (const row of rows) {
    const k = row.k.trim()
    if (k) out[k] = row.v
  }
  return out
}

function PairEditor(props: {
  label: string
  hint?: string
  rows: Pair[]
  onChange: (rows: Pair[]) => void
  keyPlaceholder?: string
  valuePlaceholder?: string
}) {
  const update = (idx: number, patch: Partial<Pair>) => {
    props.onChange(props.rows.map((r, i) => (i === idx ? { ...r, ...patch } : r)))
  }
  return (
    <div className='space-y-2'>
      <div>
        <div className='text-xs font-medium'>{props.label}</div>
        {props.hint ? <div className='text-muted-foreground mt-0.5 text-[11px]'>{props.hint}</div> : null}
      </div>
      <div className='space-y-1.5'>
        {props.rows.map((row, idx) => (
          <div key={idx} className='flex items-center gap-1.5'>
            <Input
              value={row.k}
              onChange={(e) => update(idx, { k: e.target.value })}
              placeholder={props.keyPlaceholder || '名称'}
              className='h-8 min-w-0 flex-1 font-mono text-xs'
            />
            <Input
              value={row.v}
              onChange={(e) => update(idx, { v: e.target.value })}
              placeholder={props.valuePlaceholder || '值'}
              className='h-8 min-w-0 flex-[1.4] font-mono text-xs'
            />
            <Button
              type='button'
              variant='ghost'
              size='icon-sm'
              onClick={() => {
                const next = props.rows.filter((_, i) => i !== idx)
                props.onChange(next.length ? next : [{ k: '', v: '' }])
              }}
              aria-label='移除'
            >
              <X />
            </Button>
          </div>
        ))}
      </div>
      <Button
        type='button'
        variant='outline'
        size='sm'
        onClick={() => props.onChange([...props.rows, { k: '', v: '' }])}
      >
        <Plus /> 添加一项
      </Button>
    </div>
  )
}

type OAuthForm = {
  authorization_url: string
  token_url: string
  discovery_url: string
  redirect_uri: string
  client_id: string
  client_secret: string
  scope: string
  refresh_token: string
  grant_type: string
}

const EMPTY_OAUTH: OAuthForm = {
  authorization_url: '',
  token_url: '',
  discovery_url: '',
  redirect_uri: '',
  client_id: '',
  client_secret: '',
  scope: '',
  refresh_token: '',
  grant_type: '',
}

type MCPForm = {
  name: string
  enabled: boolean
  transport: 'http' | 'stdio'
  url: string
  command: string
  argsText: string
  envRows: Pair[]
  headerRows: Pair[]
  oauthEnabled: boolean
  oauth: OAuthForm
}

const EMPTY_MCP: MCPForm = {
  name: '',
  enabled: true,
  transport: 'http',
  url: '',
  command: '',
  argsText: '',
  envRows: [{ k: '', v: '' }],
  headerRows: [{ k: '', v: '' }],
  oauthEnabled: false,
  oauth: { ...EMPTY_OAUTH },
}

function formFromServer(srv: any): MCPForm {
  return {
    name: srv?.name || '',
    enabled: srv?.enabled !== false,
    transport: srv?.command ? 'stdio' : 'http',
    url: srv?.url || '',
    command: srv?.command || '',
    argsText: Array.isArray(srv?.args) ? srv.args.join('\n') : '',
    envRows: mapToPairs(srv?.env),
    headerRows: mapToPairs(srv?.headers),
    oauthEnabled: !!srv?.oauth,
    oauth: { ...EMPTY_OAUTH, ...srv?.oauth },
  }
}

function Badge(props: { tone: 'green' | 'red' | 'amber' | 'gray' | 'blue'; children: any }) {
  const map: Record<string, string> = {
    green: 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400',
    red: 'bg-red-500/10 text-red-600 dark:text-red-400',
    amber: 'bg-amber-500/10 text-amber-600 dark:text-amber-400',
    blue: 'bg-sky-500/10 text-sky-600 dark:text-sky-400',
    gray: 'bg-muted text-muted-foreground',
  }
  return (
    <span className={`inline-flex shrink-0 items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium ${map[props.tone]}`}>
      {props.children}
    </span>
  )
}

// ---------------------------------------------------------------------------
// MCP 服务管理
// ---------------------------------------------------------------------------
export function AgentIntegrationsTab() {
  const [servers, setServers] = useState<any[]>([])
  const [channels, setChannels] = useState<any[]>([])
  const [envChannelCount, setEnvChannelCount] = useState(0)
  const [loading, setLoading] = useState(true)
  const [reloading, setReloading] = useState(false)

  const [mcpEditing, setMcpEditing] = useState(false)
  const [mcpEditName, setMcpEditName] = useState<string | null>(null)
  const [mcpForm, setMcpForm] = useState<MCPForm>({ ...EMPTY_MCP })
  const [mcpSaving, setMcpSaving] = useState(false)
  const [mcpBusy, setMcpBusy] = useState<Record<string, boolean>>({})
  const [mcpTestResult, setMcpTestResult] = useState<Record<string, { ok: boolean; text: string }>>({})

  const [chEditing, setChEditing] = useState(false)
  const [chEditId, setChEditId] = useState<number | null>(null)
  const [chForm, setChForm] = useState({ name: '', type: 'webhook', url: '', secret: '', enabled: true })
  const [chSaving, setChSaving] = useState(false)
  const [chBusy, setChBusy] = useState<Record<number, boolean>>({})
  const [chTestResult, setChTestResult] = useState<Record<number, { ok: boolean; text: string }>>({})

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const [srvRes, chRes] = await Promise.all([
        api.get('/api/astra/admin/agent/mcp/servers'),
        api.get('/api/astra/admin/agent/notify-channels'),
      ])
      const srvData = unwrap(srvRes)
      setServers(Array.isArray(srvData?.items) ? srvData.items : [])
      const chData = unwrap(chRes)
      setChannels(Array.isArray(chData?.items) ? chData.items : [])
      setEnvChannelCount(Number(chData?.env_count) || 0)
    } catch (e) {
      toast.error(`加载集成配置失败：${  errMsg(e)}`)
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  const enabledCount = useMemo(() => servers.filter((s) => s.enabled).length, [servers])
  const toolCount = useMemo(() => servers.reduce((acc, s) => acc + (Number(s.tools_count) || 0), 0), [servers])

  const openNewMCP = () => {
    setMcpEditName(null)
    setMcpForm({ ...EMPTY_MCP, oauth: { ...EMPTY_OAUTH }, envRows: [{ k: '', v: '' }], headerRows: [{ k: '', v: '' }] })
    setMcpEditing(true)
  }

  const openEditMCP = (srv: any) => {
    setMcpEditName(srv?.name || null)
    setMcpForm(formFromServer(srv))
    setMcpEditing(true)
  }

  const saveMCP = async () => {
    const name = mcpForm.name.trim()
    if (!/^[A-Za-z0-9][A-Za-z0-9._-]{0,39}$/.test(name)) {
      toast.error('服务名称只能使用 1-40 位字母、数字、点、下划线或短横线，且以字母或数字开头')
      return
    }
    if (mcpForm.transport === 'http' && !mcpForm.url.trim()) {
      toast.error('请填写 HTTP 服务地址')
      return
    }
    if (mcpForm.transport === 'stdio' && !mcpForm.command.trim()) {
      toast.error('请填写 stdio 启动命令')
      return
    }
    const oauth = mcpForm.transport === 'http' && mcpForm.oauthEnabled ? {
      authorization_url: mcpForm.oauth.authorization_url.trim(),
      token_url: mcpForm.oauth.token_url.trim(),
      discovery_url: mcpForm.oauth.discovery_url.trim(),
      redirect_uri: mcpForm.oauth.redirect_uri.trim(),
      client_id: mcpForm.oauth.client_id.trim(),
      client_secret: mcpForm.oauth.client_secret.trim(),
      scope: mcpForm.oauth.scope.trim(),
      refresh_token: mcpForm.oauth.refresh_token.trim(),
      grant_type: mcpForm.oauth.grant_type.trim(),
    } : null
    const body = {
      name,
      enabled: mcpForm.enabled,
      url: mcpForm.transport === 'http' ? mcpForm.url.trim() : '',
      command: mcpForm.transport === 'stdio' ? mcpForm.command.trim() : '',
      args: mcpForm.transport === 'stdio'
        ? mcpForm.argsText.split('\n').map((x) => x.trim()).filter(Boolean)
        : [],
      env: mcpForm.transport === 'stdio' ? pairsToMap(mcpForm.envRows) : {},
      headers: mcpForm.transport === 'http' ? pairsToMap(mcpForm.headerRows) : {},
      oauth,
    }
    setMcpSaving(true)
    try {
      const res = await api.post('/api/astra/admin/agent/mcp/servers', body)
      const data = unwrap(res)
      if (Array.isArray(data?.items)) setServers(data.items)
      toast.success(mcpEditName ? 'MCP 配置已更新并重载' : 'MCP 服务已添加并重载')
      setMcpEditing(false)
    } catch (e) {
      toast.error(`保存 MCP 配置失败：${  errMsg(e)}`)
    } finally {
      setMcpSaving(false)
    }
  }

  const deleteMCP = async (srv: any) => {
    if (!window.confirm(`确认删除 MCP 服务「${srv.name}」？删除后相关工具会立即下线。`)) return
    setMcpBusy((prev) => ({ ...prev, [srv.name]: true }))
    try {
      const res = await api.delete(`/api/astra/admin/agent/mcp/servers/${encodeURIComponent(srv.name)}`)
      const data = unwrap(res)
      if (Array.isArray(data?.items)) setServers(data.items)
      toast.success('MCP 服务已删除并重载')
    } catch (e) {
      toast.error(`删除失败：${  errMsg(e)}`)
    } finally {
      setMcpBusy((prev) => ({ ...prev, [srv.name]: false }))
    }
  }

  const testMCP = async (srv: any) => {
    setMcpBusy((prev) => ({ ...prev, [srv.name]: true }))
    try {
      const res = await api.post(`/api/astra/admin/agent/mcp/servers/${encodeURIComponent(srv.name)}/test`)
      const d = unwrap(res)
      if (d?.ok) {
        const text = `连接成功，发现 ${Number(d.tool_count) || 0} 个工具`
        setMcpTestResult((prev) => ({ ...prev, [srv.name]: { ok: true, text } }))
        toast.success(text)
      } else {
        const text = String(d?.error || '连接失败')
        setMcpTestResult((prev) => ({ ...prev, [srv.name]: { ok: false, text } }))
        toast.error(`MCP 连接测试失败：${  text}`)
      }
    } catch (e) {
      const text = errMsg(e)
      setMcpTestResult((prev) => ({ ...prev, [srv.name]: { ok: false, text } }))
      toast.error(`MCP 连接测试失败：${  text}`)
    } finally {
      setMcpBusy((prev) => ({ ...prev, [srv.name]: false }))
    }
  }

  const startOAuth = async (srv: any) => {
    setMcpBusy((prev) => ({ ...prev, [srv.name]: true }))
    try {
      const res = await api.post(`/api/astra/admin/agent/mcp/${encodeURIComponent(srv.name)}/oauth/start`)
      const d = unwrap(res)
      const url = d?.authorize_url || d?.url
      if (!url) {
        toast.error('未获取到授权链接，请检查 OAuth 配置')
        return
      }
      if (!openExternalUrl(url)) {
        toast.error('授权链接无效，请检查 OAuth 配置')
        return
      }
      toast.success('已打开授权页面，完成后回到这里刷新状态')
    } catch (e) {
      toast.error(`发起 OAuth 授权失败：${  errMsg(e)}`)
    } finally {
      setMcpBusy((prev) => ({ ...prev, [srv.name]: false }))
    }
  }

  const reloadMCP = async () => {
    setReloading(true)
    try {
      const res = await api.post('/api/astra/admin/agent/mcp/reload')
      const data = unwrap(res)
      if (Array.isArray(data?.items)) setServers(data.items)
      toast.success(`已重载：${Number(data?.servers) || 0} 个服务、${Number(data?.tools) || 0} 个工具`)
    } catch (e) {
      toast.error(`重载失败：${  errMsg(e)}`)
    } finally {
      setReloading(false)
    }
  }

  const openNewChannel = () => {
    setChEditId(null)
    setChForm({ name: '', type: 'webhook', url: '', secret: '', enabled: true })
    setChEditing(true)
  }

  const openEditChannel = (ch: any) => {
    setChEditId(Number(ch?.id) || null)
    setChForm({
      name: ch?.name || '',
      type: ch?.type || 'webhook',
      url: ch?.url || '',
      secret: ch?.has_secret ? MASK : '',
      enabled: ch?.enabled !== false,
    })
    setChEditing(true)
  }

  const saveChannel = async () => {
    if (!chForm.url.trim()) {
      toast.error(chForm.type === 'email' ? '请填写收件人邮箱' : '请填写通知地址')
      return
    }
    setChSaving(true)
    try {
      const res = await api.post('/api/astra/admin/agent/notify-channels', {
        id: chEditId || 0,
        name: chForm.name.trim(),
        type: chForm.type,
        url: chForm.url.trim(),
        secret: chForm.secret.trim(),
        enabled: chForm.enabled,
      })
      const data = unwrap(res)
      if (Array.isArray(data?.items)) setChannels(data.items)
      toast.success(chEditId ? '通知通道已更新' : '通知通道已添加')
      setChEditing(false)
    } catch (e) {
      toast.error(`保存通知通道失败：${  errMsg(e)}`)
    } finally {
      setChSaving(false)
    }
  }

  const deleteChannel = async (ch: any) => {
    if (!window.confirm(`确认删除通知通道「${ch.name || ch.type}」？`)) return
    setChBusy((prev) => ({ ...prev, [ch.id]: true }))
    try {
      const res = await api.delete(`/api/astra/admin/agent/notify-channels/${ch.id}`)
      const data = unwrap(res)
      if (Array.isArray(data?.items)) setChannels(data.items)
      toast.success('通知通道已删除')
    } catch (e) {
      toast.error(`删除失败：${  errMsg(e)}`)
    } finally {
      setChBusy((prev) => ({ ...prev, [ch.id]: false }))
    }
  }

  const testChannel = async (ch: any) => {
    setChBusy((prev) => ({ ...prev, [ch.id]: true }))
    try {
      const res = await api.post('/api/astra/admin/agent/notify-channels/test', { id: ch.id })
      const d = unwrap(res)
      if (d?.ok) {
        setChTestResult((prev) => ({ ...prev, [ch.id]: { ok: true, text: '测试消息已发送' } }))
        toast.success('测试消息已发送，请检查通道')
      } else {
        const text = String(d?.error || '发送失败')
        setChTestResult((prev) => ({ ...prev, [ch.id]: { ok: false, text } }))
        toast.error(`测试失败：${  text}`)
      }
    } catch (e) {
      const text = errMsg(e)
      setChTestResult((prev) => ({ ...prev, [ch.id]: { ok: false, text } }))
      toast.error(`测试失败：${  text}`)
    } finally {
      setChBusy((prev) => ({ ...prev, [ch.id]: false }))
    }
  }

  const channelTypeLabel = (type: string) => {
    if (type === 'feishu') return '飞书'
    if (type === 'wecom') return '企业微信'
    if (type === 'dingtalk') return '钉钉'
    if (type === 'email') return '邮件'
    return 'Webhook'
  }

  if (loading && !servers.length && !channels.length) {
    return (
      <div className='text-muted-foreground flex items-center justify-center gap-2 py-20 text-sm'>
        <Loader2 className='size-4 animate-spin' /> 正在加载集成配置…
      </div>
    )
  }

  return (
    <div className='space-y-4'>
      <div className='text-muted-foreground text-xs leading-relaxed'>
        把外部工具与审批通知接到 Agent：MCP 服务保存后立即热重载，OAuth 授权与密钥加密存储；通知通道在 Agent 请求审批时自动推送。
      </div>

      {/* MCP 服务 */}
      <Card className='overflow-hidden'>
        <div className='flex flex-wrap items-start justify-between gap-3 border-b px-4 py-3'>
          <div className='min-w-0'>
            <div className='flex items-center gap-2 text-sm font-semibold'>
              <span className='bg-muted flex size-7 items-center justify-center rounded-lg'><Webhook className='size-3.5' /></span>
              MCP 服务
              <Badge tone={enabledCount > 0 ? 'green' : 'gray'}>{enabledCount} 启用</Badge>
              <Badge tone='blue'>{toolCount} 工具</Badge>
            </div>
            <div className='text-muted-foreground mt-1 text-xs'>
              支持远程 HTTP 与本地 stdio；环境变量配置与后台配置合并，后台同名配置优先。
            </div>
          </div>
          <div className='flex flex-wrap gap-2'>
            <Button variant='outline' size='sm' onClick={() => void reloadMCP()} disabled={reloading}>
              {reloading ? <Loader2 className='animate-spin' /> : <RefreshCw />} 重载
            </Button>
            <Button size='sm' onClick={openNewMCP}>
              <Plus /> 添加 MCP 服务
            </Button>
          </div>
        </div>

        {mcpEditing ? (
          <div className='border-b bg-muted/20 p-4'>
            <div className='mb-3 flex items-center justify-between gap-2'>
              <div className='text-sm font-semibold'>{mcpEditName ? `编辑 MCP 服务：${mcpEditName}` : '添加 MCP 服务'}</div>
              <Button variant='ghost' size='icon-sm' onClick={() => setMcpEditing(false)} aria-label='关闭编辑器'><X /></Button>
            </div>
            <div className='grid gap-4'>
              <div className='grid gap-3 sm:grid-cols-2'>
                <div className='space-y-1.5'>
                  <div className='text-xs font-medium'>服务名称</div>
                  <Input
                    value={mcpForm.name}
                    onChange={(e) => setMcpForm((f) => ({ ...f, name: e.target.value }))}
                    placeholder='例如 github、filesystem'
                    disabled={!!mcpEditName}
                    className='h-9 font-mono text-sm'
                  />
                  <div className='text-muted-foreground text-[11px]'>字母/数字/点/下划线/短横线，最多 40 位；会作为工具名前缀。</div>
                </div>
                <div className='space-y-1.5'>
                  <div className='text-xs font-medium'>启用状态</div>
                  <div className='flex h-9 items-center gap-2 rounded-lg border px-3'>
                    <Switch
                      checked={mcpForm.enabled}
                      onCheckedChange={(v: boolean) => setMcpForm((f) => ({ ...f, enabled: v }))}
                    />
                    <span className='text-sm'>{mcpForm.enabled ? '已启用' : '已停用'}</span>
                  </div>
                </div>
              </div>

              <div className='space-y-1.5'>
                <div className='text-xs font-medium'>连接方式</div>
                <div className='inline-flex rounded-lg border p-0.5'>
                  {(['http', 'stdio'] as const).map((t) => (
                    <button
                      key={t}
                      type='button'
                      onClick={() => setMcpForm((f) => ({ ...f, transport: t }))}
                      className={`rounded-md px-3 py-1.5 text-xs font-medium transition-colors ${
                        mcpForm.transport === t ? 'bg-foreground text-background' : 'text-muted-foreground hover:bg-muted'
                      }`}
                    >
                      {t === 'http' ? '远程 HTTP' : '本地 stdio'}
                    </button>
                  ))}
                </div>
              </div>

              {mcpForm.transport === 'http' ? (
                <>
                  <div className='space-y-1.5'>
                    <div className='text-xs font-medium'>服务地址（URL）</div>
                    <Input
                      value={mcpForm.url}
                      onChange={(e) => setMcpForm((f) => ({ ...f, url: e.target.value }))}
                      placeholder='https://example.com/mcp'
                      className='h-9 font-mono text-sm'
                    />
                  </div>
                  <PairEditor
                    label='请求头（Headers）'
                    hint='用于鉴权或租户标识；已保存的密钥显示为 ••••••，保持原样即可。'
                    rows={mcpForm.headerRows}
                    onChange={(rows) => setMcpForm((f) => ({ ...f, headerRows: rows }))}
                    keyPlaceholder='Authorization'
                    valuePlaceholder='Bearer ...'
                  />
                  <div className='rounded-lg border'>
                    <div className='flex items-center justify-between gap-3 px-3 py-2.5'>
                      <div>
                        <div className='text-xs font-medium'>OAuth 授权</div>
                        <div className='text-muted-foreground mt-0.5 text-[11px]'>支持授权码 + PKCE，或 client_credentials；未授权时服务会保留在列表中并标记待授权。</div>
                      </div>
                      <Switch
                        checked={mcpForm.oauthEnabled}
                        onCheckedChange={(v: boolean) => setMcpForm((f) => ({ ...f, oauthEnabled: v }))}
                      />
                    </div>
                    {mcpForm.oauthEnabled ? (
                      <div className='grid gap-3 border-t bg-muted/10 p-3 sm:grid-cols-2'>
                        {([
                          ['authorization_url', 'Authorization URL', 'https://auth.example.com/authorize'],
                          ['token_url', 'Token URL', 'https://auth.example.com/token'],
                          ['discovery_url', 'Discovery URL（可选）', 'https://auth.example.com/.well-known/oauth-authorization-server'],
                          ['redirect_uri', 'Redirect URI（可选）', 'https://astra.badhope.top/api/astra/agent/mcp/oauth/callback'],
                          ['client_id', 'Client ID', 'client_id'],
                          ['client_secret', 'Client Secret', '留空或 •••••• 保留'],
                          ['scope', 'Scope', '例如 tools.read'],
                          ['refresh_token', 'Refresh Token（可选）', '用于自动续期'],
                          ['grant_type', 'Grant Type（可选）', 'authorization_code / client_credentials'],
                        ] as const).map(([key, label, placeholder]) => (
                          <div key={key} className='space-y-1.5'>
                            <div className='text-[11px] font-medium'>{label}</div>
                            <Input
                              value={(mcpForm.oauth as any)[key]}
                              onChange={(e) => setMcpForm((f) => ({ ...f, oauth: { ...f.oauth, [key]: e.target.value } }))}
                              placeholder={placeholder}
                              className='h-8 font-mono text-xs'
                            />
                          </div>
                        ))}
                      </div>
                    ) : null}
                  </div>
                </>
              ) : (
                <>
                  <div className='space-y-1.5'>
                    <div className='text-xs font-medium'>启动命令</div>
                    <Input
                      value={mcpForm.command}
                      onChange={(e) => setMcpForm((f) => ({ ...f, command: e.target.value }))}
                      placeholder='npx 或 /usr/local/bin/mcp-server'
                      className='h-9 font-mono text-sm'
                    />
                  </div>
                  <div className='space-y-1.5'>
                    <div className='text-xs font-medium'>启动参数（每行一个）</div>
                    <textarea
                      value={mcpForm.argsText}
                      onChange={(e) => setMcpForm((f) => ({ ...f, argsText: e.target.value }))}
                      placeholder={'-y\n@modelcontextprotocol/server-filesystem\n/opt/astra/workspace'}
                      rows={3}
                      className='border-input bg-background placeholder:text-muted-foreground focus-visible:ring-ring/50 w-full rounded-lg border px-3 py-2 font-mono text-xs outline-none focus-visible:ring-3'
                    />
                  </div>
                  <PairEditor
                    label='环境变量（Env）'
                    hint='用于向 stdio 子进程传递密钥或路径；已保存的值显示为 ••••••。'
                    rows={mcpForm.envRows}
                    onChange={(rows) => setMcpForm((f) => ({ ...f, envRows: rows }))}
                    keyPlaceholder='API_KEY'
                    valuePlaceholder='值'
                  />
                </>
              )}

              <div className='flex flex-wrap items-center gap-2'>
                <Button size='sm' onClick={() => void saveMCP()} disabled={mcpSaving}>
                  {mcpSaving ? <Loader2 className='animate-spin' /> : <Save />} 保存并重载
                </Button>
                <Button variant='outline' size='sm' onClick={() => setMcpEditing(false)} disabled={mcpSaving}>取消</Button>
              </div>
            </div>
          </div>
        ) : null}

        {servers.length === 0 ? (
          <div className='text-muted-foreground px-4 py-10 text-center text-sm'>
            还没有配置 MCP 服务。点击右上角「添加 MCP 服务」接入远程或本地工具。
          </div>
        ) : (
          <div className='divide-y'>
            {servers.map((srv) => {
              const busy = !!mcpBusy[srv.name]
              const oauthStatus = srv.oauth_status || {}
              const testRes = mcpTestResult[srv.name]
              const hasOAuth = !!srv.oauth
              const needsAuth = !!oauthStatus.needs_auth
              const authorized = !!oauthStatus.authorized
              return (
                <div key={srv.name} className='space-y-2.5 px-4 py-3.5'>
                  <div className='flex flex-wrap items-start justify-between gap-3'>
                    <div className='min-w-0 flex-1'>
                      <div className='flex flex-wrap items-center gap-1.5'>
                        <span className='font-mono text-sm font-semibold'>{srv.name}</span>
                        <Badge tone={srv.enabled ? 'green' : 'gray'}>{srv.enabled ? '已启用' : '已停用'}</Badge>
                        <Badge tone={srv.command ? 'amber' : 'blue'}>{srv.command ? 'stdio' : 'HTTP'}</Badge>
                        <Badge tone={srv.source === 'env' ? 'gray' : 'blue'}>{srv.source === 'env' ? '环境变量' : '后台配置'}</Badge>
                        <Badge tone='gray'>{Number(srv.tools_count) || 0} 个工具</Badge>
                        {hasOAuth ? (
                          needsAuth ? <Badge tone='amber'>待授权</Badge> : authorized ? <Badge tone='green'>OAuth 已授权</Badge> : <Badge tone='gray'>OAuth 已配置</Badge>
                        ) : null}
                      </div>
                      <div className='text-muted-foreground mt-1.5 break-all font-mono text-xs'>
                        {srv.command ? `${srv.command} ${Array.isArray(srv.args) ? srv.args.join(' ') : ''}`.trim() : srv.url}
                      </div>
                      {srv.updated_at ? (
                        <div className='text-muted-foreground mt-1 text-[11px]'>更新于 {fmtTime(srv.updated_at)}</div>
                      ) : null}
                    </div>
                    <div className='flex flex-wrap items-center gap-1.5'>
                      <Button variant='outline' size='sm' onClick={() => void testMCP(srv)} disabled={busy}>
                        {busy ? <Loader2 className='animate-spin' /> : <FlaskConical />} 测试
                      </Button>
                      {hasOAuth ? (
                        <Button variant='outline' size='sm' onClick={() => void startOAuth(srv)} disabled={busy}>
                          <ExternalLink /> {authorized ? '重新授权' : '去授权'}
                        </Button>
                      ) : null}
                      <Button variant='outline' size='sm' onClick={() => openEditMCP(srv)} disabled={busy}>
                        <Pencil /> 编辑
                      </Button>
                      {srv.source === 'db' ? (
                        <Button variant='ghost' size='icon-sm' onClick={() => void deleteMCP(srv)} disabled={busy} aria-label='删除服务'>
                          <Trash2 className='text-red-500' />
                        </Button>
                      ) : null}
                    </div>
                  </div>
                  {srv.load_error ? (
                    <div className='flex items-start gap-1.5 rounded-lg bg-amber-500/10 px-3 py-2 text-xs text-amber-700 dark:text-amber-400'>
                      <AlertTriangle className='mt-0.5 size-3.5 shrink-0' />
                      <span className='break-all'>{srv.load_error}</span>
                    </div>
                  ) : null}
                  {needsAuth && oauthStatus.expires_at ? (
                    <div className='text-muted-foreground text-[11px]'>OAuth 令牌有效期至 {fmtTime(oauthStatus.expires_at)}</div>
                  ) : null}
                  {testRes ? (
                    <div className={`flex items-start gap-1.5 rounded-lg px-3 py-2 text-xs ${
                      testRes.ok ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-400' : 'bg-red-500/10 text-red-600 dark:text-red-400'
                    }`}>
                      {testRes.ok ? <CheckCircle2 className='mt-0.5 size-3.5 shrink-0' /> : <AlertTriangle className='mt-0.5 size-3.5 shrink-0' />}
                      <span className='break-all'>{testRes.text}</span>
                    </div>
                  ) : null}
                </div>
              )
            })}
          </div>
        )}
      </Card>

      {/* 通知通道 */}
      <Card className='overflow-hidden'>
        <div className='flex flex-wrap items-start justify-between gap-3 border-b px-4 py-3'>
          <div className='min-w-0'>
            <div className='flex items-center gap-2 text-sm font-semibold'>
              <span className='bg-muted flex size-7 items-center justify-center rounded-lg'><Bell className='size-3.5' /></span>
              审批通知通道
              <Badge tone={channels.some((c) => c.enabled) ? 'green' : 'gray'}>{channels.filter((c) => c.enabled).length} 启用</Badge>
            </div>
            <div className='text-muted-foreground mt-1 text-xs'>
              Agent 在 guarded 模式下需要人工审批时推送通知；支持通用 Webhook、飞书、企业微信与钉钉机器人。
            </div>
          </div>
          <Button size='sm' onClick={openNewChannel}>
            <Plus /> 添加通知通道
          </Button>
        </div>

        {envChannelCount > 0 ? (
          <div className='border-b bg-sky-500/5 px-4 py-2 text-[11px] text-sky-700 dark:text-sky-400'>
            环境变量中还配置了 {envChannelCount} 条通知通道，会与下方后台通道合并发送；同类型同地址时后台密钥优先。
          </div>
        ) : null}

        {chEditing ? (
          <div className='border-b bg-muted/20 p-4'>
            <div className='mb-3 flex items-center justify-between gap-2'>
              <div className='text-sm font-semibold'>{chEditId ? '编辑通知通道' : '添加通知通道'}</div>
              <Button variant='ghost' size='icon-sm' onClick={() => setChEditing(false)} aria-label='关闭编辑器'><X /></Button>
            </div>
            <div className='grid gap-3 sm:grid-cols-2'>
              <div className='space-y-1.5'>
                <div className='text-xs font-medium'>名称（可选）</div>
                <Input
                  value={chForm.name}
                  onChange={(e) => setChForm((f) => ({ ...f, name: e.target.value }))}
                  placeholder='例如 运维审批群'
                  className='h-9 text-sm'
                />
              </div>
              <div className='space-y-1.5'>
                <div className='text-xs font-medium'>通道类型</div>
                <select
                  value={chForm.type}
                  onChange={(e) => setChForm((f) => ({ ...f, type: e.target.value }))}
                  className='border-input bg-background h-9 w-full rounded-lg border px-3 text-sm outline-none'
                >
                  <option value='webhook'>通用 Webhook</option>
                  <option value='feishu'>飞书机器人</option>
                  <option value='wecom'>企业微信机器人</option>
                  <option value='dingtalk'>钉钉机器人</option>
                  <option value='email'>邮件（SMTP / Resend）</option>
                </select>
              </div>
              <div className='space-y-1.5 sm:col-span-2'>
                <div className='text-xs font-medium'>{chForm.type === 'email' ? '收件人邮箱（最多 10 个，分号/逗号分隔）' : '通知地址（Webhook URL）'}</div>
                <Input
                  value={chForm.url}
                  onChange={(e) => setChForm((f) => ({ ...f, url: e.target.value }))}
                  placeholder={chForm.type === 'email' ? 'ops@example.com; admin@example.com' : 'https://...'}
                  className='h-9 font-mono text-sm'
                />
                {chForm.type === 'email' && (
                  <div className='text-[11px] text-muted-foreground'>使用站点已有 SMTP / Resend 配置发送（设置 → 邮件 / 通知配置）；审批提醒与队列告警都会发送到该收件列表。</div>
                )}
              </div>
              <div className='space-y-1.5'>
                <div className='text-xs font-medium'>签名密钥（可选）</div>
                <Input
                  value={chForm.secret}
                  onChange={(e) => setChForm((f) => ({ ...f, secret: e.target.value }))}
                  placeholder={chForm.type === 'email' ? '邮件通道不需要签名密钥' : (chEditId ? '留空或保持 •••••• 不修改' : '用于 Webhook 签名 / 钉钉加签')}
                  disabled={chForm.type === 'email'}
                  className='h-9 font-mono text-sm'
                />
              </div>
              <div className='space-y-1.5'>
                <div className='text-xs font-medium'>启用状态</div>
                <div className='flex h-9 items-center gap-2 rounded-lg border px-3'>
                  <Switch
                    checked={chForm.enabled}
                    onCheckedChange={(v: boolean) => setChForm((f) => ({ ...f, enabled: v }))}
                  />
                  <span className='text-sm'>{chForm.enabled ? '已启用' : '已停用'}</span>
                </div>
              </div>
            </div>
            <div className='mt-4 flex flex-wrap gap-2'>
              <Button size='sm' onClick={() => void saveChannel()} disabled={chSaving}>
                {chSaving ? <Loader2 className='animate-spin' /> : <Save />} 保存通道
              </Button>
              <Button variant='outline' size='sm' onClick={() => setChEditing(false)} disabled={chSaving}>取消</Button>
            </div>
          </div>
        ) : null}

        {channels.length === 0 ? (
          <div className='text-muted-foreground px-4 py-10 text-center text-sm'>
            还没有后台通知通道。添加通道后，Agent 审批请求会自动推送提醒。
          </div>
        ) : (
          <div className='divide-y'>
            {channels.map((ch) => {
              const busy = !!chBusy[ch.id]
              const testRes = chTestResult[ch.id]
              return (
                <div key={ch.id} className='space-y-2.5 px-4 py-3.5'>
                  <div className='flex flex-wrap items-start justify-between gap-3'>
                    <div className='min-w-0 flex-1'>
                      <div className='flex flex-wrap items-center gap-1.5'>
                        <span className='text-sm font-semibold'>{ch.name || channelTypeLabel(ch.type)}</span>
                        <Badge tone='blue'>{channelTypeLabel(ch.type)}</Badge>
                        <Badge tone={ch.enabled ? 'green' : 'gray'}>{ch.enabled ? '已启用' : '已停用'}</Badge>
                        {ch.has_secret ? <Badge tone='gray'><ShieldCheck className='size-3' /> 已配置密钥</Badge> : null}
                      </div>
                      <div className='text-muted-foreground mt-1.5 break-all font-mono text-xs'>{ch.url}</div>
                      {ch.updated_at ? <div className='text-muted-foreground mt-1 text-[11px]'>更新于 {fmtTime(ch.updated_at)}</div> : null}
                    </div>
                    <div className='flex flex-wrap items-center gap-1.5'>
                      <Button variant='outline' size='sm' onClick={() => void testChannel(ch)} disabled={busy}>
                        {busy ? <Loader2 className='animate-spin' /> : <FlaskConical />} 测试
                      </Button>
                      <Button variant='outline' size='sm' onClick={() => openEditChannel(ch)} disabled={busy}>
                        <Pencil /> 编辑
                      </Button>
                      <Button variant='ghost' size='icon-sm' onClick={() => void deleteChannel(ch)} disabled={busy} aria-label='删除通道'>
                        <Trash2 className='text-red-500' />
                      </Button>
                    </div>
                  </div>
                  {testRes ? (
                    <div className={`flex items-start gap-1.5 rounded-lg px-3 py-2 text-xs ${
                      testRes.ok ? 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-400' : 'bg-red-500/10 text-red-600 dark:text-red-400'
                    }`}>
                      {testRes.ok ? <CheckCircle2 className='mt-0.5 size-3.5 shrink-0' /> : <AlertTriangle className='mt-0.5 size-3.5 shrink-0' />}
                      <span className='break-all'>{testRes.text}</span>
                    </div>
                  ) : null}
                </div>
              )
            })}
          </div>
        )}
      </Card>

      <div className='text-muted-foreground text-[11px] leading-relaxed'>
        安全提示：请求头、环境变量、OAuth 密钥与通知签名均加密落库，列表接口只返回打码值；编辑时保持 •••••• 即可不修改原密钥。
      </div>
    </div>
  )
}
