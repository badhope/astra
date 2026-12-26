/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { Coins, HandHeart, HardDrive, KeyRound, Loader2, Sparkles } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { Link } from '@tanstack/react-router'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { useAuthStore } from '@/stores/auth-store'
import { useSiteStats } from './lib/site-stats'

type MyContribution = {
  id: number
  created_at?: number
  kind?: string
  platform?: string
  base_url?: string
  status?: string
  test_ok?: number
  test_msg?: string
  model_count?: number
  reward_quota?: number
  channel_id?: number
  contact?: string
}

type TestResult = {
  ok?: boolean
  msg?: string
  models_detected?: number
  models_preview?: string[]
}

type PointState = {
  points: number
  quota?: number
  group?: string
  last_checkin?: string | null
  checked_in_today?: boolean
  free_point_cost?: number
  free_daily_limit?: number
  card?: { item?: string; expire_at?: number; status?: string } | null
  checkin_reward?: number
  vip_cost?: number
}

async function getAccessToken(): Promise<string | null> {
  try {
    const r = await fetch('/api/user/auth/refresh', {
      method: 'POST',
      credentials: 'include',
    })
    if (!r.ok) return null
    const d = await r.json()
    return d?.data?.access_token || d?.access_token || null
  } catch {
    return null
  }
}

