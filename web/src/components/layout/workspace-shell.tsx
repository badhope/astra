import {
  CalendarCheck,
  ChevronDown,
  Clock,
  Menu,
  MessageSquare,
  KeyRound,
  Layers,
  LogIn,
  LogOut,
  Plug,
  Plus,
  Search,
  Settings,
  User,
  Wallet,
  X,
} from 'lucide-react'
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'

import { RouterLink } from '@/components/router-link'
import { logout } from '@/features/auth/api'
import { clearAuthentication } from '@/lib/api'
import { Drawer, DrawerContent } from '@/components/ui/drawer'
import { cn } from '@/lib/utils'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { getAppVersion } from '@/lib/build-metadata'
import { NotificationBell } from '@/features/astra-notifications'

import { loadActive, loadConversations, saveActive } from '@/features/astra-chat/storage'
import type { Conversation } from '@/features/astra-chat/types'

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
      { key: 'tasks', label: 'Agent 任务', href: '/agent-tasks', icon: Clock },
      { key: 'models', label: '模型广场', href: '/models', icon: Layers },
      { key: 'api', label: '接入中心', href: '/developer', icon: KeyRound },
      { key: 'apps', label: '客户端工具', href: '/apps', icon: Plug, meta: '86' },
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
  if (pathname === '/' || pathname === '') return { key: 'chat', title: '新对话' }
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
  const isAdmin = Boolean(user && Number(user.role) >= ROLE.ADMIN)

  // ZCode 参照：project-sidebar —— 非聊天页也使用同一套侧栏结构（最近对话为主，业务入口收进可折叠“更多服务”）。
  return (
    <div className={cn('astra-v-side text-foreground flex h-full flex-col', className)}>
      <div className='flex h-12 shrink-0 items-center justify-between px-3'>
        <RouterLink href='/' className='text-foreground flex items-center gap-2 text-ui-base font-semibold tracking-tight' onClick={onNavigate}>
          <AstraMark className='size-4' />
          <span>Astra</span>
        </RouterLink>
        {closeButton ? (
          <button type='button' onClick={onClose} className='text-foreground-subtle hover:bg-hover hover:text-foreground inline-flex size-9 items-center justify-center rounded-lg md:hidden' aria-label='关闭侧栏'>
            <X className='size-4' />
          </button>
        ) : null}
      </div>

      {!compact && (
        <>
          <RouterLink
            href='/?view=chat&new=yes'
            className='text-foreground-subtle hover:bg-hover hover:text-foreground mx-2 mb-1 flex h-8 shrink-0 items-center gap-2 rounded-lg px-2.5 text-ui-base transition-colors'
            onClick={onNavigate}
          >
            <Plus className='size-4' />
            新对话
          </RouterLink>
          <div className='relative mx-2 mb-1 shrink-0'>
            <Search className='text-foreground-subtlest pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2' />
            <input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder='搜索对话'
              aria-label='搜索对话'
              className='border-border bg-card text-foreground placeholder:text-foreground-subtlest focus:border-brand h-8 w-full rounded-lg border pl-8 pr-2 text-ui-caption outline-none'
            />
          </div>
          <div className='text-foreground-subtlest flex shrink-0 items-center justify-between px-2.5 pb-1 pt-2 text-ui-sm font-medium'>
            <span>最近对话</span>
          </div>
        </>
      )}

      {!compact && (
        <div className='min-h-0 flex-1 overflow-y-auto px-2 pb-2'>
          {shown.length === 0 ? (
            <p className='text-foreground-subtlest px-2.5 py-2 text-ui-sm leading-5'>
              {query.trim() ? '没有匹配的对话' : '还没有对话，从上面开始第一个任务。'}
            </p>
          ) : (
            <div className='flex flex-col gap-px'>
              {shown.map((c) => (
                <button
                  key={c.id}
                  type='button'
                  className={cn(
                    'flex h-8 w-full items-center gap-2 rounded-lg px-2.5 text-left text-ui-base transition-colors',
                    c.id === activeId && active === 'chat'
                      ? 'bg-selected text-foreground'
                      : 'text-foreground-subtle hover:bg-hover hover:text-foreground'
                  )}
                  onClick={() => selectConv(c.id)}
                  title={c.title}
                >
                  <span className='min-w-0 flex-1 truncate'>{c.title || '新对话'}</span>
                </button>
              ))}
            </div>
          )}
        </div>
      )}

      <div className='border-border shrink-0 border-t px-2 py-2'>
        <details className='group' open>
          <summary className='text-foreground-subtle hover:bg-hover hover:text-foreground flex cursor-pointer list-none items-center gap-2 rounded-lg px-2 py-1.5 text-ui-sm transition-colors [&::-webkit-details-marker]:hidden'>
            <Layers className='size-3.5' />
            <span className='flex-1'>更多服务</span>
            {getAppVersion() ? (
              <span className='text-ui-xs text-foreground-subtlest tabular-nums'>{getAppVersion()}</span>
            ) : null}
            <ChevronDown className='size-3.5 transition-transform group-open:rotate-180' />
          </summary>
          <div className='grid grid-cols-2 gap-0.5 pb-1 pt-1'>
            {NAV_GROUPS.flatMap((group) => group.items).map((item) => {
              const Icon = item.icon
              return (
                <RouterLink
                  key={item.key}
                  href={item.href}
                  onClick={onNavigate}
                  className={cn(
                    'flex h-7 items-center gap-1.5 rounded-md px-2 text-ui-sm transition-colors',
                    active === item.key
                      ? 'bg-selected text-foreground font-medium'
                      : 'text-foreground-subtle hover:bg-hover hover:text-foreground'
                  )}
                >
                  <Icon className='size-3.5 shrink-0' />
                  <span className='truncate'>{item.label}</span>
                </RouterLink>
              )
            })}
          </div>
        </details>
      </div>

      <div className='border-border shrink-0 border-t px-2 py-2'>
        {user ? (
          <>
            <div className='flex items-center gap-2'>
              <RouterLink href='/settings/profile' className='hover:bg-hover flex min-w-0 flex-1 items-center gap-2 rounded-lg px-2 py-1.5' onClick={onNavigate}>
                <span className='bg-primary text-primary-foreground flex size-6 shrink-0 items-center justify-center rounded-full text-ui-sm font-medium'>
                  {(user.display_name || user.username || 'U').slice(0, 1).toUpperCase()}
                </span>
                <span className='min-w-0 flex-1'>
                  <b className='text-foreground block truncate text-ui-caption font-medium'>{user.display_name || user.username}</b>
                  <small className='text-foreground-subtlest block truncate text-ui-xs'>余额 ¥{balance}</small>
                </span>
              </RouterLink>
              <RouterLink href='/settings' className='text-foreground-subtle hover:bg-hover hover:text-foreground inline-flex size-8 shrink-0 items-center justify-center rounded-lg' aria-label='设置' onClick={onNavigate}>
                <Settings className='size-4' />
              </RouterLink>
            </div>
            <div className='text-foreground-subtlest mt-1 flex items-center gap-3 px-2 text-ui-xs'>
              {isAdmin ? <RouterLink href='/admin' className='hover:text-foreground' onClick={onNavigate}>管理后台</RouterLink> : null}
              <RouterLink href='/help' className='hover:text-foreground' onClick={onNavigate}>帮助</RouterLink>
            </div>
          </>
        ) : (
          <>
            <RouterLink href='/sign-in' className='bg-primary text-primary-foreground hover:bg-primary/90 flex h-8 items-center justify-center gap-2 rounded-lg text-ui-caption font-medium' onClick={onNavigate}>
              <LogIn className='size-3.5' />
              登录 / 注册
            </RouterLink>
            <div className='text-foreground-subtlest mt-1 flex items-center gap-3 px-2 text-ui-xs'>
              <RouterLink href='/guide' className='hover:text-foreground' onClick={onNavigate}>新手指南</RouterLink>
              <RouterLink href='/help' className='hover:text-foreground' onClick={onNavigate}>帮助</RouterLink>
            </div>
          </>
        )}
      </div>
    </div>
  )
}

