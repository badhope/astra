import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  ArrowRight,
  CalendarCheck,
  Check,
  ChevronLeft,
  ChevronRight,
  Coins,
  Flame,
  Gift,
  Info,
  Layers,
  Loader2,
  Sparkles,
} from 'lucide-react'

import { useAuthStore } from '@/stores/auth-store'

import './points.css'

type PointState = {
  points: number
  quota?: number
  group?: string
  last_checkin?: string | null
  checked_in_today?: boolean
  today?: string
  streak?: number
  total_checkins?: number
  checkin_dates?: string[]
  free_point_cost?: number
  free_daily_limit?: number
  checkin_reward?: number
  vip_cost?: number
}

type NoteTone = 'ok' | 'info' | 'err'

const pad2 = (n: number) => String(n).padStart(2, '0')

function localToday() {
  const d = new Date()
  return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}`
}

function parseDay(value: string) {
  const [y, m, d] = value.split('-').map(Number)
  return { y, m, d }
}

function monthFromDate(value: string) {
  const { y, m } = parseDay(value)
  return { y, m }
}

function fmtPoints(value?: number) {
  const n = Number(value || 0)
  if (!Number.isFinite(n)) return '0'
  return Number.isInteger(n) ? String(n) : n.toFixed(1)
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
    cache: 'no-store',
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${token}`,
      ...init?.headers,
    },
  })
}

