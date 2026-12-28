import {
  BookOpen,
  CalendarCheck,
  Clock,
  Home,
  Menu,
  MessageSquare,
  KeyRound,
  Layers,
  LogIn,
  Plug,
  Plus,
  Search,
  Settings,
  ShieldCheck,
  User,
  Wallet,
  X,
} from 'lucide-react'
import { useEffect, useMemo, useState, type ReactNode } from 'react'

import { RouterLink } from '@/components/router-link'
import { Drawer, DrawerContent } from '@/components/ui/drawer'
import { cn } from '@/lib/utils'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { NotificationBell } from '@/features/xj-notifications'

import { loadActive, loadConversations, saveActive } from '@/features/xj-chat/storage'
import type { Conversation } from '@/features/xj-chat/types'

export function AstraMark({ className = 'h-5 w-5' }: { className?: string }) {
  return (
    <svg viewBox='0 0 24 24' className={className} aria-hidden='true' fill='currentColor'>
      <path d='M12 2.8c.5 4.9 2.5 7.1 7.2 7.7v.9c-4.7.6-6.7 2.8-7.2 7.8h-.9c-.5-5-2.5-7.2-7.2-7.8v-.9c4.7-.6 6.7-2.8 7.2-7.7h.9z' />
    </svg>
  )
}

export type WorkspaceNavKey =
  | 'home'
  | 'chat'
  | 'tasks'
  | 'models'
  | 'points'
  | 'api'
  | 'apps'
  | 'wallet'
  | 'settings'
  | 'notifications'
  | 'admin'
  | 'doc'

export type WorkspaceNavItem = {
  key: WorkspaceNavKey
  label: string
  href: string
  icon: typeof Layers
  meta?: string
}

export const NAV_GROUPS: Array<{ label: string; items: WorkspaceNavItem[] }> = [
  {
    label: '工作台',
    items: [
      { key: 'home', label: '总览', href: '/', icon: Home },
      { key: 'chat', label: '对话', href: '/?view=chat', icon: MessageSquare },
      { key: 'tasks', label: 'Agent 任务', href: '/agent-tasks', icon: Clock },
    ],
  },
  {
    label: '探索',
    items: [
      { key: 'models', label: '模型广场', href: '/models', icon: Layers },
      { key: 'apps', label: '客户端工具', href: '/apps', icon: Plug, meta: '86' },
    ],
  },
  {
    label: '接入',
    items: [
      { key: 'api', label: '接入中心', href: '/developer', icon: KeyRound },
      { key: 'doc', label: 'API 文档', href: '/docs', icon: BookOpen },
    ],
  },
  {
    label: '账户',
    items: [
      { key: 'wallet', label: '钱包与用量', href: '/wallet', icon: Wallet },
      { key: 'points', label: '签到积分', href: '/points', icon: CalendarCheck },
    ],
  },
]

export const NAV_ITEMS: WorkspaceNavItem[] = NAV_GROUPS.flatMap((g) => g.items)

const PATH_META: Array<{ prefix: string; key: WorkspaceNavKey; title: string }> = [
  { prefix: '/agent-tasks', key: 'tasks', title: 'Agent 任务' },
  { prefix: '/models', key: 'models', title: '模型广场' },
  { prefix: '/docs', key: 'doc', title: 'API 文档' },
  { prefix: '/guide', key: 'doc', title: '新手指南' },
  { prefix: '/limits', key: 'models', title: '免费模型' },
  { prefix: '/tools', key: 'api', title: '在线工具台' },
  { prefix: '/developer', key: 'api', title: '接入中心' },
  { prefix: '/apps', key: 'apps', title: '客户端与工具' },
  { prefix: '/wallet', key: 'wallet', title: '钱包' },
  { prefix: '/settings', key: 'settings', title: '设置' },
  { prefix: '/notifications', key: 'notifications', title: '通知中心' },
  { prefix: '/about', key: 'doc', title: '关于' },
  { prefix: '/help', key: 'doc', title: '帮助' },
  { prefix: '/status', key: 'doc', title: '服务状态' },
  { prefix: '/support', key: 'doc', title: '工单' },
  { prefix: '/points', key: 'points', title: '签到积分' },
  { prefix: '/admin', key: 'admin', title: '管理后台' },
]

