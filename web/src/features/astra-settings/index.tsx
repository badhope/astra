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
import { Link, Outlet, useNavigate, useRouterState } from '@tanstack/react-router'
import {
  ArrowLeft,
  Bell,
  ChevronRight,
  Fingerprint,
  Gauge,
  KeyRound,
  Link2,
  LockKeyhole,
  MonitorSmartphone,
  Save,
  Search,
  ShieldCheck,
  SlidersHorizontal,
  Terminal,
  User,
  UserX,
  WalletCards,
  Loader2,
} from 'lucide-react'
import { useEffect, useMemo, useState, type ComponentType, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ThemeSwitch } from '@/components/theme-switch'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { useMediaQuery } from '@/hooks/use-media-query'
import { useStatus } from '@/hooks/use-status'
import { formatQuota, parseQuotaFromDollars, quotaUnitsToDollars } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { getRoleLabel } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { LanguagePreferencesCard } from '@/features/profile/components/language-preferences-card'
import { ProfileHeader } from '@/features/profile/components/profile-header'
import { updateUserProfile, updateUserSettings } from '@/features/profile/api'
import { useProfile } from '@/features/profile/hooks/use-profile'
import { normalizeUserSettings } from '@/features/profile/lib/user-settings'
import { AccessTokensCard } from '@/features/security/components/access-tokens-card'
import { AccountActionCard } from '@/features/security/components/account-action-card'
import { AccountBindings } from '@/features/security/components/account-bindings'
import { LoginSessionsCard } from '@/features/security/components/login-sessions-card'
import { PasskeyCard } from '@/features/security/components/passkey-card'
import { PrivacyCard } from '@/features/security/components/privacy-card'
import { TwoFACard } from '@/features/security/components/two-fa-card'

import { AgentQuotaCard } from './agent-quota-card'

type SettingsNavItem = {
  to:
    | '/settings/profile'
    | '/settings/usage'
    | '/settings/bindings'
    | '/settings/password'
    | '/settings/two-factor'
    | '/settings/passkeys'
    | '/settings/sessions'
    | '/settings/privacy'
    | '/settings/access'
    | '/settings/notifications'
    | '/settings/preferences'
    | '/settings/account'
  label: string
  description: string
  icon: ComponentType<{ className?: string }>
}

type SettingsNavGroup = {
  label: string
  items: SettingsNavItem[]
}

const SETTINGS_NAV_GROUPS: SettingsNavGroup[] = [
  {
    label: '账户',
    items: [
      {
        to: '/settings/profile',
        label: '个人资料',
        description: '头像、昵称与账号基本信息',
        icon: User,
      },
      {
        to: '/settings/usage',
        label: '额度与用量',
        description: '余额、消耗与 Agent 资源额度',
        icon: Gauge,
      },
      {
        to: '/settings/bindings',
        label: '账号绑定',
        description: '管理邮箱等登录方式',
        icon: Link2,
      },
    ],
  },
  {
    label: '安全与隐私',
    items: [
      {
        to: '/settings/password',
        label: '登录密码',
        description: '设置或修改登录密码',
        icon: KeyRound,
      },
      {
        to: '/settings/two-factor',
        label: '两步验证',
        description: '使用验证器保护账号',
        icon: ShieldCheck,
      },
      {
        to: '/settings/passkeys',
        label: '通行密钥',
        description: '使用指纹、面容或设备解锁登录',
        icon: Fingerprint,
      },
      {
        to: '/settings/sessions',
        label: '登录设备',
        description: '查看并退出已登录的设备',
        icon: MonitorSmartphone,
      },
      {
        to: '/settings/privacy',
        label: '隐私设置',
        description: '管理数据与隐私选项',
        icon: LockKeyhole,
      },
      {
        to: '/settings/access',
        label: '全局访问令牌',
        description: '用于脚本和 CLI 调用管理接口',
        icon: Terminal,
      },
    ],
  },
  {
    label: '偏好',
    items: [
      {
        to: '/settings/preferences',
        label: '外观与语言',
        description: '主题、语言和界面偏好',
        icon: SlidersHorizontal,
      },
      {
        to: '/settings/notifications',
        label: '通知',
        description: '站内通知与余额邮件提醒',
        icon: Bell,
      },
    ],
  },
  {
    label: '其他',
    items: [
      {
        to: '/settings/account',
        label: '账号操作',
        description: '删除账号等敏感操作',
        icon: UserX,
      },
    ],
  },
]

