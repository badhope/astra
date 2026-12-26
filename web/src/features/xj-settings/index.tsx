import { Link, Outlet, useRouterState } from '@tanstack/react-router'
import {
  Bell,
  Check,
  Loader2,
  Mail,
  Save,
  ShieldCheck,
  SlidersHorizontal,
  User,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { SectionPageLayout } from '@/components/layout/components/section-page-layout'
import { ThemeSwitch } from '@/components/theme-switch'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { useStatus } from '@/hooks/use-status'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

import { AccountActionCard } from '@/features/security/components/account-action-card'
import { AccessTokensCard } from '@/features/security/components/access-tokens-card'
import { AgentQuotaCard } from './agent-quota-card'
import { AccountBindings } from '@/features/security/components/account-bindings'
import { LoginSessionsCard } from '@/features/security/components/login-sessions-card'
import { PasskeyCard } from '@/features/security/components/passkey-card'
import { PrivacyCard } from '@/features/security/components/privacy-card'
import { TwoFACard } from '@/features/security/components/two-fa-card'
import { LanguagePreferencesCard } from '@/features/profile/components/language-preferences-card'
import { ProfileHeader } from '@/features/profile/components/profile-header'
import { updateUserProfile, updateUserSettings } from '@/features/profile/api'
import { useProfile } from '@/features/profile/hooks/use-profile'
import { normalizeUserSettings } from '@/features/profile/lib/user-settings'
import {
  formatQuota,
  parseQuotaFromDollars,
  quotaUnitsToDollars,
} from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'

const TABS = [
  { to: '/settings/profile', label: '资料', icon: User },
  { to: '/settings/security', label: '安全', icon: ShieldCheck },
  { to: '/settings/notifications', label: '通知', icon: Bell },
  { to: '/settings/preferences', label: '偏好', icon: SlidersHorizontal },
] as const

export function SettingsLayout() {
  const pathname = useRouterState({ select: (s) => s.location.pathname })

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>设置</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='xjv-settings-wrap'>
          <nav aria-label='设置导航' className='xjv-settings-tabs'>
            {TABS.map((tab) => {
              const Icon = tab.icon
              const active = pathname === tab.to || pathname.startsWith(`${tab.to}/`)
              return (
                <Link
                  key={tab.to}
                  to={tab.to}
                  className={cn(active && 'active')}
                >
                  <Icon className='h-4 w-4 shrink-0' />
                  {tab.label}
                </Link>
              )
            })}
          </nav>
          <Outlet />
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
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
    <div className='space-y-4'>
      <ProfileHeader profile={profile} loading={loading} />
      <AgentQuotaCard />
      <Card className='rounded-2xl gap-0 overflow-hidden py-0 shadow-sm'>
        <CardHeader className='border-b p-4 !pb-4'>
          <CardTitle className='text-base'>基本资料</CardTitle>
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
                <div className='text-sm text-muted-foreground'>
                  {profile?.email || '未绑定邮箱'}
                  <span className='ml-2 text-xs'>可在「安全」页绑定或更换</span>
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
      <p className='text-muted-foreground text-xs'>
        如需查看余额、充值或卡密兑换，请前往
        <Link to='/wallet' className='text-primary mx-1 hover:underline'>钱包</Link>；
        API 密钥与用量日志在
        <Link to='/developer' className='text-primary mx-1 hover:underline'>接入中心</Link>。
      </p>
    </div>
  )
}