export function metaFromPath(pathname: string): { key: WorkspaceNavKey; title: string } {
  if (pathname === '/' || pathname === '') return { key: 'home', title: '总览' }
  const hit = PATH_META.find((m) => pathname === m.prefix || pathname.startsWith(`${m.prefix}/`))
  return hit ? { key: hit.key, title: hit.title } : { key: 'chat', title: 'Astra' }
}

function useBalanceCNY() {
  const user = useAuthStore((s) => s.auth.user)
  const quota = Number(user?.quota || 0)
  return { user, balance: ((quota / 500000) * 7.3).toFixed(2) }
}

function useSidebarConversations() {
  const user = useAuthStore((s) => s.auth.user)
  const [convs, setConvs] = useState<Conversation[]>([])
  const [activeId, setActiveId] = useState<string | null>(null)
  const scope = user?.id ? `u${user.id}` : 'guest'
  useEffect(() => {
    const read = () => {
      const list = loadConversations(scope)
        .filter((c) => c.turns.length > 0)
        .sort((a, b) => Number(Boolean(b.pinned)) - Number(Boolean(a.pinned)) || b.updatedAt - a.updatedAt)
        .slice(0, 8)
      setConvs(list)
      setActiveId(loadActive(scope))
    }
    read()
    window.addEventListener('storage', read)
    window.addEventListener('focus', read)
    return () => {
      window.removeEventListener('storage', read)
      window.removeEventListener('focus', read)
    }
  }, [scope])
  return { convs, activeId, scope }
}

type SidebarProps = {
  active: WorkspaceNavKey
  onNavigate?: () => void
  closeButton?: boolean
  onClose?: () => void
  className?: string
  /** 入口页只保留导航，不显示对话列表 */
  compact?: boolean
}

export function WorkspaceSidebar({ active, onNavigate, closeButton, onClose, className, compact = false }: SidebarProps) {
  const { user, balance } = useBalanceCNY()
  const { convs, activeId, scope } = useSidebarConversations()
  const [query, setQuery] = useState('')
  const shown = useMemo(() => {
    const q = query.trim().toLowerCase()
    return q ? convs.filter((c) => c.title.toLowerCase().includes(q)) : convs
  }, [convs, query])

  const selectConv = (id: string) => {
    saveActive(scope, id)
    onNavigate?.()
    window.location.href = '/?view=chat'
  }

  return (
    <div className={cn('xjv-side', className)}>
      <div className='xjv-side-brand'>
        <RouterLink href='/' className='xjv-brand-link' onClick={onNavigate}>
          <AstraMark className='h-[20px] w-[20px]' />
          <span className='xjv-brand-text'>
            <span>Astra</span>
            <small className='xjv-brand-sub'>MODEL WORKSPACE</small>
          </span>
        </RouterLink>
        {closeButton ? (
          <button type='button' onClick={onClose} className='xjv-icon-btn md:hidden' aria-label='关闭侧栏'>
            <X className='h-4 w-4' />
          </button>
        ) : null}
      </div>

      {!compact && (
        <>
          <RouterLink href='/?view=chat&new=yes' className='xjv-newchat' onClick={onNavigate}>
            <Plus className='h-4 w-4' />
            新对话
          </RouterLink>
          <div className='xjv-searchbox'>
            <Search className='h-[15px] w-[15px]' />
            <input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder='搜索对话'
              aria-label='搜索对话'
            />
          </div>
        </>
      )}

      <div className='xjv-side-scroll' style={compact ? { display: 'none' } : undefined}>
        <div className='xjv-side-label'>最近对话</div>
        {shown.length === 0 ? (
          <div className='xjv-side-empty'>还没有对话<br />从上面开始你的第一个问题</div>
        ) : (
          <div className='xjv-conv-list'>
            {shown.map((c) => (
              <button
                key={c.id}
                type='button'
                className={cn('xjv-conv', c.id === activeId && active === 'chat' && 'on')}
                onClick={() => selectConv(c.id)}
                title={c.title}
              >
                <span>{c.title || '新对话'}</span>
              </button>
            ))}
          </div>
        )}
        {compact && <div className='xjv-side-hint'>填好自己的中转 Key，模型和对话都在这里。</div>}
      </div>

      <nav className='xjv-nav' aria-label='站内导航'>
        {NAV_GROUPS.map((group) => (
          <div className='xjv-nav-group' key={group.label}>
            <div className='xjv-nav-label'>{group.label}</div>
            {group.items.map((item) => {
              const Icon = item.icon
              return (
                <RouterLink
                  key={item.key}
                  href={item.href}
                  onClick={onNavigate}
                  className={cn('xjv-nav-item', active === item.key && 'on')}
                >
                  <Icon className='h-4 w-4' />
                  {item.label}
                  {item.meta ? <span className='xjv-nav-count'>{item.meta}</span> : null}
                </RouterLink>
              )
            })}
          </div>
        ))}
        {(user && Number(user.role) >= ROLE.ADMIN) || user ? (
          <div className='xjv-nav-group'>
            <div className='xjv-nav-label'>账户设置</div>
            {user && Number(user.role) >= ROLE.ADMIN ? (
              <RouterLink
                href='/admin'
                onClick={onNavigate}
                className={cn('xjv-nav-item', active === 'admin' && 'on')}
              >
                <ShieldCheck className='h-4 w-4' />
                管理后台
              </RouterLink>
            ) : null}
            {user ? (
              <RouterLink
                href='/settings/profile'
                onClick={onNavigate}
                className={cn('xjv-nav-item', active === 'settings' && 'on')}
              >
                <Settings className='h-4 w-4' />
                设置
              </RouterLink>
            ) : null}
          </div>
        ) : null}
      </nav>

      <div className='xjv-side-bottom'>
        <RouterLink href='/wallet' className='xjv-wallet-card' onClick={onNavigate}>
          <span>
            <small>钱包余额</small>
            <b>{user ? `¥${balance}` : '登录后查看'}</b>
          </span>
          <em>充值</em>
        </RouterLink>
        {user ? (
          <div className='xjv-account-row'>
            <RouterLink href='/wallet' className='xjv-account-main' onClick={onNavigate}>
              <span className='xjv-avatar'>{(user.display_name || user.username || 'U').slice(0, 1).toUpperCase()}</span>
              <span className='xjv-account-text'>
                <b>{user.display_name || user.username}</b>
                <small>{user.email || '已登录'}</small>
              </span>
            </RouterLink>
            <RouterLink href='/settings/profile' className='xjv-icon-btn' aria-label='设置' onClick={onNavigate}>
              <Settings className='h-[17px] w-[17px]' />
            </RouterLink>
          </div>
        ) : (
          <RouterLink href='/sign-in' className='xjv-login-row' onClick={onNavigate}>
            <LogIn className='h-4 w-4' />
            登录 / 注册
          </RouterLink>
        )}
      </div>
    </div>
  )
}