function SettingsPage({
  title,
  description,
  children,
}: {
  title: string
  description: string
  children: ReactNode
}) {
  return (
    <section className='settings-panel'>
      <header className='settings-page-head'>
        <h1>{title}</h1>
        <p>{description}</p>
      </header>
      <div className='settings-page-body'>{children}</div>
    </section>
  )
}

export function SettingsLayout() {
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const [query, setQuery] = useState('')
  const authUser = useAuthStore((s) => s.auth.user)

  const currentItem = useMemo(
    () =>
      SETTINGS_NAV_GROUPS.flatMap((g) => g.items).find(
        (item) => pathname === item.to || pathname.startsWith(`${item.to}/`)
      ),
    [pathname]
  )

  // ZCode 参照：SettingsPage.tsx + settings-search —— 导航可搜索，按标题与说明过滤。
  const filteredGroups = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return SETTINGS_NAV_GROUPS
    return SETTINGS_NAV_GROUPS.map((group) => ({
      ...group,
      items: group.items.filter((item) =>
        `${item.label} ${item.description}`.toLowerCase().includes(q)
      ),
    })).filter((group) => group.items.length > 0)
  }, [query])

  const flatItems = useMemo(() => SETTINGS_NAV_GROUPS.flatMap((g) => g.items), [])
  const accountName = authUser?.display_name || authUser?.username || '账户'
  const accountEmail = authUser?.email || authUser?.username || ''
  const initial = accountName.slice(0, 1).toUpperCase()

  const navItemClass = (active: boolean) =>
    `flex h-8 shrink-0 items-center gap-2 rounded-lg px-2.5 text-ui-base transition-colors ${
      active
        ? 'bg-selected font-medium text-foreground'
        : 'text-foreground-subtle hover:bg-hover hover:text-foreground'
    }`

  return (
    <div className='bg-sidebar text-foreground flex h-dvh w-full flex-col lg:flex-row'>
      {/* 桌面设置侧栏：ZCode SettingsPage 268px 分组导航 */}
      <aside className='hidden min-w-0 shrink-0 lg:flex lg:w-[268px] lg:flex-col'>
        <div className='flex h-12 shrink-0 items-center px-4'>
          <span className='text-ui-base font-semibold tracking-tight text-foreground'>Astra</span>
          <span className='text-ui-caption ml-2 text-foreground-subtlest'>设置</span>
        </div>
        <div className='px-2 pb-3'>
          <Link
            to='/'
            className='bg-surface text-foreground-subtle hover:bg-surface-hover hover:text-foreground flex h-9 items-center gap-2 rounded-xl px-2.5 text-ui-base transition-colors'
          >
            <ArrowLeft className='size-4' />
            返回工作区
          </Link>
        </div>
        <div className='px-3 pb-3'>
          <div className='relative'>
            <Search className='text-foreground-subtlest pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2' />
            <input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder='搜索设置'
              aria-label='搜索设置'
              className='border-border bg-card text-foreground placeholder:text-foreground-subtlest focus:border-brand h-8 w-full rounded-lg border pl-8 pr-2 text-ui-caption outline-none'
            />
          </div>
        </div>
        <nav aria-label='设置分类' className='min-h-0 flex-1 overflow-y-auto px-2 pb-3'>
          {filteredGroups.length === 0 ? (
            <p className='text-foreground-subtlest px-2.5 py-4 text-ui-caption'>没有匹配的设置</p>
          ) : (
            <div className='space-y-4'>
              {filteredGroups.map((group) => (
                <div key={group.label} role='group' aria-label={group.label} className='space-y-1'>
                  <div className='text-foreground-subtlest px-2.5 pb-1 text-ui-sm font-medium'>
                    {group.label}
                  </div>
                  {group.items.map((item) => {
                    const Icon = item.icon
                    const active = pathname === item.to || pathname.startsWith(`${item.to}/`)
                    return (
                      <Link key={item.to} to={item.to} className={`${navItemClass(active)} shrink-0 whitespace-nowrap`} aria-current={active ? 'page' : undefined}>
                        <Icon className='size-4 shrink-0' />
                        <span className='truncate'>{item.label}</span>
                      </Link>
                    )
                  })}
                </div>
              ))}
            </div>
          )}
        </nav>
        <div className='border-border flex items-center gap-2 border-t px-3 py-3'>
          <span className='bg-primary text-primary-foreground flex size-6 shrink-0 items-center justify-center rounded-full text-ui-sm font-medium'>
            {initial}
          </span>
          <div className='min-w-0 flex-1'>
            <div className='truncate text-ui-caption font-medium text-foreground'>{accountName}</div>
            <div className='text-foreground-subtlest truncate text-ui-xs'>{accountEmail}</div>
          </div>
        </div>
      </aside>

      <section className='flex min-h-0 min-w-0 flex-1 flex-col'>
        <div className='hidden h-1 shrink-0 lg:block' />
        <div className='border-border bg-background relative flex min-h-0 flex-1 flex-col border-b lg:mb-1 lg:mr-1 lg:rounded-xl lg:border'>
          {/* 桌面面包屑：设置 / 当前页 */}
          <header className='border-border hidden h-12 shrink-0 items-center gap-1.5 border-b px-4 text-ui-caption text-foreground-subtle lg:flex'>
            <span>设置</span>
            {currentItem ? (
              <>
                <ChevronRight className='size-3.5 text-foreground-subtlest' />
                <span className='font-medium text-foreground'>{currentItem.label}</span>
              </>
            ) : null}
          </header>

          {/* 移动端：ZCode compact-web 横向滚动导航 */}
          <div className='border-border bg-sidebar astra-mobile-tab-scroll flex shrink-0 items-center gap-1 overflow-x-auto border-b px-2 py-1.5 lg:hidden'>
            <Link
              to='/'
              aria-label='返回工作区'
              className='text-foreground-subtle hover:bg-hover hover:text-foreground flex size-8 shrink-0 items-center justify-center rounded-lg'
            >
              <ArrowLeft className='size-4' />
            </Link>
            {flatItems.map((item) => {
              const Icon = item.icon
              const active = pathname === item.to || pathname.startsWith(`${item.to}/`)
              return (
                <Link key={item.to} to={item.to} className={navItemClass(active)} aria-current={active ? 'page' : undefined}>
                  <Icon className='size-3.5 shrink-0' />
                  <span>{item.label}</span>
                </Link>
              )
            })}
          </div>

          <main className='min-h-0 flex-1 overflow-y-auto [scrollbar-gutter:stable]'>
            <div className='mx-auto flex w-full max-w-[760px] flex-col gap-6 px-4 py-5 lg:px-8 lg:py-8'>
              <Outlet />
            </div>
          </main>
        </div>
      </section>
    </div>
  )
}