function TopAccountMenu() {
  const user = useAuthStore((s) => s.auth.user)
  const [open, setOpen] = useState(false)
  const wrapRef = useRef<HTMLDivElement>(null)
  const isAdmin = Boolean(user && Number(user.role) >= ROLE.ADMIN)

  useEffect(() => {
    if (!open) return
    const onDown = (e: MouseEvent) => {
      if (wrapRef.current && !wrapRef.current.contains(e.target as Node)) setOpen(false)
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false)
    }
    document.addEventListener('mousedown', onDown)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('mousedown', onDown)
      document.removeEventListener('keydown', onKey)
    }
  }, [open])

  if (!user) return null
  const name = user.display_name || user.username || '用户'
  const initial = name.slice(0, 1).toUpperCase()

  const onLogout = async () => {
    setOpen(false)
    try {
      await logout()
    } catch {
      // 即使接口失败也清理本地会话，避免停在失效状态
    }
    clearAuthentication()
    window.location.href = '/sign-in'
  }

  return (
    <div className='astra-v-account-menu' ref={wrapRef}>
      <button
        type='button'
        className='astra-v-top-avatar'
        aria-label='账户菜单'
        aria-haspopup='menu'
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
      >
        {initial}
      </button>
      {open ? (
        <div className='astra-v-account-pop' role='menu'>
          <div className='astra-v-account-pop-head'>
            <b>{name}</b>
            <small>{user.email || user.username}</small>
          </div>
          <RouterLink href='/settings/profile' className='astra-v-account-pop-item' onClick={() => setOpen(false)}>
            <User className='h-4 w-4' />个人设置
          </RouterLink>
          <RouterLink href='/wallet' className='astra-v-account-pop-item' onClick={() => setOpen(false)}>
            <Wallet className='h-4 w-4' />钱包与用量
          </RouterLink>
          {isAdmin ? (
            <RouterLink href='/admin' className='astra-v-account-pop-item' onClick={() => setOpen(false)}>
              <Settings className='h-4 w-4' />管理后台
            </RouterLink>
          ) : null}
          <div className='astra-v-account-pop-sep' />
          <button type='button' className='astra-v-account-pop-item danger' role='menuitem' onClick={() => void onLogout()}>
            <LogOut className='h-4 w-4' />退出登录
          </button>
        </div>
      ) : null}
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
  compactSidebar = false,
  sidebar,
  drawerOpen,
  onDrawerOpenChange,
}: ShellProps) {
  const user = useAuthStore((s) => s.auth.user)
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
    <div className={cn('astra-v-shell', className)} data-active={activeKey}>
      <aside className='astra-v-side-desktop'>
        {sidebar ?? <WorkspaceSidebar active={activeKey} compact={compactSidebar} />}
      </aside>

      <Drawer direction='left' open={shownDrawerOpen} onOpenChange={setShownDrawerOpen}>
        <DrawerContent className='astra-v-drawer w-[86vw] max-w-[300px] gap-0 border-0 p-0'>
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

      <div className={cn('astra-v-main', active !== 'chat' && 'astra-v-main-has-tabbar')}>
        {showTopbar && (
          <header className='astra-v-topbar'>
            {isChat ? (
              <>
                <div className='astra-v-topbar-left'>
                  <button
                    type='button'
                    className='astra-v-icon-btn astra-v-chat-menu'
                    onClick={() => setShownDrawerOpen(true)}
                    aria-label='打开侧栏'
                  >
                    <Menu className='h-[19px] w-[19px]' />
                  </button>
                  <span className='astra-v-topbar-title astra-v-chat-title'>{pageTitle}</span>
                </div>
                <RouterLink className='astra-v-topbar-brand-mobile' href='/' aria-label='回到首页'>
                  <AstraMark className='h-[19px] w-[19px]' />
                  <span>Astra</span>
                </RouterLink>
                <div className='astra-v-topbar-actions'>
                  <NotificationBell />
                  {user ? (
                    <TopAccountMenu />
                  ) : (
                    <RouterLink href='/sign-in' className='astra-v-top-wallet'>
                      <LogIn className='h-4 w-4' />
                      登录
                    </RouterLink>
                  )}
                </div>
              </>
            ) : (
              <>
                <div className='astra-v-topbar-left'>
                  <button type='button' className='astra-v-icon-btn astra-v-mobile-menu' onClick={() => setShownDrawerOpen(true)} aria-label='打开导航'>
                    <Layers className='h-[17px] w-[17px]' />
                  </button>
                  <div className='astra-v-topbar-crumb'>
                    <span className='astra-v-topbar-crumb-brand'>Astra</span>
                    <span className='sep'>/</span>
                    <span className='astra-v-topbar-title'>{pageTitle}</span>
                  </div>
                </div>
                <RouterLink className='astra-v-topbar-brand-mobile' href='/' aria-label='回到首页'>
                  <AstraMark className='h-[19px] w-[19px]' />
                  <span>Astra</span>
                </RouterLink>
                <div className='astra-v-topbar-actions'>
                  <NotificationBell />
                  {user ? (
                    <TopAccountMenu />
                  ) : (
                    <RouterLink href='/sign-in' className='astra-v-top-wallet'>
                      <LogIn className='h-4 w-4' />
                      登录
                    </RouterLink>
                  )}
                </div>
              </>
            )}
          </header>
        )}
        <div className={cn('astra-v-content', contentClassName)}>{children}</div>
      </div>
      {active !== 'chat' && (
        <nav className='astra-v-tabbar' aria-label='底部导航'>
          {[
            { key: 'chat', label: '对话', href: '/?view=chat', icon: MessageSquare },
            { key: 'models', label: '模型', href: '/models', icon: Layers },
            { key: 'api', label: '接入', href: '/developer', icon: KeyRound },
            { key: 'apps', label: '工具', href: '/apps', icon: Plug },
            { key: 'settings', label: '我的', href: '/settings', icon: User },
          ].map((item) => {
            const Icon = item.icon
            const on =
              active === item.key ||
              (item.key === 'settings' &&
                ['wallet', 'points', 'settings', 'notifications', 'admin'].includes(activeKey))
            return (
              <RouterLink key={item.key} href={item.href} className={cn('astra-v-tabbar-item', on && 'is-on')}>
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