type ShellProps = {
  children: ReactNode
  active?: WorkspaceNavKey
  title?: string
  className?: string
  contentClassName?: string
  showTopbar?: boolean
  hideWallet?: boolean
  compactSidebar?: boolean
  sidebar?: ReactNode
  drawerOpen?: boolean
  onDrawerOpenChange?: (open: boolean) => void
}

export function WorkspaceShell({
  children,
  active,
  title,
  className,
  contentClassName,
  showTopbar = true,
  hideWallet = false,
  compactSidebar = false,
  sidebar,
  drawerOpen,
  onDrawerOpenChange,
}: ShellProps) {
  const user = useAuthStore((s) => s.auth.user)
  const { balance } = useBalanceCNY()
  const pathname = useMemo(() => (typeof window === 'undefined' ? '/' : window.location.pathname), [])
  const meta = metaFromPath(pathname)
  const activeKey = active ?? meta.key
  const pageTitle = title ?? meta.title
  const isChat = activeKey === 'chat'
  const [innerDrawerOpen, setInnerDrawerOpen] = useState(false)
  const shownDrawerOpen = drawerOpen ?? innerDrawerOpen
  const setShownDrawerOpen = (open: boolean) => {
    if (onDrawerOpenChange) onDrawerOpenChange(open)
    else setInnerDrawerOpen(open)
  }

  return (
    <div className={cn('xjv-shell', className)} data-active={activeKey}>
      <aside className='xjv-side-desktop'>
        {sidebar ?? <WorkspaceSidebar active={activeKey} compact={compactSidebar || activeKey !== 'chat'} />}
      </aside>

      <Drawer direction='left' open={shownDrawerOpen} onOpenChange={setShownDrawerOpen}>
        <DrawerContent className='xjv-drawer w-[86vw] max-w-[300px] gap-0 border-0 p-0'>
          {sidebar ?? (
            <WorkspaceSidebar
              active={activeKey}
              closeButton
              onClose={() => setShownDrawerOpen(false)}
              onNavigate={() => setShownDrawerOpen(false)}
            />
          )}
        </DrawerContent>
      </Drawer>

      <div className={cn('xjv-main', active !== 'chat' && 'xjv-main-has-tabbar')}>
        {showTopbar && (
          <header className='xjv-topbar'>
            {isChat ? (
              <>
                <div className='xjv-topbar-left'>
                  <button
                    type='button'
                    className='xjv-icon-btn xjv-chat-menu'
                    onClick={() => setShownDrawerOpen(true)}
                    aria-label='打开侧栏'
                  >
                    <Menu className='h-[19px] w-[19px]' />
                  </button>
                  <span className='xjv-topbar-title xjv-chat-title'>{pageTitle}</span>
                </div>
                <RouterLink className='xjv-topbar-brand-mobile' href='/' aria-label='回到首页'>
                  <AstraMark className='h-[19px] w-[19px]' />
                  <span>Astra</span>
                </RouterLink>
                {!hideWallet && (
                  <div className='xjv-topbar-actions'>
                    <NotificationBell />
                    <RouterLink href='/points' className='xjv-top-wallet xjv-top-checkin'>
                      <CalendarCheck className='h-4 w-4' />
                      签到
                    </RouterLink>
                    <RouterLink href='/wallet' className='xjv-top-wallet'>
                      <Wallet className='h-4 w-4' />
                      {user ? `¥${balance}` : '充值'}
                    </RouterLink>
                  </div>
                )}
              </>
            ) : (
              <>
                <div className='xjv-topbar-left'>
                  <button type='button' className='xjv-icon-btn xjv-mobile-menu' onClick={() => setShownDrawerOpen(true)} aria-label='打开导航'>
                    <Layers className='h-[17px] w-[17px]' />
                  </button>
                  <div className='xjv-topbar-crumb'>
                    <span className='xjv-topbar-crumb-brand'>Astra</span>
                    <span className='sep'>/</span>
                    <span className='xjv-topbar-title'>{pageTitle}</span>
                  </div>
                </div>
                <RouterLink className='xjv-topbar-brand-mobile' href='/' aria-label='回到首页'>
                  <AstraMark className='h-[19px] w-[19px]' />
                  <span>Astra</span>
                </RouterLink>
                <div className='xjv-topbar-actions'>
                  <NotificationBell />
                  <RouterLink href='/points' className='xjv-top-wallet xjv-top-checkin'>
                    <CalendarCheck className='h-4 w-4' />
                    签到
                  </RouterLink>
                  <RouterLink href='/wallet' className='xjv-top-wallet'>
                    <Wallet className='h-4 w-4' />
                    {user ? `¥${balance}` : '充值'}
                  </RouterLink>
                  {user ? (
                    <RouterLink href='/settings/profile' className='xjv-top-avatar' aria-label='设置'>
                      {(user.display_name || user.username || 'U').slice(0, 1).toUpperCase()}
                    </RouterLink>
                  ) : null}
                </div>
              </>
            )}
          </header>
        )}
        <div className={cn('xjv-content', contentClassName)}>{children}</div>
      </div>
      {active !== 'chat' && (
        <nav className='xjv-tabbar' aria-label='底部导航'>
          {[
            { key: 'home', label: '首页', href: '/', icon: Home },
            { key: 'models', label: '模型', href: '/models', icon: Layers },
            { key: 'api', label: '接入', href: '/developer', icon: KeyRound },
            { key: 'apps', label: '工具', href: '/apps', icon: Plug },
            { key: 'settings', label: '我的', href: '/settings/profile', icon: User },
          ].map((item) => {
            const Icon = item.icon
            const on =
              active === item.key ||
              (item.key === 'settings' &&
                ['wallet', 'points', 'settings', 'notifications', 'admin'].includes(activeKey))
            return (
              <RouterLink key={item.key} href={item.href} className={cn('xjv-tabbar-item', on && 'is-on')}>
                <Icon className='h-[19px] w-[19px]' />
                <span>{item.label}</span>
              </RouterLink>
            )
          })}
        </nav>
      )}
    </div>
  )
}