export function SettingsHome() {
  const { profile, loading } = useProfile()
  const authUser = useAuthStore((s) => s.auth.user)
  const name = profile?.display_name || profile?.username || authUser?.display_name || authUser?.username || '账户'
  const email = profile?.email || profile?.username || authUser?.email || ''
  const role = profile?.role ?? authUser?.role
  const avatar = (name || 'U').slice(0, 1).toUpperCase()

  return (
    <section className='settings-panel'>
      <header className='settings-page-head'>
        <h1>设置</h1>
        <p>管理账号、安全、通知与体验偏好。</p>
      </header>

      <Link to='/settings/profile' className='settings-home-account'>
        <span className='settings-home-avatar'>{avatar}</span>
        <span className='settings-home-account-text'>
          <b>{loading ? '加载中…' : name}</b>
          <small>
            {loading ? '正在读取账号信息' : email}
            {role !== undefined ? ` · ${getRoleLabel(role)}` : ''}
          </small>
        </span>
        <span className='settings-home-account-action'>
          编辑资料
          <ChevronRight className='h-4 w-4' />
        </span>
      </Link>

      <div className='settings-home-groups'>
        {SETTINGS_NAV_GROUPS.map((group) => (
          <section className='settings-home-group' key={group.label}>
            <h2>{group.label}</h2>
            <div className='settings-home-list'>
              {group.items.map((item) => {
                const Icon = item.icon
                return (
                  <Link key={item.to} to={item.to} className='settings-home-row'>
                    <span className='settings-home-icon'>
                      <Icon className='h-4 w-4' />
                    </span>
                    <span className='settings-home-row-text'>
                      <b>{item.label}</b>
                      <small>{item.description}</small>
                    </span>
                    <ChevronRight className='settings-home-chevron h-4 w-4' />
                  </Link>
                )
              })}
            </div>
          </section>
        ))}
      </div>
    </section>
  )
}