export function SettingsSecurity() {
  const { profile, loading, refreshProfile, fetchProfile } = useProfile()

  if (loading) {
    return (
      <div className='space-y-3'>
        <Skeleton className='h-20 w-full rounded-2xl' />
        <Skeleton className='h-20 w-full rounded-2xl' />
        <Skeleton className='h-32 w-full rounded-2xl' />
      </div>
    )
  }
  if (!profile) {
    return (
      <div className='rounded-2xl border border-border bg-card p-4'>
        <Button variant='outline' onClick={() => void fetchProfile()}>重新加载</Button>
      </div>
    )
  }

  return (
    <div className='space-y-4'>
      <section className='space-y-2'>
        <h2 className='px-1 text-sm font-semibold text-foreground'>登录与密码</h2>
        <AccountActionCard
          action='password'
          username={profile.username}
          hasPassword={profile.has_password}
          onUpdate={refreshProfile}
        />
      </section>
      <section className='space-y-2'>
        <h2 className='px-1 text-sm font-semibold text-foreground'>账号绑定</h2>
        <div className='rounded-2xl border border-border bg-card p-3 shadow-sm'>
          <AccountBindings profile={profile} onUpdate={refreshProfile} />
        </div>
      </section>
      <section className='space-y-2'>
        <TwoFACard loading={loading} />
      </section>
      <section className='space-y-2'>
        <PasskeyCard loading={loading} />
      </section>
      <section className='space-y-2'>
        <LoginSessionsCard />
      </section>
      <section className='space-y-2'>
        <PrivacyCard profile={profile} onUpdate={refreshProfile} />
      </section>
      <section className='space-y-2'>
        <h2 className='px-1 text-sm font-semibold text-foreground'>全局访问令牌（仅用于管理 API）</h2>
        <Link to='/settings/access' className='x6-setting-link-row'>
          <span className='x6-ico'><ShieldCheck className='h-4 w-4' /></span>
          <span>
            <b>管理全局访问令牌</b>
            <small>用于脚本或 CLI 调用本站管理接口（/api/...），不能调用模型或聊天；模型调用请用「API 密钥」。普通用户无需使用。</small>
          </span>
          <span className='x6-setting-link-go'>去设置 →</span>
        </Link>
      </section>
      <section className='space-y-2'>
        <h2 className='px-1 text-sm font-semibold text-foreground'>账号操作</h2>
        <AccountActionCard action='delete' username={profile.username} />
      </section>
    </div>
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
    <div className='space-y-4'>
      <Card className='rounded-2xl gap-0 overflow-hidden py-0 shadow-sm'>
        <CardHeader className='border-b p-4 !pb-4'>
          <CardTitle className='flex items-center gap-2 text-base'>
            <Bell className='h-4 w-4 text-primary' />
            站内通知
          </CardTitle>
        </CardHeader>
        <CardContent className='p-4'>
          <div className='flex items-center gap-2.5 text-sm'>
            <Check className='h-4 w-4 text-emerald-600' />
            <span>已开启</span>
          </div>
          <p className='text-muted-foreground mt-1.5 text-xs leading-relaxed'>
            系统公告、余额提醒与账号安全提醒会显示在页面右上角的铃铛里，始终免费开启。
          </p>
        </CardContent>
      </Card>

      <Card className='rounded-2xl gap-0 overflow-hidden py-0 shadow-sm'>
        <CardHeader className='border-b p-4 !pb-4'>
          <CardTitle className='flex items-center gap-2 text-base'>
            <Mail className='h-4 w-4 text-primary' />
            邮箱提醒
          </CardTitle>
          <p className='text-muted-foreground text-xs'>只保留邮箱一种推送方式，配置更简单。</p>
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
                      <p className='text-muted-foreground text-xs'>余额低于阈值时发送一封提醒邮件，不会重复打扰。</p>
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
    </div>
  )
}

export function SettingsPreferences() {
  const { profile, loading, refreshProfile } = useProfile()

  return (
    <div className='space-y-4'>
      <LanguagePreferencesCard profile={profile} onProfileUpdate={refreshProfile} />
      <Card className='rounded-2xl gap-0 overflow-hidden py-0 shadow-sm'>
        <CardHeader className='border-b p-4 !pb-4'>
          <CardTitle className='text-base'>界面主题</CardTitle>
          <p className='text-muted-foreground text-xs'>跟随你的设备或手动切换浅色 / 深色。</p>
        </CardHeader>
        <CardContent className='flex items-center justify-between gap-3 p-4'>
          <div className='text-sm text-muted-foreground'>
            {loading ? <Skeleton className='h-4 w-32' /> : '当前登录：' + (profile?.display_name || profile?.username || '')}
          </div>
          <ThemeSwitch />
        </CardContent>
      </Card>
      <p className='text-muted-foreground text-xs'>
        模型 API 接入信息与 API 密钥在
        <Link to='/developer/keys' className='text-primary mx-1 hover:underline'>API 密钥</Link>
        页管理；管理接口用的全局访问令牌在「设置 → 安全 → 全局访问令牌」单独管理。
      </p>
    </div>
  )
}


export function SettingsAccess() {
  return (
    <div className='xjv-settings-wrap'>
      <div className='x6-page'>
        <header className='x6-page-head'>
          <div className='x6-page-head-main'>
            <span className='x6-kicker'>仅用于管理 API</span>
            <h1>全局访问令牌</h1>
            <p>
              用于脚本、CLI 或外部工具调用本站管理接口（<code>/api/...</code>，例如自动化管理密钥、查询账户信息等），权限按需勾选。
              <b>它不是模型 API 密钥，不能用来调用模型或聊天</b>；调用模型请使用
              <Link to='/developer/keys' className='text-primary mx-1 hover:underline'>API 密钥</Link>
              普通用户无需创建。
            </p>
          </div>
        </header>
        <div className='x6-access-tokens'>
          <AccessTokensCard />
        </div>
      </div>
    </div>
  )
}