async function authedFetch(path: string, token: string, init?: RequestInit) {
  return fetch(path, {
    ...init,
    credentials: 'include',
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${token}`,
      ...(init?.headers || {}),
    },
  })
}

function fmtDate(ts?: number) {
  if (!ts) return '—'
  return new Date(ts * 1000).toLocaleString('zh-CN', {
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  })
}

export function PointsCheckinQuick() {
  const { auth } = useAuthStore()
  const [token, setToken] = useState<string | null>(null)
  const [points, setPoints] = useState<PointState | null>(null)
  const [busy, setBusy] = useState(false)
  const [msg, setMsg] = useState('')

  useEffect(() => {
    let cancelled = false
    async function load() {
      const t = await getAccessToken()
      if (cancelled) return
      setToken(t)
      if (!t) return
      try {
        const r = await authedFetch('/api/points/balance', t)
        if (r.ok) setPoints(await r.json())
      } catch {
        // ignore
      }
    }
    load()
    return () => {
      cancelled = true
    }
  }, [auth?.user])

  async function checkin() {
    if (!token) return
    setBusy(true)
    setMsg('')
    try {
      const r = await authedFetch('/api/points/checkin', token, {
        method: 'POST',
        body: JSON.stringify({ token }),
      })
      const d = await r.json()
      if (r.ok) {
        setPoints((p) =>
          p
            ? { ...p, points: Number(d.points ?? p.points), checked_in_today: true }
            : p
        )
        setMsg(d.msg || (d.ok ? '签到成功' : '今天已签到'))
      } else {
        setMsg(d.error || '签到失败')
      }
    } catch {
      setMsg('网络异常')
    } finally {
      setBusy(false)
    }
  }

  if (!auth?.user) {
    return (
      <Link to='/sign-in' className='rounded-full border border-amber-500/30 bg-amber-500/[0.06] px-2 py-0.5 text-[11px] font-medium text-amber-700 hover:border-amber-500/50 dark:text-amber-400'>
        登录后每日签到 +5 积分
      </Link>
    )
  }

  return (
    <div className='flex flex-wrap items-center gap-1.5 text-[11px]'>
      <Link
        to='/points'
        className='rounded-full border border-amber-500/30 bg-amber-500/[0.06] px-2 py-0.5 font-medium text-amber-700 hover:border-amber-500/50 dark:text-amber-400'
        title='打开签到积分中心'
      >
        积分 {points ? points.points.toFixed(0) : '—'} · 签到中心
      </Link>
      <button
        type='button'
        onClick={checkin}
        disabled={busy || Boolean(points?.checked_in_today)}
        className='rounded-full border border-emerald-500/35 bg-emerald-500/[0.06] px-2 py-0.5 font-medium text-emerald-700 disabled:cursor-default disabled:opacity-70 dark:text-emerald-400'
      >
        {points?.checked_in_today ? '今日已签到' : busy ? '签到中…' : '签到 +5 积分'}
      </button>
      {msg ? <span className='text-muted-foreground'>{msg}</span> : null}
    </div>
  )
}

export function ContributePanel() {
  const siteStats = useSiteStats()
  const { auth } = useAuthStore()
  const [token, setToken] = useState<string | null>(null)
  const [points, setPoints] = useState<PointState | null>(null)
  const [stats, setStats] = useState<{ total?: number; approved?: number } | null>(null)
  const [mine, setMine] = useState<MyContribution[]>([])
  const [testResult, setTestResult] = useState<TestResult | null>(null)
  const [testing, setTesting] = useState(false)
  const [loading, setLoading] = useState(false)
  const [message, setMessage] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [checkinBusy, setCheckinBusy] = useState(false)
  const kind = 'site' as 'site' | 'relay'
  const [platform, setPlatform] = useState('')
  const [baseUrl, setBaseUrl] = useState('')
  const [apiKey, setApiKey] = useState('')
  const [models, setModels] = useState('')
  const [contact, setContact] = useState('')

  useEffect(() => {
    let cancelled = false
    async function load() {
      const t = await getAccessToken()
      if (cancelled) return
      setToken(t)
      if (t) {
        try {
          const r = await authedFetch('/api/points/balance', t)
          if (r.ok) setPoints(await r.json())
          const mr = await authedFetch('/api/contribute/mine', t)
          if (mr.ok) {
            const md = await mr.json()
            setMine(Array.isArray(md?.items) ? md.items : [])
          }
        } catch {
          // 点数加载失败不影响提交表单
        }
      }
      try {
        const r = await fetch('/api/contribute/stats')
        if (r.ok) setStats(await r.json())
      } catch {
        // 忽略统计失败
      }
    }
    load()
    return () => {
      cancelled = true
    }
  }, [auth?.user])

  const username = useMemo(
    () => auth?.user?.username || auth?.user?.email || '',
    [auth?.user]
  )

  async function refreshMine() {
    if (!token) return
    try {
      const r = await authedFetch('/api/contribute/mine', token)
      if (r.ok) {
        const md = await r.json()
        setMine(Array.isArray(md?.items) ? md.items : [])
      }
    } catch {
      // 忽略
    }
  }

  async function doCheckin() {
    if (!token) {
      setError('请先登录后再签到')
      return
    }
    setCheckinBusy(true)
    setError(null)
    setMessage(null)
    try {
      const r = await authedFetch('/api/points/checkin', token, {
        method: 'POST',
        body: JSON.stringify({ token }),
      })
      const d = await r.json()
      if (!r.ok) {
        setError(d.error || '签到失败')
      } else {
        setMessage(d.msg || '签到成功')
        if (points) {
          setPoints({
            ...points,
            points: Number(d.points ?? points.points),
            checked_in_today: true,
          })
        }
      }
    } catch {
      setError('网络异常，请稍后再试')
    } finally {
      setCheckinBusy(false)
    }
  }

  async function testConnection() {
    if (!token) {
      setError('请先登录，再测试连接。')
      return
    }
    if (!baseUrl.trim() || !apiKey.trim()) {
      setError('先填上游地址和 Key，再测试连接。')
      return
    }
    setTesting(true)
    setError(null)
    setMessage(null)
    setTestResult(null)
    try {
      const r = await authedFetch('/api/contribute/test', token, {
        method: 'POST',
        body: JSON.stringify({
          base_url: baseUrl.trim(),
          api_key: apiKey.trim(),
          models: models.trim(),
        }),
      })
      const d = await r.json()
      if (!r.ok) {
        setError(d.error || '测试失败')
      } else {
        setTestResult(d)
        if (d.ok && !models.trim() && Array.isArray(d.models_preview) && d.models_preview.length) {
          setModels(d.models_preview.join(', '))
        }
      }
    } catch {
      setError('网络异常，请稍后再试')
    } finally {
      setTesting(false)
    }
  }

  async function submit() {
    if (!token) {
      setError('请先登录，再提交贡献；这样奖励才能记到你的账号。')
      return
    }
    if (kind === 'relay') {
      setError('请提交免费 Key。')
      return
    }
    if (!baseUrl.trim() || !apiKey.trim()) {
      setError('地址和 Key 都要填。')
      return
    }
    setLoading(true)
    setError(null)
    setMessage(null)
    try {
      const r = await authedFetch('/api/contribute/submit', token, {
        method: 'POST',
        body: JSON.stringify({
          kind,
          platform: platform.trim(),
          base_url: baseUrl.trim(),
          api_key: apiKey.trim(),
          models: models.trim(),
          username,
          contact: contact.trim(),
        }),
      })
      const d = await r.json()
      if (!r.ok) {
        setError(d.error || '提交失败')
      } else {
        const detected = Number(d.models_detected || 0)
        setMessage(
          `${d.msg || '已提交'}${detected ? `，自动探测到 ${detected} 个模型` : ''}。审核通过后奖励自动到账。`
        )
        setApiKey('')
        setTestResult(null)
        await refreshMine()
      }
      try {
        const s = await fetch('/api/contribute/stats')
        if (s.ok) setStats(await s.json())
      } catch {
        // 忽略
      }
    } catch {
      setError('网络异常，请稍后再试')
    } finally {
      setLoading(false)
    }
  }

  const isRelay = kind === 'relay'
  const statusText: Record<string, string> = {
    pending: '审核中',
    approved: '已通过',
    rejected: '未通过',
    failed: '探测失败',
  }
  const freeDailyLimit = points?.free_daily_limit ?? 20

  return (
    <div className='my-6 space-y-4'>
      <div className='rounded-xl border bg-gradient-to-br from-emerald-500/[0.08] via-background to-blue-500/[0.05] p-5'>
        <div className='flex flex-wrap items-start justify-between gap-3'>
          <div>
            <h2 className='flex items-center gap-2 text-lg font-semibold'>
              <Sparkles className='size-5 text-emerald-500' />
              免费模型算力池
            </h2>
            <p className='mt-1 max-w-2xl text-sm leading-6 text-muted-foreground'>
              每个账号每天免费合计 {freeDailyLimit} 条（全部免费模型共享），注册即用，<b>不扣站内余额</b>；超出后可用积分继续调用：<b>1 积分/次</b>，每日签到 +5 积分。
            </p>
            <p className='mt-2 max-w-2xl text-xs leading-5 text-emerald-700/90 dark:text-emerald-400'>
              提交免费 Key，审核通过后全站可调；奖励 100 积分 + 50 万站内额度。连续失败或被上游封禁的资源会自动下架。
            </p>
          </div>
          <div className='flex gap-2 text-center'>
            <div className='rounded-lg border bg-background/70 px-3 py-2'>
              <div className='text-lg font-semibold'>{siteStats.free}</div>
              <div className='text-[11px] text-muted-foreground'>免费模型</div>
            </div>
            <div className='rounded-lg border bg-background/70 px-3 py-2'>
              <div className='text-lg font-semibold'>{freeDailyLimit}</div>
              <div className='text-[11px] text-muted-foreground'>次 / 账号 / 天</div>
            </div>
            <div className='rounded-lg border bg-background/70 px-3 py-2'>
              <div className='text-lg font-semibold'>{points ? points.points.toFixed(0) : '—'}</div>
              <div className='text-[11px] text-muted-foreground'>我的积分</div>
            </div>
          </div>
        </div>
      </div>

      <div className='rounded-xl border border-foreground/15 bg-foreground/[0.03] p-4'>
        <div className='flex flex-wrap items-start justify-between gap-2'>
          <div>
            <div className='flex items-center gap-2 text-sm font-semibold'>
              <KeyRound className='size-4 text-foreground' /> 免费 API 从哪拿？先看本站已在用的来源
            </div>
            <p className='mt-1 text-xs leading-5 text-muted-foreground'>
              下面这些厂商的模型，已经在本站免费池里真实跑通；优先从这里注册，限制最少、接入最快。拿到 Key 后回填下方「提交免费 Key」即可。
            </p>
          </div>
          <span className='rounded-full border border-emerald-500/30 bg-emerald-500/[0.06] px-2.5 py-1 text-[11px] text-emerald-600 dark:text-emerald-400'>
            7 个已接入来源
          </span>
        </div>

        <div className='mt-3 grid gap-2 sm:grid-cols-2 lg:grid-cols-3'>
          <a className='rounded-lg border border-emerald-500/25 bg-background/60 px-3 py-2 text-xs transition-colors hover:border-emerald-500/60' href='https://open.bigmodel.cn/' target='_blank' rel='noreferrer'>
            <div className='flex items-center justify-between gap-2'>
              <div className='font-medium'>智谱 AI</div>
              <span className='rounded-full bg-emerald-500/10 px-1.5 py-0.5 text-[10px] text-emerald-600 dark:text-emerald-400'>官方直连</span>
            </div>
            <div className='mt-1 text-[11px] text-muted-foreground'>GLM-4.5-Flash、GLM-4-Flash</div>
            <div className='mt-1 text-foreground underline underline-offset-2'>去注册 / 拿 Key →</div>
          </a>
          <a className='rounded-lg border border-emerald-500/25 bg-background/60 px-3 py-2 text-xs transition-colors hover:border-emerald-500/60' href='https://xinghuo.xfyun.cn/' target='_blank' rel='noreferrer'>
            <div className='flex items-center justify-between gap-2'>
              <div className='font-medium'>讯飞星火</div>
              <span className='rounded-full bg-emerald-500/10 px-1.5 py-0.5 text-[10px] text-emerald-600 dark:text-emerald-400'>官方直连</span>
            </div>
            <div className='mt-1 text-[11px] text-muted-foreground'>Spark-X2.6-4B</div>
            <div className='mt-1 text-foreground underline underline-offset-2'>去注册 / 拿 Key →</div>
          </a>
          <a className='rounded-lg border border-emerald-500/25 bg-background/60 px-3 py-2 text-xs transition-colors hover:border-emerald-500/60' href='https://intern-ai.org.cn/' target='_blank' rel='noreferrer'>
            <div className='flex items-center justify-between gap-2'>
              <div className='font-medium'>上海 AI 实验室</div>
              <span className='rounded-full bg-emerald-500/10 px-1.5 py-0.5 text-[10px] text-emerald-600 dark:text-emerald-400'>官方直连</span>
            </div>
            <div className='mt-1 text-[11px] text-muted-foreground'>Atria-Dawn、Sage 系列、intern-s2、qwen3.8-27b</div>
            <div className='mt-1 text-foreground underline underline-offset-2'>去注册 / 拿 Key →</div>
          </a>
          <a className='rounded-lg border border-emerald-500/25 bg-background/60 px-3 py-2 text-xs transition-colors hover:border-emerald-500/60' href='https://maas.unisound.com/' target='_blank' rel='noreferrer'>
            <div className='flex items-center justify-between gap-2'>
              <div className='font-medium'>云知声</div>
              <span className='rounded-full bg-emerald-500/10 px-1.5 py-0.5 text-[10px] text-emerald-600 dark:text-emerald-400'>官方直连</span>
            </div>
            <div className='mt-1 text-[11px] text-muted-foreground'>u2-flash、u2-med、u2-radimed</div>
            <div className='mt-1 text-foreground underline underline-offset-2'>去注册 / 拿 Key →</div>
          </a>
          <a className='rounded-lg border border-emerald-500/25 bg-background/60 px-3 py-2 text-xs transition-colors hover:border-emerald-500/60' href='https://bailucode.com/' target='_blank' rel='noreferrer'>
            <div className='flex items-center justify-between gap-2'>
              <div className='font-medium'>白鹿 AI</div>
              <span className='rounded-full bg-violet-500/10 px-1.5 py-0.5 text-[10px] text-violet-600 dark:text-violet-400'>社区共建</span>
            </div>
            <div className='mt-1 text-[11px] text-muted-foreground'>bailu-2.7-free</div>
            <div className='mt-1 text-foreground underline underline-offset-2'>去注册 / 拿 Key →</div>
          </a>
          <a className='rounded-lg border border-emerald-500/25 bg-background/60 px-3 py-2 text-xs transition-colors hover:border-emerald-500/60' href='https://dash.cloudflare.com/' target='_blank' rel='noreferrer'>
            <div className='flex items-center justify-between gap-2'>
              <div className='font-medium'>Cloudflare Workers AI</div>
              <span className='rounded-full bg-emerald-500/10 px-1.5 py-0.5 text-[10px] text-emerald-600 dark:text-emerald-400'>官方直连</span>
            </div>
            <div className='mt-1 text-[11px] text-muted-foreground'>gpt-oss-120b、cf-qwen3.8-27b、Llama 3.3 / 3.1</div>
            <div className='mt-1 text-foreground underline underline-offset-2'>去注册 / 拿 Key →</div>
          </a>
          <a className='rounded-lg border border-emerald-500/25 bg-background/60 px-3 py-2 text-xs transition-colors hover:border-emerald-500/60' href='https://agnes-ai.cn/' target='_blank' rel='noreferrer'>
            <div className='flex items-center justify-between gap-2'>
              <div className='font-medium'>Agnes</div>
              <span className='rounded-full bg-emerald-500/10 px-1.5 py-0.5 text-[10px] text-emerald-600 dark:text-emerald-400'>免费额度</span>
            </div>
            <div className='mt-1 text-[11px] text-muted-foreground'>agnes-3.0-flash、agnes-2.5-flash</div>
            <div className='mt-1 text-foreground underline underline-offset-2'>去注册 / 拿 Key →</div>
          </a>
        </div>

        <div className='mt-3 rounded-lg border border-dashed bg-background/40 px-3 py-2'>
          <div className='text-[11px] leading-5 text-muted-foreground'>
            <b className='text-foreground'>提交时怎么填：</b>Base URL 填厂商控制台里的 OpenAI 兼容地址，例如智谱
            <span className='font-mono'> https://open.bigmodel.cn/api/paas/v4</span>、Cloudflare
            <span className='font-mono'> https://api.cloudflare.com/client/v4/accounts/&lt;ACCOUNT_ID&gt;/ai/v1</span>；
            模型名照抄上面卡片里的名字，多个用英文逗号分隔。
          </div>
          <div className='mt-1 text-[11px] leading-5 text-muted-foreground'>
            官方直连优先；标“签到站”的属于第三方每日签到额度，稳定性和规则会变动，建议只作为补充池，不要当主渠道。
          </div>
        </div>

        <details className='mt-2 rounded-lg border border-dashed bg-background/40 px-3 py-2 text-xs'>
          <summary className='cursor-pointer font-medium text-muted-foreground'>
            其他通用免费池（本站暂未接入，可能需要代理或限制更多）
          </summary>
          <div className='mt-2 grid gap-2 sm:grid-cols-2'>
            <a className='rounded-md border bg-background/60 px-2.5 py-2 text-[11px]' href='https://cloud.siliconflow.cn/' target='_blank' rel='noreferrer'>
              硅基流动 SiliconFlow · 多模型免费额度 · 去注册 →
            </a>
            <a className='rounded-md border bg-background/60 px-2.5 py-2 text-[11px]' href='https://aistudio.google.com/app/apikey' target='_blank' rel='noreferrer'>
              Google AI Studio · Gemini 免费层（需网络加速）· 去拿 Key →
            </a>
            <a className='rounded-md border bg-background/60 px-2.5 py-2 text-[11px]' href='https://console.groq.com/keys' target='_blank' rel='noreferrer'>
              Groq · 高速免费层（需网络加速）· 去拿 Key →
            </a>
            <a className='rounded-md border bg-background/60 px-2.5 py-2 text-[11px]' href='https://openrouter.ai/keys' target='_blank' rel='noreferrer'>
              OpenRouter · 部分免费模型（需网络加速）· 去拿 Key →
            </a>
          </div>
        </details>
      </div>

      {!auth?.user ? (
        <div className='rounded-xl border border-dashed p-5 text-center'>
          <p className='text-sm text-muted-foreground'>
            提交免费 Key、每日签到和查看积分都要登录后记到你的账号。
          </p>
          <Button className='mt-3' render={<Link to='/sign-up' />}>
            注册 / 登录
          </Button>
        </div>
      ) : (
        <>
          <div className='rounded-xl border p-4'>
            <div className='flex flex-wrap items-center justify-between gap-3'>
              <div>
                <h3 className='flex items-center gap-2 text-sm font-semibold'>
                  <KeyRound className='size-4 text-emerald-500' /> 提交免费 Key
                </h3>
                <p className='mt-1 text-xs text-muted-foreground'>
                  自动探测上游模型，审核通过后自动建渠道；同一地址 + Key 不要重复提交。
                </p>
              </div>
            </div>


            <div className='mt-4 grid gap-3 sm:grid-cols-2'>
              <label className='space-y-1.5 text-xs'>
                <span className='text-muted-foreground'>
                  {isRelay ? '中转站名称' : '来源 / 平台'}
                </span>
                <Input
                  value={platform}
                  onChange={(e) => setPlatform(e.target.value)}
                  placeholder={isRelay ? '例如：我的小站 / 某某中转' : '例如：智谱免费 Key / Cloudflare'}
                />
              </label>
              <label className='space-y-1.5 text-xs'>
                <span className='text-muted-foreground'>上游 Base URL</span>
                <Input
                  value={baseUrl}
                  onChange={(e) => { setBaseUrl(e.target.value); setTestResult(null) }}
                  placeholder='https://example.com/v1'
                />
              </label>
              <label className='space-y-1.5 text-xs sm:col-span-2'>
                <span className='text-muted-foreground'>API Key（只用于接渠道，审核页会打码）</span>
                <Input
                  value={apiKey}
                  onChange={(e) => { setApiKey(e.target.value); setTestResult(null) }}
                  placeholder='sk-...'
                  type='password'
                />
              </label>
              <label className='space-y-1.5 text-xs sm:col-span-2'>
                <span className='text-muted-foreground'>
                  模型列表（留空自动探测；多个用英文逗号分隔）
                </span>
                <Textarea
                  value={models}
                  onChange={(e) => setModels(e.target.value)}
                  placeholder='glm-4-flash, spark-x2.6-4b-SP'
                  rows={2}
                />
              </label>
              <label className='space-y-1.5 text-xs'>
                <span className='text-muted-foreground'>联系方（可选）</span>
                <Input
                  value={contact}
                  onChange={(e) => setContact(e.target.value)}
                  placeholder='QQ / 邮箱 / TG'
                />
              </label>
              <div className='flex flex-wrap items-end gap-2'>
                <Button variant='outline' onClick={testConnection} disabled={loading || testing || isRelay}>
                  {testing ? <Loader2 className='mr-1.5 size-4 animate-spin' /> : null}
                  测试连接 / 拉取模型
                </Button>
                <Button onClick={submit} disabled={loading || testing || isRelay}>
                  {loading ? <Loader2 className='mr-1.5 size-4 animate-spin' /> : null}
                  提交审核
                </Button>
              </div>
            </div>
            {testResult && (
              <div
                className={`mt-3 rounded-lg border px-3 py-2 text-xs leading-5 ${
                  testResult.ok
                    ? 'border-emerald-500/30 bg-emerald-500/[0.06] text-emerald-700 dark:text-emerald-400'
                    : 'border-rose-500/30 bg-rose-500/[0.06] text-rose-600 dark:text-rose-400'
                }`}
              >
                {testResult.ok
                  ? `连接成功，探测到 ${Number(testResult.models_detected || 0)} 个模型。`
                  : `连接失败：${testResult.msg || '上游无响应'}`}
                {testResult.models_preview?.length ? (
                  <div className='text-muted-foreground mt-1 break-all'>
                    示例：{testResult.models_preview.slice(0, 8).join('、')}
                  </div>
                ) : null}
              </div>
            )}
            {(message || error) && (
              <div
                className={`mt-3 rounded-lg border px-3 py-2 text-xs leading-5 ${
                  error
                    ? 'border-rose-500/30 bg-rose-500/[0.06] text-rose-600 dark:text-rose-400'
                    : 'border-emerald-500/30 bg-emerald-500/[0.06] text-emerald-700 dark:text-emerald-400'
                }`}
              >
                {error || message}
              </div>
            )}
          </div>

          {mine.length ? (
            <div className='rounded-xl border p-4'>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <div className='flex items-center gap-2 text-sm font-semibold'>
                  <HandHeart className='size-4 text-emerald-500' /> 我的提交
                </div>
                <span className='text-muted-foreground text-xs'>最近 30 条</span>
              </div>
              <div className='mt-3 space-y-2'>
                {mine.map((it) => {
                  const st = it.status || 'pending'
                  return (
                    <div key={it.id} className='rounded-lg bg-muted/40 px-3 py-2 text-xs'>
                      <div className='flex flex-wrap items-center justify-between gap-2'>
                        <span className='font-medium'>
                          #{it.id} · {it.kind === 'relay' ? '历史托管' : '免费 Key'} ·{' '}
                          {it.platform || '未命名'}
                        </span>
                        <span
                          className={
                            st === 'approved'
                              ? 'text-emerald-600 dark:text-emerald-400'
                              : st === 'failed' || st === 'rejected'
                                ? 'text-rose-600 dark:text-rose-400'
                                : 'text-amber-600 dark:text-amber-400'
                          }
                        >
                          {statusText[st] || st}
                        </span>
                      </div>
                      <div className='text-muted-foreground mt-1 break-all'>{it.base_url}</div>
                      <div className='text-muted-foreground mt-1'>
                        {fmtDate(it.created_at)} · {Number(it.model_count || 0)} 个模型
                        {it.channel_id ? ` · 渠道 #${it.channel_id}` : ''}
                        {st === 'approved'
                          ? ` · 奖励 ${Number(it.reward_quota || 0).toLocaleString()} 额度 + 100 积分`
                          : ''}
                      </div>
                      {it.test_msg && (st === 'failed' || st === 'rejected') ? (
                        <div className='mt-1 text-rose-600 dark:text-rose-400'>
                          原因：{it.test_msg}
                        </div>
                      ) : null}
                    </div>
                  )
                })}
              </div>
            </div>
          ) : null}


          <div className='grid gap-3 sm:grid-cols-2'>
            <div className='rounded-xl border p-4'>
              <div className='flex items-center justify-between gap-3'>
                <div>
                  <div className='text-xs text-muted-foreground'>我的贡献积分</div>
                  <div className='mt-1 text-2xl font-semibold tabular-nums'>
                    {points ? points.points.toFixed(1) : '—'}
                  </div>
                </div>
                <Coins className='size-8 text-amber-500/70' />
              </div>
              <div className='mt-3 rounded-lg border border-amber-500/30 bg-amber-500/[0.06] px-3 py-2 text-[11px] leading-5 text-amber-700 dark:text-amber-400'>
                每日签到 +5 积分；免费模型每日 {freeDailyLimit} 次用完后，自动按 1 积分/次抵扣。积分也可来自提交免费 Key。
              </div>
              <div className='mt-3 flex flex-wrap gap-2'>
                <Button
                  size='sm'
                  variant='outline'
                  onClick={doCheckin}
                  disabled={checkinBusy || !token || Boolean(points?.checked_in_today)}
                >
                  {checkinBusy ? '签到中…' : points?.checked_in_today ? '今日已签到' : '签到 +5 积分'}
                </Button>
              </div>
              <p className='mt-3 text-[11px] leading-5 text-muted-foreground'>
                今日签到：{points?.checked_in_today ? '已签到' : points?.last_checkin || '未签到'} · 免费模型加量：1 积分/次
              </p>
            </div>
            <div className='rounded-xl border p-4'>
              <div className='flex items-center gap-2 text-sm font-semibold'>
                <HardDrive className='size-4 text-foreground' /> 共建池进度
              </div>
              <div className='mt-3 grid grid-cols-2 gap-3 text-center'>
                <div className='rounded-lg bg-muted/40 px-3 py-2'>
                  <div className='text-lg font-semibold'>{stats?.total ?? 0}</div>
                  <div className='text-[11px] text-muted-foreground'>累计提交</div>
                </div>
                <div className='rounded-lg bg-muted/40 px-3 py-2'>
                  <div className='text-lg font-semibold'>{stats?.approved ?? 0}</div>
                  <div className='text-[11px] text-muted-foreground'>已上架</div>
                </div>
              </div>
              <p className='mt-3 text-[11px] leading-5 text-muted-foreground'>
                审核通过后自动进入免费池；累计提交与已上架数量每 5 分钟刷新。
              </p>
            </div>
          </div>
        </>
      )}

      <details className='rounded-xl border p-4 text-xs leading-6'>
        <summary className='cursor-pointer font-medium'>共建规则与结算口径</summary>
        <div className='mt-3 space-y-2 text-muted-foreground'>
          <p><b>免费 Key：</b>审核通过后自动建渠道，进入免费池；奖励 100 积分 + 500,000 站内消费额度（按站内汇率约 ¥7，仅限本站调用模型，不可提现、不可转让，不是现金）。</p>
          <p><b>稳定性：</b>提交时自动测上游；连续失败或超时的资源会下架，不占用免费池名额。</p>
          <p><b>积分：</b>每日登录签到 +5；免费模型每天 {freeDailyLimit} 次免费额度用完后，按 1 积分/次继续调用。积分不可提现、不可转让。</p>
        </div>
      </details>
    </div>
  )
}