export function SettingsIndex() {
  const isDesktop = useMediaQuery('(min-width: 861px)')
  const navigate = useNavigate()

  useEffect(() => {
    if (isDesktop) {
      void navigate({ to: '/settings/profile', replace: true })
    }
  }, [isDesktop, navigate])

  if (isDesktop) return null
  return <SettingsHome />
}

export function SettingsProfile() {
  const { profile, loading, refreshProfile } = useProfile()
  const [displayName, setDisplayName] = useState('')
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    if (profile) {
      setDisplayName(profile.display_name || profile.username || '')
    }
  }, [profile])

  const handleSave = async () => {
    const next = displayName.trim()
    if (!next) {
      toast.error('显示名称不能为空')
      return
    }
    try {
      setSaving(true)
      const res = await updateUserProfile({ display_name: next })
      if (res.success) {
        toast.success('资料已保存')
        refreshProfile()
        const auth = useAuthStore.getState().auth
        if (auth.user) {
          auth.setUser({ ...auth.user, display_name: next })
        }
      } else {
        handleServerError(res, '保存失败')
      }
    } catch (error) {
      handleServerError(error, '保存失败')
    } finally {
      setSaving(false)
    }
  }

  return (
    <SettingsPage title='个人资料' description='管理你的头像、昵称和账号基本信息。'>
      <ProfileHeader profile={profile} loading={loading} />
      <Card className='gap-0 overflow-hidden py-0'>
        <CardHeader className='border-b p-4 !pb-4'>
          <CardTitle className='text-base'>基本信息</CardTitle>
          <p className='text-muted-foreground text-xs'>用户名不可修改；显示名称会出现在对话与记录中。</p>
        </CardHeader>
        <CardContent className='space-y-4 p-4'>
          {loading ? (
            <div className='space-y-3'>
              <Skeleton className='h-10 w-full' />
              <Skeleton className='h-10 w-full' />
            </div>
          ) : (
            <>
              <div className='grid gap-1.5'>
                <Label htmlFor='settings-username'>用户名</Label>
                <Input id='settings-username' value={profile?.username ?? ''} disabled className='h-10' />
              </div>
              <div className='grid gap-1.5'>
                <Label htmlFor='settings-display-name'>显示名称</Label>
                <Input
                  id='settings-display-name'
                  value={displayName}
                  onChange={(e) => setDisplayName(e.target.value)}
                  placeholder='输入显示名称'
                  className='h-10'
                  maxLength={40}
                />
              </div>
              <div className='grid gap-1.5'>
                <Label>邮箱</Label>
                <div className='text-muted-foreground flex flex-wrap items-center gap-2 text-sm'>
                  <span>{profile?.email || '未绑定邮箱'}</span>
                  <Link to='/settings/bindings' className='settings-inline-link'>
                    管理绑定
                  </Link>
                </div>
              </div>
              <div className='flex justify-end pt-1'>
                <Button type='button' onClick={() => void handleSave()} disabled={saving || loading}>
                  {saving ? <Loader2 className='h-4 w-4 animate-spin' /> : <Save className='h-4 w-4' />}
                  {saving ? '保存中…' : '保存资料'}
                </Button>
              </div>
            </>
          )}
        </CardContent>
      </Card>
    </SettingsPage>
  )
}

