import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import {
  AlertTriangle,
  Check,
  ChevronLeft,
  ChevronRight,
  Clock3,
  Copy,
  KeyRound,
  LayoutGrid,
  Loader2,
  Pencil,
  Plus,
  Power,
  PowerOff,
  Search,
  Settings2,
  ShieldCheck,
  Trash2,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'

import { SectionPageLayout } from '@/components/layout'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { CCSwitchDialog } from '@/features/keys/components/dialogs/cc-switch-dialog'
import {
  getApiKeys,
  createApiKey,
  updateApiKey,
  deleteApiKey,
  updateApiKeyStatus,
} from '@/features/keys/api'
import { API_KEY_STATUS } from '@/features/keys/constants'
import {
  API_BASE_URL,
  buildAccessText,
  buildCurl,
  buildPython,
  copyText,
  resolveKey,
} from '@/features/keys/key-tools'
import { ManualCopyDialog } from '@/features/keys/manual-copy-dialog'
import type { ApiKey, ApiKeyFormData } from '@/features/keys/types'
import { buildTierData } from '@/features/xj-chat/tiers'
import { groupLabel } from '@/features/pricing/lib/group-meta'
import { api } from '@/lib/api'
import { formatQuota, parseQuotaFromDollars, quotaUnitsToDollars } from '@/lib/format'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

const PAGE_SIZE = 10

type StatusFilter = 'all' | 'enabled' | 'disabled'
type ExpiryMode = 'never' | '7' | '30' | '90' | 'keep'
type ConfigTab = 'curl' | 'python'

type FormState = {
  name: string
  group: string
  unlimitedQuota: boolean
  quotaYuan: string
  expiryMode: ExpiryMode
  modelLimits: string
  allowIps: string
  allowQuotaQuery: boolean
}

const EMPTY_FORM: FormState = {
  name: '',
  group: '',
  unlimitedQuota: true,
  quotaYuan: '10',
  expiryMode: 'never',
  modelLimits: '',
  allowIps: '',
  allowQuotaQuery: true,
}

function statusMeta(status: number) {
  if (status === API_KEY_STATUS.ENABLED) return { label: '启用中', cls: 'is-on' }
  if (status === API_KEY_STATUS.DISABLED) return { label: '已停用', cls: 'is-off' }
  if (status === API_KEY_STATUS.EXPIRED) return { label: '已过期', cls: 'is-warn' }
  return { label: '额度用尽', cls: 'is-warn' }
}

function fmtDate(sec?: number) {
  if (!sec || sec <= 0) return '—'
  try {
    return new Intl.DateTimeFormat('zh-CN', { year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date(sec * 1000))
  } catch {
    return '—'
  }
}

function fmtDateTime(sec?: number) {
  if (!sec || sec <= 0) return '未使用'
  try {
    return new Intl.DateTimeFormat('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false }).format(new Date(sec * 1000))
  } catch {
    return '—'
  }
}

function expiryText(expiredTime: number) {
  if (!expiredTime || expiredTime < 0) return '永不过期'
  const days = Math.ceil((expiredTime * 1000 - Date.now()) / 86400000)
  if (days <= 0) return '已过期'
  return `${fmtDate(expiredTime)} 到期（剩 ${days} 天）`
}

export function XjApiKeysPage() {
  const queryClient = useQueryClient()
  const user = useAuthStore((s) => s.auth.user)

  const [query, setQuery] = useState('')
  const [statusFilter, setStatusFilter] = useState<StatusFilter>('all')
  const [page, setPage] = useState(1)
  const [copiedBase, setCopiedBase] = useState(false)
  const [copiedKeyId, setCopiedKeyId] = useState<number | null>(null)
  const [copiedInfoId, setCopiedInfoId] = useState<number | null>(null)
  const [revealed, setRevealed] = useState<Record<number, string>>({})
  const [copyBusyId, setCopyBusyId] = useState<number | null>(null)
  const [busyId, setBusyId] = useState<number | null>(null)
  const [creatingGlobal, setCreatingGlobal] = useState(false)
  const [justCreated, setJustCreated] = useState('')

  const [formOpen, setFormOpen] = useState(false)
  const [editing, setEditing] = useState<ApiKey | null>(null)
  const [form, setForm] = useState<FormState>(EMPTY_FORM)
  const [advancedOpen, setAdvancedOpen] = useState(false)
  const [saving, setSaving] = useState(false)
  const [formError, setFormError] = useState('')

  const [deleteTarget, setDeleteTarget] = useState<ApiKey | null>(null)
  const [deleting, setDeleting] = useState(false)

  const [configTarget, setConfigTarget] = useState<ApiKey | null>(null)
  const [configTab, setConfigTab] = useState<ConfigTab>('curl')
  const [configModel, setConfigModel] = useState('')
  const [configKey, setConfigKey] = useState('')
  const [configLoading, setConfigLoading] = useState(false)

  const [ccSwitchOpen, setCCSwitchOpen] = useState(false)
  const [ccSwitchKey, setCCSwitchKey] = useState('')

  const [manualOpen, setManualOpen] = useState(false)
  const [manualValue, setManualValue] = useState('')
  const [manualTitle, setManualTitle] = useState('手动复制')

  const baseTimerRef = useRef<number | null>(null)

  const listQuery = useQuery({
    queryKey: ['xj-api-keys', 'all'],
    queryFn: async () => {
      const res = await getApiKeys({ p: 1, size: 100 })
      if (!res.success) throw new Error(res.message || '密钥列表加载失败')
      return res.data || { items: [], total: 0, page: 1, page_size: 100 }
    },
    staleTime: 10_000,
  })

  const groupsQuery = useQuery({
    queryKey: ['xj-api-key-groups'],
    queryFn: async () => {
      const res = await api.get('/api/user/self/groups')
      const data = res.data?.data || res.data || {}
      return Object.keys(data as Record<string, unknown>)
    },
    staleTime: 5 * 60 * 1000,
    retry: false,
  })

  const tierQuery = useQuery({
    queryKey: ['xj-keys-example-model'],
    queryFn: buildTierData,
    staleTime: 5 * 60 * 1000,
    retry: false,
  })

  useEffect(() => {
    if (configModel) return
    const list = tierQuery.data?.all || []
    const first = list.find((m) => !m.free) || list[0]
    if (first?.model) setConfigModel(first.model)
  }, [tierQuery.data, configModel])

  const groups = useMemo(() => {
    const list = groupsQuery.data || []
    return list.filter((g) => g && g !== 'internal')
  }, [groupsQuery.data])

  const defaultGroup = useMemo(() => {
    if (groups.includes('universal-default')) return 'universal-default'
    return groups.find((g) => g !== 'auto' && g !== 'free') || groups[0] || ''
  }, [groups])

  const keys = listQuery.data?.items || []
  const totalFromServer = listQuery.data?.total ?? keys.length

  const stats = useMemo(() => {
    const enabled = keys.filter((k) => k.status === API_KEY_STATUS.ENABLED).length
    const disabled = keys.filter((k) => k.status !== API_KEY_STATUS.ENABLED).length
    const used = keys.reduce((sum, k) => sum + (k.used_quota || 0), 0)
    return { total: totalFromServer, enabled, disabled, used }
  }, [keys, totalFromServer])

  const defaultModel = useMemo(() => {
    const list = tierQuery.data?.all || []
    const first = list.find((m) => !m.free) || list[0]
    return first?.model || ''
  }, [tierQuery.data])

  const universalKey = useMemo(() => {
    const isUniversal = (k: ApiKey) =>
      (k.group || '') === 'universal-default' || (k.group || '').startsWith('universal-')
    return (
      keys.find(
        (k) =>
          k.status === API_KEY_STATUS.ENABLED &&
          isUniversal(k) &&
          !k.model_limits_enabled &&
          !k.allow_ips
      ) ||
      keys.find((k) => k.status === API_KEY_STATUS.ENABLED && isUniversal(k)) ||
      null
    )
  }, [keys])

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    return keys.filter((k) => {
      if (statusFilter === 'enabled' && k.status !== API_KEY_STATUS.ENABLED) return false
      if (statusFilter === 'disabled' && k.status === API_KEY_STATUS.ENABLED) return false
      if (!q) return true
      return k.name.toLowerCase().includes(q) || `sk-${k.key}`.toLowerCase().includes(q) || groupLabel(k.group || '').toLowerCase().includes(q)
    })
  }, [keys, query, statusFilter])

  const totalPages = Math.max(1, Math.ceil(filtered.length / PAGE_SIZE))
  const safePage = Math.min(page, totalPages)
  const paged = filtered.slice((safePage - 1) * PAGE_SIZE, safePage * PAGE_SIZE)

  useEffect(() => {
    setPage(1)
  }, [query, statusFilter])

  const refresh = useCallback(async () => {
    await queryClient.invalidateQueries({ queryKey: ['xj-api-keys'] })
    await queryClient.invalidateQueries({ queryKey: ['developer-overview-keys'] })
  }, [queryClient])

  const openManual = (value: string, title = '手动复制') => {
    setManualValue(value)
    setManualTitle(title)
    setManualOpen(true)
  }

  const handleCopyBase = async () => {
    if (await copyText(API_BASE_URL)) {
      setCopiedBase(true)
      if (baseTimerRef.current) window.clearTimeout(baseTimerRef.current)
      baseTimerRef.current = window.setTimeout(() => setCopiedBase(false), 1600)
      toast.success('已复制 Base URL')
    } else {
      openManual(API_BASE_URL, '手动复制 Base URL')
    }
  }

  const getRowKey = async (row: ApiKey): Promise<string | null> => {
    const existing = revealed[row.id]
    if (existing) return existing
    setCopyBusyId(row.id)
    try {
      const resolved = await resolveKey(row.id)
      if (!resolved.ok) {
        toast.error(resolved.error)
        return null
      }
      setRevealed((prev) => ({ ...prev, [row.id]: resolved.key }))
      return resolved.key
    } finally {
      setCopyBusyId(null)
    }
  }

  const handleCopyKey = async (row: ApiKey) => {
    if (copyBusyId === row.id) return
    const key = await getRowKey(row)
    if (!key) return
    if (await copyText(key)) {
      setCopiedKeyId(row.id)
      window.setTimeout(() => setCopiedKeyId((cur) => (cur === row.id ? null : cur)), 1600)
      toast.success('已复制完整密钥，请妥善保管')
    } else {
      openManual(key, '手动复制 API 密钥')
    }
  }

  const handleCopyKeyInfo = async (row: ApiKey) => {
    if (copyBusyId === row.id) return
    const key = await getRowKey(row)
    if (!key) return
    const value = buildAccessText(defaultModel, key)
    if (await copyText(value)) {
      setCopiedInfoId(row.id)
      window.setTimeout(() => setCopiedInfoId((cur) => (cur === row.id ? null : cur)), 1600)
      toast.success('已复制密钥信息（Base URL + 完整密钥）')
    } else {
      openManual(value, '手动复制密钥信息')
    }
  }

  const copyResolved = async (
    row: ApiKey,
    build: (key: string) => string,
    success: string,
    title: string
  ) => {
    const key = await getRowKey(row)
    if (!key) return null
    const value = build(key)
    if (await copyText(value)) {
      toast.success(success)
      return key
    }
    openManual(value, title)
    return key
  }

  const openConfig = async (row: ApiKey) => {
    setConfigTarget(row)
    setConfigTab('curl')
    setConfigKey('')
  }

  const ensureConfigKey = async (row: ApiKey): Promise<string | null> => {
    if (configKey) return configKey
    setConfigLoading(true)
    try {
      const resolved = await resolveKey(row.id)
      if (!resolved.ok) {
        toast.error(resolved.error)
        return null
      }
      setConfigKey(resolved.key)
      setRevealed((prev) => ({ ...prev, [row.id]: resolved.key }))
      return resolved.key
    } finally {
      setConfigLoading(false)
    }
  }

  const configSnippet = () => {
    const model = configModel.trim() || '从模型广场复制的完整模型名'
    const key = configKey || 'sk-••••••••（点击复制时自动填入完整密钥）'
    return configTab === 'curl' ? buildCurl(model, key) : buildPython(model, key)
  }

  const handleCopySnippet = async () => {
    if (!configTarget) return
    const key = await copyResolved(
      configTarget,
      (key) => (configTab === 'curl' ? buildCurl(configModel, key) : buildPython(configModel, key)),
      configTab === 'curl' ? '已复制 cURL（含完整密钥）' : '已复制 Python（含完整密钥）',
      configTab === 'curl' ? '手动复制 cURL' : '手动复制 Python'
    )
    if (key) setConfigKey(key)
  }

  const handleCopyConnection = async () => {
    if (!configTarget) return
    await copyResolved(
      configTarget,
      (key) => buildAccessText(configModel, key),
      '已复制密钥信息（Base URL + 完整密钥）',
      '手动复制密钥信息'
    )
  }

  const handleCreateGlobal = async () => {
    if (creatingGlobal) return
    setCreatingGlobal(true)
    try {
      const payload: ApiKeyFormData = {
        name: '全局密钥',
        remain_quota: 0,
        expired_time: -1,
        unlimited_quota: true,
        model_limits_enabled: false,
        model_limits: '',
        allow_ips: '',
        allow_user_quota_query: true,
        group: groups.includes('universal-default') ? 'universal-default' : defaultGroup || 'universal-default',
        auto_groups: [],
        cross_group_retry: false,
      }
      const res = await createApiKey(payload)
      if (!res.success) {
        toast.error(res.message || '创建全局密钥失败，请稍后重试')
        return
      }
      setJustCreated('全局密钥')
      toast.success('全局密钥已创建，下一步去模型广场挑一个模型')
      await refresh()
    } catch (e) {
      toast.error((e as Error)?.message || '创建全局密钥失败，请稍后重试')
    } finally {
      setCreatingGlobal(false)
    }
  }

  const handleOpenCCSwitch = async () => {
    if (!configTarget) return
    const key = await ensureConfigKey(configTarget)
    if (!key) return
    setCCSwitchKey(key)
    setCCSwitchOpen(true)
  }

  const openCreate = () => {
    setEditing(null)
    setForm({ ...EMPTY_FORM, group: defaultGroup })
    setFormError('')
    setAdvancedOpen(false)
    setFormOpen(true)
  }

  const openEdit = (row: ApiKey) => {
    setEditing(row)
    setForm({
      name: row.name,
      group: row.group || defaultGroup,
      unlimitedQuota: Boolean(row.unlimited_quota),
      quotaYuan: String(row.unlimited_quota ? 10 : Number(quotaUnitsToDollars(row.remain_quota).toFixed(4))),
      expiryMode: row.expired_time > 0 ? 'keep' : 'never',
      modelLimits: row.model_limits || '',
      allowIps: row.allow_ips || '',
      allowQuotaQuery: Boolean(row.allow_user_quota_query),
    })
    setFormError('')
    setAdvancedOpen(false)
    setFormOpen(true)
  }

  const submitForm = async () => {
    const name = form.name.trim()
    if (!name) {
      setFormError('请填写密钥名称，方便之后辨认用途')
      return
    }
    if (!form.unlimitedQuota) {
      const quota = Number(form.quotaYuan)
      if (!Number.isFinite(quota) || quota < 0) {
        setFormError('额度需要是大于或等于 0 的数字')
        return
      }
    }
    setSaving(true)
    setFormError('')
    try {
      let expiredTime = -1
      if (form.expiryMode === 'keep' && editing) expiredTime = editing.expired_time
      else if (form.expiryMode !== 'never') expiredTime = Math.floor(Date.now() / 1000) + Number(form.expiryMode) * 86400
      const modelLimits = form.modelLimits.split(/[,，\n]/).map((s) => s.trim()).filter(Boolean)
      const allowIps = form.allowIps.split(/[,，\n]/).map((s) => s.trim()).filter(Boolean).join('\n')
      const payload: ApiKeyFormData = {
        name,
        remain_quota: form.unlimitedQuota ? 0 : parseQuotaFromDollars(Number(form.quotaYuan) || 0),
        expired_time: expiredTime,
        unlimited_quota: form.unlimitedQuota,
        model_limits_enabled: modelLimits.length > 0,
        model_limits: modelLimits.join(','),
        allow_ips: allowIps,
        allow_user_quota_query: form.allowQuotaQuery,
        group: form.group || defaultGroup,
        auto_groups: [],
        cross_group_retry: (form.group || defaultGroup) === 'auto',
      }
      const res = editing ? await updateApiKey({ ...payload, id: editing.id }) : await createApiKey(payload)
      if (!res.success) {
        setFormError(res.message || '保存失败，请稍后重试')
        return
      }
      if (!editing) setJustCreated(form.name.trim() || '新密钥')
      toast.success(editing ? '密钥已更新' : '密钥已创建，下一步去模型广场挑一个模型')
      setFormOpen(false)
      await refresh()
    } catch (e) {
      setFormError((e as Error)?.message || '网络异常，请稍后重试')
    } finally {
      setSaving(false)
    }
  }

  const toggleStatus = async (row: ApiKey) => {
    setBusyId(row.id)
    try {
      const next = row.status === API_KEY_STATUS.ENABLED ? API_KEY_STATUS.DISABLED : API_KEY_STATUS.ENABLED
      const res = await updateApiKeyStatus(row.id, next)
      if (!res.success) {
        toast.error(res.message || '状态更新失败')
        return
      }
      toast.success(next === API_KEY_STATUS.ENABLED ? '已启用' : '已停用，调用会被立即拒绝')
      await refresh()
    } catch {
      toast.error('状态更新失败，请稍后重试')
    } finally {
      setBusyId(null)
    }
  }

  const confirmDelete = async () => {
    if (!deleteTarget) return
    setDeleting(true)
    try {
      const res = await deleteApiKey(deleteTarget.id)
      if (!res.success) {
        toast.error(res.message || '删除失败')
        return
      }
      toast.success('密钥已删除')
      setDeleteTarget(null)
      await refresh()
    } catch {
      toast.error('删除失败，请稍后重试')
    } finally {
      setDeleting(false)
    }
  }

  const listLoading = listQuery.isLoading && !listQuery.data
  const listError = listQuery.isError

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>API 密钥</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='x6-page x6-keys-page'>
          <header className='x6-page-head'>
            <div className='x6-page-head-main'>
              <span className='x6-kicker'>API 密钥</span>
              <h1>调用凭证</h1>
              <p>每把密钥可以单独限额、限模型和限 IP。列表只显示掩码，点击复制时再取回完整密钥。</p>
            </div>
            <div className='x6-page-head-actions'>
              <Button type='button' className='x6-primary-btn' onClick={openCreate}>
                <Plus className='h-4 w-4' />
                新建密钥
              </Button>
            </div>
          </header>

          <section className='x6-global-card' aria-label='全局密钥'>
            <div className='x6-global-main'>
              <span className='x6-global-tag'><i />全局密钥 · 全模型通用</span>
              {universalKey ? (
                <>
                  <h2>{universalKey.name}</h2>
                  <p>覆盖模型广场全部模型，一把密钥即可调用；默认不限额度、永不过期，直接复制接入信息即可开始。</p>
                  <code className='x6-global-key'>sk-{universalKey.key}</code>
                </>
              ) : (
                <>
                  <h2>还没有全局密钥</h2>
                  <p>创建一把覆盖全部模型的密钥，默认不限额度、永不过期；之后可随时在下方列表里单独限额或停用。</p>
                </>
              )}
            </div>
            <div className='x6-global-actions'>
              {universalKey ? (
                <>
                  <Button
                    type='button'
                    className='x6-global-primary'
                    disabled={copyBusyId === universalKey.id}
                    onClick={() => void handleCopyKeyInfo(universalKey)}
                  >
                    {copyBusyId === universalKey.id ? <Loader2 className='h-4 w-4 animate-spin' /> : copiedInfoId === universalKey.id ? <Check className='h-4 w-4' /> : <Copy className='h-4 w-4' />}
                    {copiedInfoId === universalKey.id ? '已复制' : '复制密钥信息'}
                  </Button>
                  <Button
                    type='button'
                    variant='outline'
                    disabled={copyBusyId === universalKey.id}
                    onClick={() => void handleCopyKey(universalKey)}
                  >
                    {copiedKeyId === universalKey.id ? <Check className='h-4 w-4' /> : <KeyRound className='h-4 w-4' />}
                    {copiedKeyId === universalKey.id ? '已复制' : '只复制密钥'}
                  </Button>
                  <Button type='button' variant='outline' onClick={() => void openConfig(universalKey)}>
                    <Settings2 className='h-4 w-4' />
                    接入配置
                  </Button>
                </>
              ) : (
                <Button type='button' className='x6-global-primary' disabled={creatingGlobal} onClick={() => void handleCreateGlobal()}>
                  {creatingGlobal ? <Loader2 className='h-4 w-4 animate-spin' /> : <Plus className='h-4 w-4' />}
                  {creatingGlobal ? '创建中…' : '一键创建全局密钥'}
                </Button>
              )}
            </div>
          </section>

          {justCreated && (
            <section className='x6-next-step' aria-label='下一步'>
              <div className='x6-next-step-copy'>
                <b>密钥已创建：{justCreated}</b>
                <p>
                  密钥本身能调全部模型，但每次请求都要写具体模型名。下一步去模型广场挑一个模型，
                  看清价格和缓存命中，再把模型名填进代码里。
                </p>
              </div>
              <div className='x6-next-step-actions'>
                <Button type='button' className='x6-primary-btn' render={<a href='/models?from=access' />}>
                  <LayoutGrid className='h-4 w-4' />
                  去模型广场挑模型
                </Button>
                <Button type='button' variant='outline' render={<Link to='/developer/playground' />}>
                  先去调试台试一次
                </Button>
                <button type='button' className='x6-next-step-dismiss' onClick={() => setJustCreated('')}>
                  稍后
                </button>
              </div>
            </section>
          )}

          <section className='x6-card x6-endpoint-bar'>
            <div className='x6-endpoint-main'>
              <span className='x6-field-label'>BASE URL · OPENAI 兼容</span>
              <code>{API_BASE_URL}</code>
            </div>
            <div className='x6-endpoint-actions'>
              <Button type='button' variant='outline' size='sm' onClick={() => void handleCopyBase()}>
                {copiedBase ? <Check className='h-3.5 w-3.5' /> : <Copy className='h-3.5 w-3.5' />}
                {copiedBase ? '已复制地址' : '复制地址'}
              </Button>
              <Button type='button' variant='outline' size='sm' render={<Link to='/developer/playground' />}>
                去调试台
              </Button>
            </div>
          </section>

          <div className='x6-inline-stats' aria-label='密钥概览'>
            <span><b>{listLoading ? '—' : stats.total}</b> 密钥总数</span>
            <span><b>{listLoading ? '—' : stats.enabled}</b> 启用中</span>
            <span><b>{listLoading ? '—' : stats.disabled}</b> 已停用 / 失效</span>
            <span><b>{formatQuota(user?.quota || 0)}</b> 账户余额</span>
            <span><b>{formatQuota(stats.used)}</b> 密钥累计消耗</span>
          </div>

          {totalFromServer > keys.length && (
            <div className='x6-warn'>
              <AlertTriangle className='h-4 w-4 shrink-0' />
              当前共有 {totalFromServer} 个密钥，这里展示最新 {keys.length} 个；建议删除不再使用的旧密钥。
            </div>
          )}

          <section className='x6-toolbar'>
            <div className='x6-search'>
              <Search className='h-4 w-4' />
              <input
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder='搜索名称、密钥或分组…'
                aria-label='搜索密钥'
              />
            </div>
            <div className='x6-tabs' role='tablist' aria-label='密钥状态筛选'>
              {([
                { key: 'all', label: '全部', count: keys.length },
                { key: 'enabled', label: '启用中', count: stats.enabled },
                { key: 'disabled', label: '已停用', count: keys.filter((k) => k.status !== API_KEY_STATUS.ENABLED).length },
              ] as { key: StatusFilter; label: string; count: number }[]).map((tab) => (
                <button
                  key={tab.key}
                  type='button'
                  role='tab'
                  aria-selected={statusFilter === tab.key}
                  onClick={() => setStatusFilter(tab.key)}
                  className={cn(statusFilter === tab.key && 'on')}
                >
                  {tab.label}<span>{tab.count}</span>
                </button>
              ))}
            </div>
          </section>

          {listLoading ? (
            <section className='x6-card x6-keys-list'>
              {[0, 1, 2].map((i) => (
                <div key={i} className='x6-key-row'>
                  <div className='x6-key-main'>
                    <Skeleton className='h-4 w-40' />
                    <Skeleton className='mt-2 h-3 w-56 max-w-full' />
                  </div>
                  <Skeleton className='h-8 w-24 rounded-full' />
                </div>
              ))}
            </section>
          ) : listError ? (
            <section className='x6-empty'>
              <AlertTriangle className='mx-auto h-7 w-7 text-rose-500' />
              <h2>密钥列表加载失败</h2>
              <p>请检查登录状态或稍后再试。</p>
              <Button type='button' variant='outline' size='sm' onClick={() => void refresh()}>重新加载</Button>
            </section>
          ) : filtered.length === 0 ? (
            <section className='x6-empty'>
              <KeyRound className='mx-auto h-7 w-7' />
              <h2>{query || statusFilter !== 'all' ? '没有找到匹配的密钥' : '还没有 API 密钥'}</h2>
              <p>
                {query || statusFilter !== 'all'
                  ? '换个关键词，或把状态筛选切回「全部」再试。'
                  : '创建一把密钥，就能用 OpenAI 兼容接口调用本站全部模型。'}
              </p>
              <div className='x6-empty-actions'>
                {query || statusFilter !== 'all' ? (
                  <Button type='button' variant='outline' onClick={() => { setQuery(''); setStatusFilter('all') }}>清除筛选</Button>
                ) : (
                  <Button type='button' className='x6-primary-btn' onClick={openCreate}><Plus className='h-4 w-4' />创建第一把密钥</Button>
                )}
                <Button type='button' variant='outline' render={<Link to='/guide' />}>看图文教程</Button>
                <Button type='button' variant='outline' render={<Link to='/docs' />}>查看接入文档</Button>
              </div>
            </section>
          ) : (
            <>
              <section className='x6-card x6-keys-list' aria-label='API 密钥列表'>
                <div className='x6-key-thead' aria-hidden='true'>
                  <span>名称 / 分组</span>
                  <span>API 密钥</span>
                  <span>状态</span>
                  <span>额度</span>
                  <span>最近使用</span>
                  <span>操作</span>
                </div>
                {paged.map((row) => {
                  const meta = statusMeta(row.status)
                  return (
                    <article key={row.id} className='x6-key-row'>
                      <div className='x6-key-main'>
                        <div className='x6-key-name'>{row.name}</div>
                        <div className='x6-key-meta'>
                          <span>{groupLabel(row.group || '') || '默认分组'}</span>
                          {row.model_limits_enabled && <span>限模型</span>}
                          {row.allow_ips && <span>限 IP</span>}
                          <span>{row.unlimited_quota ? '不限额度' : `剩 ${formatQuota(row.remain_quota)}`}</span>
                        </div>
                      </div>

                      <div className='x6-key-secret'>
                        <code>{`sk-${row.key}`}</code>
                        <Button
                          type='button'
                          variant='outline'
                          size='sm'
                          className='x6-copy-key-btn'
                          disabled={copyBusyId === row.id}
                          onClick={() => void handleCopyKey(row)}
                        >
                          {copyBusyId === row.id ? (
                            <Loader2 className='h-3.5 w-3.5 animate-spin' />
                          ) : copiedKeyId === row.id ? (
                            <Check className='h-3.5 w-3.5' />
                          ) : (
                            <Copy className='h-3.5 w-3.5' />
                          )}
                          {copiedKeyId === row.id ? '已复制' : '复制密钥'}
                        </Button>
                        <Button
                          type='button'
                          variant='outline'
                          size='sm'
                          title='复制 Base URL + 完整密钥'
                          disabled={copyBusyId === row.id}
                          onClick={() => void handleCopyKeyInfo(row)}
                        >
                          {copiedInfoId === row.id ? <Check className='h-3.5 w-3.5' /> : <Copy className='h-3.5 w-3.5' />}
                          {copiedInfoId === row.id ? '已复制' : '复制信息'}
                        </Button>
                      </div>

                      <div className='x6-key-status'>
                        <span className={cn('x6-status', meta.cls)}>{meta.label}</span>
                      </div>

                      <div className='x6-key-quota'>
                        <b>{row.unlimited_quota ? '不限' : formatQuota(row.remain_quota)}</b>
                        <small>已用 {formatQuota(row.used_quota || 0)}</small>
                      </div>

                      <div className='x6-key-used'>
                        <b>{fmtDateTime(row.accessed_time)}</b>
                        <small>{row.expired_time > 0 ? expiryText(row.expired_time) : '永不过期'}</small>
                      </div>

                      <div className='x6-key-actions'>
                        <Button type='button' variant='outline' size='sm' onClick={() => void openConfig(row)}>
                          <Settings2 className='h-3.5 w-3.5' />
                          接入配置
                        </Button>
                        <Button
                          type='button'
                          variant='ghost'
                          size='icon-sm'
                          title={row.status === API_KEY_STATUS.ENABLED ? '停用' : '启用'}
                          aria-label={row.status === API_KEY_STATUS.ENABLED ? '停用密钥' : '启用密钥'}
                          disabled={busyId === row.id}
                          onClick={() => void toggleStatus(row)}
                        >
                          {busyId === row.id ? <Loader2 className='h-3.5 w-3.5 animate-spin' /> : row.status === API_KEY_STATUS.ENABLED ? <PowerOff className='h-3.5 w-3.5' /> : <Power className='h-3.5 w-3.5' />}
                        </Button>
                        <Button type='button' variant='ghost' size='icon-sm' title='编辑' aria-label='编辑密钥' onClick={() => openEdit(row)}>
                          <Pencil className='h-3.5 w-3.5' />
                        </Button>
                        <Button type='button' variant='ghost' size='icon-sm' title='删除' aria-label='删除密钥' className='x6-danger-ico' onClick={() => setDeleteTarget(row)}>
                          <Trash2 className='h-3.5 w-3.5' />
                        </Button>
                      </div>
                    </article>
                  )
                })}
              </section>

              {filtered.length > PAGE_SIZE && (
                <div className='x6-pagination'>
                  <span>共 {filtered.length} 把密钥 · 第 {safePage}/{totalPages} 页</span>
                  <div>
                    <Button type='button' variant='outline' size='icon-sm' disabled={safePage <= 1} onClick={() => setPage((p) => Math.max(1, p - 1))} aria-label='上一页'><ChevronLeft className='h-4 w-4' /></Button>
                    <Button type='button' variant='outline' size='icon-sm' disabled={safePage >= totalPages} onClick={() => setPage((p) => Math.min(totalPages, p + 1))} aria-label='下一页'><ChevronRight className='h-4 w-4' /></Button>
                  </div>
                </div>
              )}
            </>
          )}

          <section className='x6-keys-foot'>
            <span><ShieldCheck className='h-3.5 w-3.5' />密钥按分组路由；模型名请从模型广场复制完整名称，不要自行删后缀。</span>
            <div>
              <Link to='/developer/playground'>去调试台测试 →</Link>
              <Link to='/developer/usage'>查看用量日志</Link>
            </div>
          </section>
        </div>

        {/* 接入配置弹窗 */}
        <Dialog open={Boolean(configTarget)} onOpenChange={(open) => { if (!open) setConfigTarget(null) }}>
          <DialogContent className='gap-0 overflow-hidden rounded-3xl p-0 sm:max-w-2xl' initialFocus={false}>
            <DialogHeader className='border-b border-border px-5 py-4 sm:px-6'>
              <DialogTitle className='text-base font-semibold'>接入配置 · {configTarget?.name}</DialogTitle>
              <DialogDescription className='text-xs leading-relaxed'>
                复制会自动取回完整密钥，并写入 cURL、Python 或密钥信息中。密钥只在你本人点击复制时取回。
              </DialogDescription>
            </DialogHeader>

            <div className='max-h-[72dvh] space-y-4 overflow-y-auto px-5 py-4 sm:px-6'>
              <div className='grid gap-2 rounded-2xl border border-border bg-muted/30 p-3 sm:grid-cols-2'>
                <div className='min-w-0'>
                  <div className='text-[11px] font-medium text-muted-foreground'>BASE URL</div>
                  <code className='mt-1 block truncate font-mono text-xs'>{API_BASE_URL}</code>
                </div>
                <div className='min-w-0'>
                  <div className='text-[11px] font-medium text-muted-foreground'>API 密钥</div>
                  <code className='mt-1 block truncate font-mono text-xs'>
                    {configTarget ? `sk-${configTarget.key}` : ''}
                  </code>
                </div>
              </div>

              <div className='grid gap-1.5'>
                <Label htmlFor='xj-config-model'>示例模型</Label>
                <Input
                  id='xj-config-model'
                  value={configModel}
                  onChange={(e) => setConfigModel(e.target.value)}
                  placeholder='从模型广场复制完整模型名'
                  className='h-10 font-mono text-xs'
                />
                <p className='text-[11px] text-muted-foreground'>模型名需要和模型广场中的完整名称一致（包含后缀）。</p>
              </div>

              <div className='flex flex-wrap gap-2'>
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  disabled={!configTarget || configLoading}
                  onClick={() => configTarget && void copyResolved(configTarget, (key) => key, '已复制完整密钥，请妥善保管', '手动复制 API 密钥')}
                >
                  {configLoading ? <Loader2 className='h-3.5 w-3.5 animate-spin' /> : <KeyRound className='h-3.5 w-3.5' />}
                  复制密钥
                </Button>
                <Button type='button' variant='outline' size='sm' onClick={() => void handleCopyConnection()}>
                  <Copy className='h-3.5 w-3.5' />
                  复制密钥信息
                </Button>
                <Button type='button' variant='outline' size='sm' onClick={() => void handleOpenCCSwitch()}>
                  <Settings2 className='h-3.5 w-3.5' />
                  导入 CC Switch
                </Button>
                <Button type='button' className='x6-primary-btn sm:ml-auto' size='sm' onClick={() => void handleCopySnippet()} disabled={configLoading}>
                  <Copy className='h-3.5 w-3.5' />
                  复制当前代码（含密钥）
                </Button>
              </div>

              <div className='overflow-hidden rounded-2xl border border-border'>
                <div className='flex items-center justify-between border-b border-border bg-muted/30 px-3 py-2'>
                  <div className='x6-code-tabs'>
                    <button type='button' className={cn(configTab === 'curl' && 'on')} onClick={() => setConfigTab('curl')}>cURL</button>
                    <button type='button' className={cn(configTab === 'python' && 'on')} onClick={() => setConfigTab('python')}>Python</button>
                  </div>
                  <span className='hidden text-[11px] text-muted-foreground sm:inline'>点击复制会自动填入完整密钥</span>
                </div>
                <pre className='x6-config-code'><code>{configSnippet()}</code></pre>
              </div>

              <p className='text-[11px] leading-relaxed text-muted-foreground'>
                「复制密钥信息」会生成 Base URL、API Key 与示例模型的文本，可直接粘贴到笔记或客户端配置。若剪贴板被浏览器拦截，会弹出可手动复制的文本框。
              </p>
            </div>
          </DialogContent>
        </Dialog>

        <CCSwitchDialog open={ccSwitchOpen} onOpenChange={setCCSwitchOpen} tokenKey={ccSwitchKey} />

        {/* 新建 / 编辑弹窗 */}
        <Dialog open={formOpen} onOpenChange={(open) => { if (!saving) setFormOpen(open) }}>
          <DialogContent className='gap-0 overflow-hidden rounded-3xl p-0 sm:max-w-xl'>
            <DialogHeader className='border-b border-border px-5 py-4 sm:px-6'>
              <DialogTitle className='text-base font-semibold'>{editing ? '编辑 API 密钥' : '新建 API 密钥'}</DialogTitle>
              <DialogDescription className='text-xs leading-relaxed'>
                {editing ? '修改后立即生效，正在使用该密钥的请求也会按新限制执行。' : '创建后复制密钥并填入 SDK；密钥只会完整显示给你本人。'}
              </DialogDescription>
            </DialogHeader>
            <div className='max-h-[62dvh] space-y-4 overflow-y-auto px-5 py-5 sm:px-6'>
              <div className='grid gap-1.5'>
                <Label htmlFor='xj-key-name'>名称</Label>
                <Input id='xj-key-name' value={form.name} onChange={(e) => setForm((f) => ({ ...f, name: e.target.value }))} placeholder='例如：我的博客、Cursor、生产服务' className='h-10' maxLength={50} autoFocus />
              </div>
              <div className='grid gap-1.5'>
                <Label htmlFor='xj-key-group'>调用分组</Label>
                <select id='xj-key-group' value={form.group} onChange={(e) => setForm((f) => ({ ...f, group: e.target.value }))} className='h-10 w-full rounded-xl border border-border bg-background px-3 text-sm text-foreground outline-none focus:border-primary/50'>
                  {groupsQuery.isLoading && <option value={form.group}>加载分组中…</option>}
                  {groups.map((g) => <option key={g} value={g}>{groupLabel(g)}</option>)}
                  {groups.length === 0 && !groupsQuery.isLoading && <option value={form.group}>{form.group ? groupLabel(form.group) : '默认分组'}</option>}
                </select>
                <p className='text-[11px] leading-relaxed text-muted-foreground'>
                  {form.group === 'auto' ? '智能分组会按站点配置的顺序自动尝试可用线路；某个线路失败时自动切换。' : '不同分组覆盖的模型线路与价格不同，可在模型广场对比。'}
                </p>
              </div>
              <div className='grid gap-2 rounded-2xl border border-border bg-muted/30 p-3.5'>
                <div className='flex items-center justify-between gap-3'>
                  <div>
                    <Label htmlFor='xj-key-unlimited' className='text-sm'>不限密钥额度</Label>
                    <p className='mt-0.5 text-[11px] text-muted-foreground'>仅受账户总余额限制，适合个人长期使用</p>
                  </div>
                  <Switch id='xj-key-unlimited' checked={form.unlimitedQuota} onCheckedChange={(checked) => setForm((f) => ({ ...f, unlimitedQuota: checked }))} />
                </div>
                {!form.unlimitedQuota && (
                  <div className='grid gap-1.5 pt-1'>
                    <Label htmlFor='xj-key-quota'>密钥可用额度</Label>
                    <Input id='xj-key-quota' type='number' min={0} step='0.01' value={form.quotaYuan} onChange={(e) => setForm((f) => ({ ...f, quotaYuan: e.target.value }))} placeholder='10' className='h-10 bg-background' />
                    <p className='text-[11px] text-muted-foreground'>超过这个额度后该密钥会被暂停，其他密钥不受影响。</p>
                  </div>
                )}
              </div>
              <div className='grid gap-1.5'>
                <Label htmlFor='xj-key-expiry'>有效期</Label>
                <select id='xj-key-expiry' value={form.expiryMode} onChange={(e) => setForm((f) => ({ ...f, expiryMode: e.target.value as ExpiryMode }))} className='h-10 w-full rounded-xl border border-border bg-background px-3 text-sm text-foreground outline-none focus:border-primary/50'>
                  {form.expiryMode === 'keep' && editing && <option value='keep'>保持原有效期（{expiryText(editing.expired_time)}）</option>}
                  <option value='never'>永不过期</option>
                  <option value='7'>7 天后过期</option>
                  <option value='30'>30 天后过期</option>
                  <option value='90'>90 天后过期</option>
                </select>
              </div>
              <div className='rounded-2xl border border-border'>
                <button type='button' onClick={() => setAdvancedOpen((v) => !v)} className='flex w-full items-center justify-between gap-2 px-3.5 py-3 text-left text-xs font-medium text-foreground' aria-expanded={advancedOpen}>
                  <span className='inline-flex items-center gap-1.5'><ShieldCheck className='h-3.5 w-3.5 text-primary' />高级限制（可选） · 模型白名单 / IP 白名单 / 余额查询</span>
                  <span className='text-muted-foreground'>{advancedOpen ? '收起' : '展开'}</span>
                </button>
                {advancedOpen && (
                  <div className='space-y-4 border-t border-border px-3.5 py-3.5'>
                    <div className='grid gap-1.5'>
                      <Label htmlFor='xj-key-models'>仅允许这些模型</Label>
                      <textarea id='xj-key-models' rows={2} value={form.modelLimits} onChange={(e) => setForm((f) => ({ ...f, modelLimits: e.target.value }))} placeholder='留空表示不限制；多个模型名用逗号或换行分隔' className='w-full resize-y rounded-xl border border-border bg-background px-3 py-2 font-mono text-xs leading-relaxed outline-none focus:border-primary/50' />
                      <p className='text-[11px] text-muted-foreground'>模型名必须和模型广场中的完整名称一致（包含后缀）。</p>
                    </div>
                    <div className='grid gap-1.5'>
                      <Label htmlFor='xj-key-ips'>IP 白名单</Label>
                      <textarea id='xj-key-ips' rows={2} value={form.allowIps} onChange={(e) => setForm((f) => ({ ...f, allowIps: e.target.value }))} placeholder='留空表示不限制；每行或逗号分隔一个 IP' className='w-full resize-y rounded-xl border border-border bg-background px-3 py-2 font-mono text-xs leading-relaxed outline-none focus:border-primary/50' />
                    </div>
                    <div className='flex items-center justify-between gap-3'>
                      <div>
                        <Label htmlFor='xj-key-query' className='text-xs'>允许使用该密钥查询账户余额</Label>
                        <p className='mt-0.5 text-[11px] text-muted-foreground'>对应 /v1/dashboard/billing/subscription 等查询接口</p>
                      </div>
                      <Switch id='xj-key-query' checked={form.allowQuotaQuery} onCheckedChange={(checked) => setForm((f) => ({ ...f, allowQuotaQuery: checked }))} />
                    </div>
                  </div>
                )}
              </div>
              {formError && (
                <div className='flex items-start gap-2 rounded-xl border border-rose-500/25 bg-rose-500/10 px-3 py-2.5 text-xs leading-relaxed text-rose-700 dark:text-rose-300'>
                  <AlertTriangle className='mt-0.5 h-3.5 w-3.5 shrink-0' />{formError}
                </div>
              )}
            </div>
            <DialogFooter className='border-t border-border bg-muted/20 px-5 py-3.5 sm:px-6'>
              <Button type='button' variant='outline' className='rounded-xl' disabled={saving} onClick={() => setFormOpen(false)}>取消</Button>
              <Button type='button' className='x6-primary-btn rounded-xl' disabled={saving} onClick={() => void submitForm()}>
                {saving && <Loader2 className='h-4 w-4 animate-spin' />}
                {editing ? '保存修改' : '创建密钥'}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>

        {/* 删除确认 */}
        <Dialog open={Boolean(deleteTarget)} onOpenChange={(open) => { if (!deleting && !open) setDeleteTarget(null) }}>
          <DialogContent className='rounded-3xl p-0 sm:max-w-md'>
            <DialogHeader className='px-5 pt-5 sm:px-6'>
              <DialogTitle className='flex items-center gap-2 text-base font-semibold'>
                <span className='flex h-8 w-8 items-center justify-center rounded-xl bg-rose-500/10 text-rose-600'><Trash2 className='h-4 w-4' /></span>
                删除密钥？
              </DialogTitle>
              <DialogDescription className='text-xs leading-relaxed'>
                将删除「{deleteTarget?.name}」。使用该密钥的程序会立即收到鉴权失败，且删除后无法恢复。
              </DialogDescription>
            </DialogHeader>
            <div className='px-5 pt-2 text-xs text-muted-foreground sm:px-6'>
              <div className='flex items-center gap-1.5 rounded-xl bg-muted/50 px-3 py-2'>
                <Clock3 className='h-3.5 w-3.5 shrink-0' />
                如果只是临时停用，建议使用「停用」而不是删除。
              </div>
            </div>
            <DialogFooter className='px-5 pb-5 pt-4 sm:px-6'>
              <Button type='button' variant='outline' className='rounded-xl' disabled={deleting} onClick={() => setDeleteTarget(null)}>取消</Button>
              <Button type='button' variant='destructive' className='rounded-xl' disabled={deleting} onClick={() => void confirmDelete()}>
                {deleting && <Loader2 className='h-4 w-4 animate-spin' />}确认删除
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>

        <ManualCopyDialog
          open={manualOpen}
          onOpenChange={setManualOpen}
          title={manualTitle}
          description='浏览器阻止了自动复制。内容已选中，请按 Ctrl/⌘ + C 复制，或点击下方按钮再试一次。'
          value={manualValue}
        />
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}

export default XjApiKeysPage