export function PointsCenter() {
  const user = useAuthStore((s) => s.auth.user)
  const [token, setToken] = useState<string | null>(null)
  const [data, setData] = useState<PointState | null>(null)
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState('')
  const [checking, setChecking] = useState(false)
  const [note, setNote] = useState<{ tone: NoteTone; text: string } | null>(null)
  const [viewMonth, setViewMonth] = useState<{ y: number; m: number } | null>(null)

  const load = useCallback(async () => {
    setLoading(true)
    setLoadError('')
    try {
      const t = await getAccessToken()
      if (!t) {
        setLoadError('登录状态已失效，请刷新页面后重新登录')
        return
      }
      setToken(t)
      const r = await authedFetch('/api/points/balance', t)
      const d = await r.json().catch(() => ({}))
      if (!r.ok) throw new Error(d?.error || '积分信息加载失败')
      setData(d)
      setViewMonth((prev) => prev ?? monthFromDate(d?.today || localToday()))
    } catch (err) {
      setLoadError(err instanceof Error ? err.message : '加载失败，请稍后重试')
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load, user?.id])

  const reward = Number(data?.checkin_reward ?? 5)
  const todayStr = data?.today || localToday()
  const todayParts = parseDay(todayStr)
  const checkedDates = useMemo(() => new Set(data?.checkin_dates || []), [data?.checkin_dates])
  const checkedToday = Boolean(data?.checked_in_today || checkedDates.has(todayStr))
  const streak = Number(data?.streak ?? 0)
  const totalCheckins = Number(data?.total_checkins ?? checkedDates.size)
  const currentMonth = viewMonth ?? monthFromDate(todayStr)

  const monthPrefix = `${currentMonth.y}-${pad2(currentMonth.m)}`
  const daysInMonth = new Date(currentMonth.y, currentMonth.m, 0).getDate()
  const firstOffset = (new Date(currentMonth.y, currentMonth.m - 1, 1).getDay() + 6) % 7
  const monthCheckedCount = (data?.checkin_dates || []).filter((d) => d.startsWith(monthPrefix)).length
  const nextDisabled =
    currentMonth.y > todayParts.y ||
    (currentMonth.y === todayParts.y && currentMonth.m >= todayParts.m)

  const shiftMonth = (delta: number) => {
    if (delta > 0 && nextDisabled) return
    const next = new Date(currentMonth.y, currentMonth.m - 1 + delta, 1)
    setViewMonth({ y: next.getFullYear(), m: next.getMonth() + 1 })
  }

  const handleCheckin = async () => {
    if (!token || checking || checkedToday) return
    setChecking(true)
    setNote(null)
    try {
      const r = await authedFetch('/api/points/checkin', token, {
        method: 'POST',
        body: JSON.stringify({ token }),
      })
      const d = await r.json().catch(() => ({}))
      if (!r.ok || d?.error) {
        setNote({ tone: 'err', text: d?.error || '签到失败，请稍后再试' })
        return
      }
      const day = d?.today || todayStr
      setData((prev) => {
        if (!prev) return prev
        const dates = new Set(prev.checkin_dates || [])
        if (d?.checked_in_today) dates.add(day)
        return {
          ...prev,
          points: Number(d?.points ?? prev.points),
          checked_in_today: Boolean(d?.checked_in_today ?? true),
          today: day,
          streak: Number(d?.streak ?? prev.streak ?? 0),
          total_checkins: Number(d?.total_checkins ?? prev.total_checkins ?? dates.size),
          checkin_dates: Array.isArray(d?.checkin_dates)
            ? d.checkin_dates
            : [...dates].sort(),
        }
      })
      setNote({
        tone: d?.ok ? 'ok' : 'info',
        text: d?.msg || (d?.ok ? `签到成功，+${reward} 积分` : '今天已经签到过了'),
      })
    } catch {
      setNote({ tone: 'err', text: '网络异常，请稍后重试' })
    } finally {
      setChecking(false)
    }
  }

  const displayName = user?.display_name || user?.username || ''

  return (
    <main className='astra-p-page' aria-busy={loading && !data}>
      <section className='astra-p-hero'>
        <div className='astra-p-hero-copy'>
          <div className='astra-p-kicker'>
            <Sparkles />
            {displayName ? `${displayName} · 签到积分` : 'Astra · 签到积分'}
          </div>
          <h1>每日签到</h1>
          <p>
            每天签到领取 <b>+{reward} 积分</b>，免费额度用完后可继续用于免费模型调用。
          </p>
          <div className='astra-p-chips'>
            <span className='astra-p-chip'>
              <Flame />
              连续签到 <b>{streak}</b> 天
            </span>
            <span className='astra-p-chip'>
              <CalendarCheck />
              累计签到 <b>{totalCheckins}</b> 天
            </span>
            {checkedToday ? (
              <span className='astra-p-chip astra-p-chip-ok'>
                <Check />
                今日已签
              </span>
            ) : null}
          </div>
        </div>

        <div className='astra-p-wallet'>
          <div className='astra-p-wallet-top'>
            <span>我的积分</span>
            <Coins />
          </div>
          <div className='astra-p-points'>{loading && !data ? '—' : fmtPoints(data?.points)}</div>
          <button
            type='button'
            onClick={handleCheckin}
            disabled={checking || loading || checkedToday}
            className={`astra-p-checkin-btn${checkedToday ? ' is-done' : ''}${checking ? ' is-busy' : ''}`}
          >
            {checking ? (
              <Loader2 className='astra-p-spin' />
            ) : checkedToday ? (
              <Check />
            ) : (
              <CalendarCheck />
            )}
            {checking ? '签到中…' : checkedToday ? '今日已签到' : `立即签到 +${reward} 积分`}
          </button>
          {note ? (
            <div className={`astra-p-wallet-note is-${note.tone}`}>{note.text}</div>
          ) : (
            <div className='astra-p-wallet-hint'>
              {checkedToday ? '明天再来，继续累计连续签到' : '每日 0 点重置 · 按北京时间'}
            </div>
          )}
        </div>
      </section>

      {loadError ? (
        <div className='astra-p-error'>
          <span>{loadError}</span>
          <button type='button' onClick={() => void load()}>
            重试
          </button>
        </div>
      ) : null}

      <div className='astra-p-grid'>
        <section className='astra-p-card astra-p-cal' aria-label='签到日历'>
          <div className='astra-p-card-head'>
            <div>
              <h2>
                {currentMonth.y} 年 {currentMonth.m} 月
              </h2>
              <p>
                本月已签到 <b>{monthCheckedCount}</b> 天
                {streak > 0 ? ` · 连续 ${streak} 天` : ' · 从今天开始积累'}
              </p>
            </div>
            <div className='astra-p-month-nav'>
              <button type='button' onClick={() => shiftMonth(-1)} aria-label='上个月'>
                <ChevronLeft />
              </button>
              <button
                type='button'
                onClick={() => shiftMonth(1)}
                disabled={nextDisabled}
                aria-label='下个月'
              >
                <ChevronRight />
              </button>
            </div>
          </div>

          <div className='astra-p-weekdays' aria-hidden='true'>
            {['一', '二', '三', '四', '五', '六', '日'].map((w) => (
              <span key={w}>{w}</span>
            ))}
          </div>
          <div className='astra-p-days'>
            {Array.from({ length: firstOffset }).map((_, i) => (
              <span key={`empty-${i}`} className='astra-p-day astra-p-day-empty' aria-hidden='true' />
            ))}
            {Array.from({ length: daysInMonth }).map((_, i) => {
              const day = i + 1
              const dateStr = `${monthPrefix}-${pad2(day)}`
              const isChecked = checkedDates.has(dateStr)
              const isToday = dateStr === todayStr
              const isFuture = dateStr > todayStr
              return (
                <div
                  key={dateStr}
                  className={`astra-p-day${isChecked ? ' is-checked' : ''}${isToday ? ' is-today' : ''}${isFuture ? ' is-future' : ''}`}
                  aria-label={`${dateStr}${isChecked ? ' 已签到' : ''}${isToday ? ' 今天' : ''}`}
                >
                  <span>{day}</span>
                  {isChecked ? (
                    <span className='astra-p-day-check' aria-hidden='true'>
                      <Check />
                    </span>
                  ) : null}
                </div>
              )
            })}
          </div>

          <div className='astra-p-cal-foot'>
            <div className='astra-p-legend'>
              <span>
                <i className='astra-p-dot' />
                已签到
              </span>
              <span>
                <i className='astra-p-dot is-today' />
                今天
              </span>
              <span>
                <i className='astra-p-dot is-future' />
                未到日期
              </span>
            </div>
            <span>每日签到 +{reward} 积分</span>
          </div>
        </section>

        <div className='astra-p-side'>
          <section className='astra-p-card' aria-label='积分用途'>
            <div className='astra-p-card-head'>
              <div>
                <h2>积分怎么用</h2>
                <p>签到攒下的积分，让免费模型继续跑。</p>
              </div>
            </div>

            <div className='astra-p-benefit'>
              <span className='astra-p-benefit-icon'>
                <Layers />
              </span>
              <div className='astra-p-benefit-body'>
                <div className='astra-p-benefit-title'>
                  免费模型加量
                  <span className='astra-p-tag'>1 积分 / 次</span>
                </div>
                <p className='astra-p-benefit-desc'>
                  登录用户每天所有免费模型合计 {data?.free_daily_limit ?? 20} 次免费；用完后自动用积分继续调用（每天最多加量 100 条），不扣余额。
                </p>
                <div className='astra-p-benefit-actions'>
                  <a href='/models?costType=free' className='astra-p-link'>
                    去模型广场使用
                    <ArrowRight />
                  </a>
                </div>
              </div>
            </div>

            <div className='astra-p-benefit'>
              <span className='astra-p-benefit-icon is-green'>
                <Gift />
              </span>
              <div className='astra-p-benefit-body'>
                <div className='astra-p-benefit-title'>
                  共建免费池
                  <span className='astra-p-tag is-green'>审核通过 +100 积分</span>
                </div>
                <p className='astra-p-benefit-desc'>
                  分享可用的免费平台 Key 或中转服务，审核通过后奖励 100 积分，并额外获得站内体验额度。
                </p>
                <div className='astra-p-benefit-actions'>
                  <a href='/models?costType=free' className='astra-p-link'>
                    去模型广场提交
                    <ArrowRight />
                  </a>
                </div>
              </div>
            </div>
          </section>

          <section className='astra-p-card astra-p-rules' aria-label='签到规则'>
            <div className='astra-p-card-head'>
              <div>
                <h2>签到规则</h2>
                <p>几条小说明，避免签到踩坑。</p>
              </div>
              <CalendarCheck size={17} style={{ color: 'var(--astra-p-gold)', flex: 'none' }} />
            </div>
            <ul className='astra-p-rules-list'>
              <li>
                <span className='astra-p-rule-num'>1</span>
                <span>每天可签到 1 次，每次 +{reward} 积分；按北京时间自然日 0 点重置。</span>
              </li>
              <li>
                <span className='astra-p-rule-num'>2</span>
                <span>连续签到会累计天数，中断后从第 1 天重新计算，已获得的积分不会清零。</span>
              </li>
              <li>
                <span className='astra-p-rule-num'>3</span>
                <span>积分仅用于站内免费模型加量等活动权益，不可提现、不可转让。</span>
              </li>
            </ul>
          </section>
        </div>
      </div>

      {loading && !data ? (
        <div className='astra-p-error' style={{ justifyContent: 'center' }} aria-live='polite'>
          <Info size={15} />
          正在加载签到信息…
        </div>
      ) : null}
    </main>
  )
}