function SettingsQuickLinks() {
  const links = [
    { to: '/wallet' as const, label: '钱包与用量', description: '余额、充值、兑换与消费记录', icon: WalletCards },
    { to: '/points' as const, label: '签到积分', description: '每日签到与积分明细', icon: Gauge },
    { to: '/developer/usage' as const, label: 'API 调用日志', description: '查看每次请求的模型、Token 与费用', icon: Terminal },
  ]
  return (
    <div className='settings-link-list'>
      {links.map((item) => {
        const Icon = item.icon
        return (
          <Link key={item.to} to={item.to} className='settings-link-row'>
            <span className='settings-home-icon'>
              <Icon className='h-4 w-4' />
            </span>
            <span className='settings-home-row-text'>
              <b>{item.label}</b>
              <small>{item.description}</small>
            </span>
            <ChevronRight className='settings-home-chevron h-4 w-4' />
          </Link>
        )
      })}
    </div>
  )
}

export function SettingsUsage() {
  return (
    <SettingsPage title='额度与用量' description='查看当前余额、累计消耗、API 请求与 Agent 资源额度。'>
      <AgentQuotaCard />
      <SettingsQuickLinks />
    </SettingsPage>
  )
}

export function SettingsBindings() {
  const { profile, loading, refreshProfile } = useProfile()
  let content: ReactNode
  if (loading) {
    content = <Skeleton className='h-40 w-full rounded-xl' />
  } else if (!profile) {
    content = (
      <div className='rounded-xl border border-border bg-card p-4'>
        <Button variant='outline' onClick={() => void refreshProfile()}>重新加载</Button>
      </div>
    )
  } else {
    content = (
      <div className='settings-bindings-card rounded-xl border border-border bg-card p-2'>
        <AccountBindings profile={profile} onUpdate={refreshProfile} />
      </div>
    )
  }
  return (
    <SettingsPage title='账号绑定' description='管理登录邮箱等账号绑定方式。'>
      {content}
    </SettingsPage>
  )
}

export function SettingsPassword() {
  const { profile, loading, refreshProfile } = useProfile()
  let content: ReactNode
  if (loading) {
    content = <Skeleton className='h-24 w-full rounded-xl' />
  } else if (!profile) {
    content = (
      <div className='rounded-xl border border-border bg-card p-4'>
        <Button variant='outline' onClick={() => void refreshProfile()}>重新加载</Button>
      </div>
    )
  } else {
    content = (
      <>
        <AccountActionCard
          action='password'
          username={profile.username}
          hasPassword={profile.has_password}
          onUpdate={refreshProfile}
        />
        <div className='settings-related'>
          <h2>相关安全设置</h2>
          <div className='settings-link-list'>
            {[
              { to: '/settings/two-factor' as const, label: '两步验证', description: '使用验证器 App 增加一层保护', icon: ShieldCheck },
              { to: '/settings/passkeys' as const, label: '通行密钥', description: '使用指纹、面容或设备 PIN 登录', icon: Fingerprint },
              { to: '/settings/sessions' as const, label: '登录设备', description: '检查并退出不认识的登录会话', icon: MonitorSmartphone },
            ].map((item) => {
              const Icon = item.icon
              return (
                <Link key={item.to} to={item.to} className='settings-link-row'>
                  <span className='settings-home-icon'>
                    <Icon className='h-4 w-4' />
                  </span>
                  <span className='settings-home-row-text'>
                    <b>{item.label}</b>
                    <small>{item.description}</small>
                  </span>
                  <ChevronRight className='settings-home-chevron h-4 w-4' />
                </Link>
              )
            })}
          </div>
        </div>
      </>
    )
  }
  return (
    <SettingsPage title='登录密码' description='定期更新密码，或为通过其他方式登录的账号补充密码。'>
      {content}
    </SettingsPage>
  )
}

export function SettingsTwoFactor() {
  const { loading } = useProfile()
  return (
    <SettingsPage title='两步验证' description='登录时再输入一次动态验证码，降低密码泄露带来的风险。'>
      {loading ? <Skeleton className='h-32 w-full rounded-xl' /> : <TwoFACard loading={loading} />}
    </SettingsPage>
  )
}

export function SettingsPasskeys() {
  const { loading } = useProfile()
  return (
    <SettingsPage title='通行密钥' description='使用设备自带的指纹、面容或 PIN 快速、安全地登录。'>
      {loading ? <Skeleton className='h-32 w-full rounded-xl' /> : <PasskeyCard loading={loading} />}
    </SettingsPage>
  )
}

export function SettingsSessions() {
  return (
    <SettingsPage title='登录设备' description='查看当前账号登录过的设备，并退出不认识的会话。'>
      <LoginSessionsCard />
    </SettingsPage>
  )
}

export function SettingsPrivacy() {
  const { profile, loading, refreshProfile } = useProfile()
  let content: ReactNode = null
  if (loading) content = <Skeleton className='h-32 w-full rounded-xl' />
  else if (profile) content = <PrivacyCard profile={profile} onUpdate={refreshProfile} />
  return (
    <SettingsPage title='隐私设置' description='控制账号数据的展示与使用偏好。'>
      {content}
    </SettingsPage>
  )
}

export function SettingsAccess() {
  return (
    <SettingsPage
      title='全局访问令牌'
      description='用于脚本、CLI 或外部工具调用本站管理接口（/api/...），权限按需勾选。'
    >
      <p className='settings-note'>
        它不是模型 API 密钥，不能用来调用模型或聊天；调用模型请前往
        <Link to='/developer/keys' className='settings-inline-link mx-1'>API 密钥</Link>
        创建普通密钥。普通用户无需创建全局令牌。
      </p>
      <div className='x6-access-tokens'>
        <AccessTokensCard />
      </div>
    </SettingsPage>
  )
}

export function SettingsNotifications() {
  const { t } = useTranslation()
  const { status } = useStatus()
  const { profile, loading, refreshProfile } = useProfile()
  const [email, setEmail] = useState('')
  const [enabled, setEnabled] = useState(true)
  const [threshold, setThreshold] = useState('')
  const [saving, setSaving] = useState(false)

  const siteEnabled = status?.quota_remind_enabled !== false
  const siteThreshold = status?.quota_remind_threshold ?? 342465

  useEffect(() => {
    if (profile?.setting) {
      const s = normalizeUserSettings(profile.setting)
      setEmail(s.notification_email || '')
      setEnabled(s.quota_warning_enabled ?? true)
      setThreshold(
        s.quota_warning_threshold
          ? String(quotaUnitsToDollars(s.quota_warning_threshold))
          : ''
      )
    }
  }, [profile])

  const handleSave = async () => {
    const numeric = threshold.trim() === '' ? 0 : Number(threshold)
    if (threshold.trim() !== '' && (!Number.isFinite(numeric) || numeric < 0)) {
      toast.error('请输入有效的金额阈值')
      return
    }
    try {
      setSaving(true)
      const res = await updateUserSettings({
        notify_type: 'email',
        notification_email: email.trim(),
        quota_warning_enabled: enabled,
        quota_warning_threshold: numeric === 0 ? 0 : parseQuotaFromDollars(numeric),
      })
      if (res.success) {
        toast.success('通知设置已保存')
        refreshProfile()
      } else {
        handleServerError(res, '保存失败')
      }
    } catch (error) {
      handleServerError(error, '保存失败')
    } finally {
      setSaving(false)
    }
  }

  return (
    <SettingsPage title='通知' description='选择接收站内消息和余额提醒的方式。'>
      <Card className='gap-0 overflow-hidden py-0'>
        <CardHeader className='border-b p-4 !pb-4'>
          <CardTitle className='flex items-center gap-2 text-base'>
            <Bell className='h-4 w-4 text-muted-foreground' />
            站内通知
          </CardTitle>
        </CardHeader>
        <CardContent className='p-4'>
          <div className='flex items-center gap-2.5 text-sm'>
            <span className='h-2 w-2 rounded-full bg-emerald-500' />
            <span>已开启</span>
          </div>
          <p className='text-muted-foreground mt-1.5 text-xs leading-relaxed'>
            系统公告、余额提醒与账号安全提醒会显示在页面右上角的铃铛里，始终免费开启。
          </p>
        </CardContent>
      </Card>

      <Card className='gap-0 overflow-hidden py-0'>
        <CardHeader className='border-b p-4 !pb-4'>
          <CardTitle className='text-base'>邮箱提醒</CardTitle>
          <p className='text-muted-foreground text-xs'>余额低于阈值时发送一封提醒邮件，不会重复打扰。</p>
        </CardHeader>
        <CardContent className='space-y-4 p-4'>
          {loading ? (
            <div className='space-y-3'>
              <Skeleton className='h-10 w-full' />
              <Skeleton className='h-10 w-full' />
            </div>
          ) : (
            <>
              {siteEnabled ? (
                <>
                  <div className='flex items-start justify-between gap-3 rounded-xl border border-border bg-muted/30 px-3.5 py-3'>
                    <div className='space-y-0.5'>
                      <Label htmlFor='notify-enabled' className='text-sm'>低余额提醒</Label>
                      <p className='text-muted-foreground text-xs'>余额低于阈值时发送提醒邮件。</p>
                    </div>
                    <Switch id='notify-enabled' checked={enabled} onCheckedChange={setEnabled} />
                  </div>
                  <div className='grid gap-1.5'>
                    <Label htmlFor='notify-email'>提醒邮箱</Label>
                    <Input
                      id='notify-email'
                      type='email'
                      value={email}
                      onChange={(e) => setEmail(e.target.value)}
                      placeholder='留空则使用账号绑定邮箱'
                      className='h-10'
                    />
                  </div>
                  <div className='grid gap-1.5'>
                    <Label htmlFor='notify-threshold'>余额低于（¥）</Label>
                    <Input
                      id='notify-threshold'
                      type='number'
                      min={0}
                      step={0.1}
                      value={threshold}
                      onChange={(e) => setThreshold(e.target.value)}
                      placeholder={quotaUnitsToDollars(siteThreshold).toFixed(2)}
                      className='h-10'
                    />
                    <p className='text-muted-foreground text-xs'>
                      留空则使用站点默认 {formatQuota(siteThreshold)}；例如填 5 表示余额低于 ¥5 时提醒。
                    </p>
                  </div>
                </>
              ) : (
                <p className='text-muted-foreground text-sm'>站点暂未开启余额邮件提醒，系统公告仍可在站内查看。</p>
              )}
              <div className='flex justify-end'>
                <Button type='button' onClick={() => void handleSave()} disabled={saving || loading || !siteEnabled}>
                  {saving ? <Loader2 className='h-4 w-4 animate-spin' /> : <Save className='h-4 w-4' />}
                  {saving ? '保存中…' : t('保存通知设置')}
                </Button>
              </div>
            </>
          )}
        </CardContent>
      </Card>
    </SettingsPage>
  )
}

export function SettingsPreferences() {
  const { profile, loading, refreshProfile } = useProfile()

  return (
    <SettingsPage title='外观与语言' description='选择界面主题、显示语言与账号偏好。'>
      <LanguagePreferencesCard profile={profile} onProfileUpdate={refreshProfile} />
      <Card className='gap-0 overflow-hidden py-0'>
        <CardHeader className='border-b p-4 !pb-4'>
          <CardTitle className='text-base'>界面主题</CardTitle>
          <p className='text-muted-foreground text-xs'>跟随你的设备或手动切换浅色 / 深色。</p>
        </CardHeader>
        <CardContent className='flex items-center justify-between gap-3 p-4'>
          <div className='text-sm text-muted-foreground'>
            {loading ? <Skeleton className='h-4 w-32' /> : `当前登录：${profile?.display_name || profile?.username || ''}`}
          </div>
          <ThemeSwitch />
        </CardContent>
      </Card>
    </SettingsPage>
  )
}

export function SettingsAccount() {
  const { profile, loading } = useProfile()
  let content: ReactNode = null
  if (loading) content = <Skeleton className='h-20 w-full rounded-xl' />
  else if (profile) content = <AccountActionCard action='delete' username={profile.username} />
  return (
    <SettingsPage title='账号操作' description='删除账号属于不可恢复操作，请谨慎处理。'>
      {content}
    </SettingsPage>
  )
}
