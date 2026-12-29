import { useState, type ReactNode } from 'react'
import {
  Brain,
  ChevronDown,
  Command as CommandIcon,
  Download,
  Folder,
  Loader2,
  LogIn,
  MoreHorizontal,
  Pencil,
  Pin,
  PinOff,
  Search,
  Settings2,
  Share2,
  ShieldCheck,
  Square,
  SquarePen,
  Trash2,
  X,
} from 'lucide-react'

import { RouterLink } from '@/components/router-link'
import { NAV_GROUPS, AstraMark } from '@/components/layout/workspace-shell'
import { getAppVersion } from '@/lib/build-metadata'
import { cn } from '@/lib/utils'

import type { Conversation } from './types'

export type ZCodeSidebarUser = {
  display_name?: string
  username?: string
  email?: string
  role?: number
} | null

type AgentQueueItem = {
  id: number
  title: string
  status: string
  model?: string
  step_count?: number
  max_steps?: number
}

type ChatSidebarProps = {
  user: ZCodeSidebarUser
  isLoggedIn: boolean
  query: string
  onQueryChange: (value: string) => void
  folders: string[]
  folderFilter: string
  onFolderFilter: (value: string) => void
  conversations: Conversation[]
  activeId: string
  agentQueue: AgentQueueItem[]
  queueBusyId: number | null
  agentTaskState: Record<number, { status: string; title: string }>
  menuId: string | null
  onMenuId: (id: string | null) => void
  onNewChat: () => void
  onSelectConv: (id: string) => void
  onClose: () => void
  onJumpTask: (id: number) => void
  onStopQueueTask: (id: number) => void
  onRename: (conv: Conversation) => void
  onPin: (conv: Conversation) => void
  onMoveFolder: (conv: Conversation) => void
  onExport: (conv: Conversation) => void
  onShare: (conv: Conversation) => void
  onDelete: (id: string) => void
  onOpenMemory: () => void
  onOpenSkills: () => void
  onOpenPrompts: () => void
  onOpenCommand?: () => void
}

function SidebarMenuItem({
  icon,
  label,
  onClick,
  danger,
}: {
  icon: ReactNode
  label: string
  onClick: () => void
  danger?: boolean
}) {
  return (
    <button
      type='button'
      role='menuitem'
      onClick={onClick}
      className={cn(
        'flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-ui-caption transition-colors',
        danger ? 'text-destructive hover:bg-destructive/10' : 'text-foreground hover:bg-hover'
      )}
    >
      {icon}
      {label}
    </button>
  )
}

export function ZCodeChatSidebar({
  user,
  isLoggedIn,
  query,
  onQueryChange,
  folders,
  folderFilter,
  onFolderFilter,
  conversations,
  activeId,
  agentQueue,
  queueBusyId,
  agentTaskState,
  menuId,
  onMenuId,
  onNewChat,
  onSelectConv,
  onClose,
  onJumpTask,
  onStopQueueTask,
  onRename,
  onPin,
  onMoveFolder,
  onExport,
  onShare,
  onDelete,
  onOpenMemory,
  onOpenSkills,
  onOpenPrompts,
  onOpenCommand,
}: ChatSidebarProps) {
  const [searchOpen, setSearchOpen] = useState(false)
  const isAdmin = Number(user?.role || 0) >= 10

  return (
    <aside className='flex h-full min-h-0 flex-col overflow-hidden bg-sidebar text-foreground'>
      <div className='flex h-12 shrink-0 items-center gap-2 px-3'>
        <RouterLink href='/' className='flex min-w-0 items-center gap-2 text-foreground' onClick={onClose}>
          <AstraMark className='size-5' />
          <span className='text-ui-base font-semibold tracking-tight'>Astra</span>
        </RouterLink>
        <button
          type='button'
          aria-label='关闭侧栏'
          onClick={onClose}
          className='ml-auto inline-flex size-7 items-center justify-center rounded-md text-foreground-subtle hover:bg-hover hover:text-foreground md:hidden'
        >
          <X className='size-4' />
        </button>
      </div>

      <div className='shrink-0 px-2 pb-2'>
        <button
          type='button'
          onClick={onNewChat}
          className='flex h-8 w-full items-center gap-2 rounded-lg px-2 text-ui-base font-medium text-foreground transition-colors hover:bg-hover'
        >
          <SquarePen className='size-4 text-foreground-subtle' />
          新任务
        </button>
      </div>

      <div className='flex min-h-0 flex-1 flex-col border-t border-border/50'>
        <div className='flex min-w-0 shrink-0 items-center gap-1 px-2 pb-2 pt-3'>
          <span className='min-w-0 flex-1 truncate px-2.5 text-ui-base font-medium text-foreground-subtle'>
            最近对话
          </span>
          {onOpenCommand ? (
            <button
              type='button'
              aria-label='打开命令面板'
              title='命令面板 (Ctrl/⌘+K)'
              onClick={onOpenCommand}
              className='inline-flex size-7 shrink-0 items-center justify-center rounded-md text-foreground-subtle transition-colors hover:bg-hover hover:text-foreground'
            >
              <CommandIcon className='size-3.5' />
            </button>
          ) : null}
          <button
            type='button'
            aria-label='搜索对话'
            aria-expanded={searchOpen}
            onClick={() => {
              setSearchOpen((open) => !open)
              if (searchOpen) onQueryChange('')
            }}
            className='inline-flex size-7 shrink-0 items-center justify-center rounded-md text-foreground-subtle transition-colors hover:bg-hover hover:text-foreground'
          >
            <Search className='size-3.5' />
          </button>
        </div>

        {searchOpen && (
          <div className='mx-2 mb-2 flex h-8 shrink-0 items-center gap-2 rounded-lg border border-border bg-input px-2 focus-within:border-input-border-focused'>
            <Search className='size-3.5 shrink-0 text-foreground-subtlest' />
            <input
              value={query}
              onChange={(e) => onQueryChange(e.target.value)}
              placeholder='搜索对话'
              aria-label='搜索对话'
              autoFocus
              className='min-w-0 flex-1 bg-transparent text-ui-base text-foreground outline-none placeholder:text-foreground-subtlest'
            />
          </div>
        )}

        <div className='min-h-0 flex-1 overflow-y-auto overflow-x-hidden px-2 pb-2 [scrollbar-width:thin]'>
          {folders.length > 0 && (
            <div className='mb-1.5 flex flex-wrap gap-1 px-0.5'>
              {['', ...folders].map((folder) => (
                <button
                  key={folder || 'all'}
                  type='button'
                  onClick={() => onFolderFilter(folder)}
                  className={cn(
                    'inline-flex h-6 items-center rounded-md px-2 text-ui-xs transition-colors',
                    folderFilter === folder
                      ? 'bg-selected text-foreground'
                      : 'text-foreground-subtle hover:bg-hover hover:text-foreground'
                  )}
                >
                  {folder || '全部'}
                </button>
              ))}
            </div>
          )}

          {agentQueue.length > 0 && (
            <div className='mb-2 rounded-lg border border-border/70 bg-surface p-1' aria-label='Agent 任务队列'>
              <div className='flex items-center justify-between px-2 py-1 text-ui-xs text-foreground-subtle'>
                <span>进行中</span>
                <span className='font-mono'>{agentQueue.length}/3</span>
              </div>
              {agentQueue.map((task) => (
                <div key={task.id} className='flex items-center gap-1 rounded-md hover:bg-hover'>
                  <button
                    type='button'
                    className='flex min-w-0 flex-1 items-center gap-2 px-2 py-1.5 text-left'
                    title={task.title}
                    onClick={() => onJumpTask(task.id)}
                  >
                    <i
                      className={cn(
                        'size-1.5 shrink-0 rounded-full',
                        task.status === 'waiting_approval'
                          ? 'bg-warning'
                          : task.status === 'running'
                            ? 'bg-brand'
                            : 'bg-foreground-subtlest'
                      )}
                    />
                    <span className='min-w-0 flex-1'>
                      <span className='block truncate text-ui-caption text-foreground'>{task.title}</span>
                      <span className='block truncate text-ui-xs text-foreground-subtlest'>
                        {task.status === 'waiting_approval' ? '待审批' : task.status === 'running' ? '运行中' : '排队中'}
                        {task.model ? ` · ${task.model}` : ''}
                        {task.max_steps ? ` · ${task.step_count || 0}/${task.max_steps} 步` : ''}
                      </span>
                    </span>
                  </button>
                  <button
                    type='button'
                    aria-label={`停止任务 ${task.title}`}
                    title={task.status === 'queued' ? '取消排队' : '停止任务'}
                    disabled={queueBusyId === task.id}
                    onClick={(e) => {
                      e.stopPropagation()
                      onStopQueueTask(task.id)
                    }}
                    className='mr-1 inline-flex size-6 shrink-0 items-center justify-center rounded-md text-foreground-subtle hover:bg-surface-hover hover:text-foreground'
                  >
                    {queueBusyId === task.id ? (
                      <Loader2 className='size-3 animate-spin' />
                    ) : (
                      <Square className='size-3' />
                    )}
                  </button>
                </div>
              ))}
            </div>
          )}

          {conversations.length === 0 ? (
            <p className='px-2.5 py-2 text-ui-sm leading-5 text-foreground-subtlest'>
              {query.trim() ? '没有匹配的对话' : '还没有对话，从上面开始第一个任务。'}
            </p>
          ) : (
            <div className='flex flex-col gap-px'>
              {conversations.map((conv) => {
                const states = (conv.turns || [])
                  .map((turn) => (turn.agentTaskId ? agentTaskState[turn.agentTaskId] : null))
                  .filter(Boolean) as Array<{ status: string; title: string }>
                const waiting = states.some((x) => x.status === 'waiting_approval')
                const running = states.some((x) => x.status === 'running')
                const queued = states.some((x) => x.status === 'queued')
                const active = conv.id === activeId
                return (
                  <div key={conv.id} className='group relative'>
                    <button
                      type='button'
                      onClick={() => onSelectConv(conv.id)}
                      title={conv.title}
                      className={cn(
                        'flex h-8 w-full items-center gap-2 rounded-lg px-2.5 pr-8 text-left text-ui-base transition-colors',
                        active
                          ? 'bg-selected text-foreground'
                          : 'text-foreground-subtle hover:bg-hover hover:text-foreground'
                      )}
                    >
                      {conv.pinned ? <Pin className='size-3.5 shrink-0 text-foreground-subtlest' /> : null}
                      {conv.folder ? <Folder className='size-3.5 shrink-0 text-foreground-subtlest' /> : null}
                      <span className='min-w-0 flex-1 truncate'>{conv.title || '新对话'}</span>
                      {waiting || running || queued ? (
                        <span
                          className={cn(
                            'shrink-0 text-ui-xs',
                            waiting ? 'text-warning' : running ? 'text-brand' : 'text-foreground-subtlest'
                          )}
                          title={
                            waiting
                              ? 'Agent 任务等待你审批'
                              : running
                                ? 'Agent 正在执行'
                                : 'Agent 正在排队'
                          }
                        >
                          {waiting ? '待审批' : running ? '运行中' : '排队'}
                        </span>
                      ) : null}
                    </button>
                    <button
                      type='button'
                      aria-label='对话操作'
                      onClick={(e) => {
                        e.stopPropagation()
                        onMenuId(menuId === conv.id ? null : conv.id)
                      }}
                      className={cn(
                        'absolute right-1 top-1 inline-flex size-6 items-center justify-center rounded-md text-foreground-subtle transition-colors hover:bg-surface-hover hover:text-foreground',
                        menuId === conv.id ? 'opacity-100' : 'opacity-0 group-hover:opacity-100 focus-visible:opacity-100'
                      )}
                    >
                      <MoreHorizontal className='size-3.5' />
                    </button>
                    {menuId === conv.id && (
                      <div className='absolute right-1 top-7 z-40 w-44 rounded-lg border border-border bg-popover p-1 shadow-md'>
                        <SidebarMenuItem
                          icon={<Pencil className='size-3.5' />}
                          label='重命名'
                          onClick={() => onRename(conv)}
                        />
                        <SidebarMenuItem
                          icon={conv.pinned ? <PinOff className='size-3.5' /> : <Pin className='size-3.5' />}
                          label={conv.pinned ? '取消置顶' : '置顶'}
                          onClick={() => onPin(conv)}
                        />
                        <SidebarMenuItem
                          icon={<Folder className='size-3.5' />}
                          label='移动到文件夹'
                          onClick={() => onMoveFolder(conv)}
                        />
                        <SidebarMenuItem
                          icon={<Download className='size-3.5' />}
                          label='导出 Markdown'
                          onClick={() => onExport(conv)}
                        />
                        <SidebarMenuItem
                          icon={<Share2 className='size-3.5' />}
                          label='分享只读链接'
                          onClick={() => onShare(conv)}
                        />
                        <SidebarMenuItem
                          icon={<Trash2 className='size-3.5' />}
                          label='删除'
                          danger
                          onClick={() => onDelete(conv.id)}
                        />
                      </div>
                    )}
                  </div>
                )
              })}
            </div>
          )}
        </div>
      </div>

      <div className='shrink-0 border-t border-border/50 px-2 py-2'>
        <details className='group'>
          <summary className='flex cursor-pointer list-none items-center gap-2 rounded-lg px-2 py-1.5 text-ui-sm text-foreground-subtle transition-colors hover:bg-hover hover:text-foreground [&::-webkit-details-marker]:hidden'>
            <MoreHorizontal className='size-3.5' />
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
                  onClick={onClose}
                  className='flex h-7 items-center gap-2 rounded-md px-2 text-ui-sm text-foreground-subtle transition-colors hover:bg-hover hover:text-foreground'
                >
                  <Icon className='size-3.5 shrink-0' />
                  <span className='truncate'>{item.label}</span>
                </RouterLink>
              )
            })}
            {isLoggedIn && isAdmin ? (
              <RouterLink
                href='/admin'
                onClick={onClose}
                className='col-span-2 flex h-7 items-center gap-2 rounded-md px-2 text-ui-sm text-foreground-subtle transition-colors hover:bg-hover hover:text-foreground'
              >
                <ShieldCheck className='size-3.5 shrink-0' />
                管理后台
              </RouterLink>
            ) : null}
          </div>
        </details>

        <div className='mt-1 flex items-center gap-0.5 px-0.5'>
          <button
            type='button'
            onClick={onOpenMemory}
            className='flex h-7 items-center gap-1 rounded-md px-2 text-ui-xs text-foreground-subtle transition-colors hover:bg-hover hover:text-foreground'
          >
            <Brain className='size-3.5' />
            记忆
          </button>
          <button
            type='button'
            onClick={onOpenSkills}
            className='flex h-7 items-center rounded-md px-2 text-ui-xs text-foreground-subtle transition-colors hover:bg-hover hover:text-foreground'
          >
            技能
          </button>
          <button
            type='button'
            onClick={onOpenPrompts}
            className='flex h-7 items-center rounded-md px-2 text-ui-xs text-foreground-subtle transition-colors hover:bg-hover hover:text-foreground'
          >
            指令
          </button>
        </div>

        {isLoggedIn ? (
          <div className='mt-1 flex items-center gap-1'>
            <RouterLink
              href='/settings/profile'
              onClick={onClose}
              className='flex min-w-0 flex-1 items-center gap-2 rounded-lg px-2 py-1.5 transition-colors hover:bg-hover'
            >
              <span className='grid size-6 shrink-0 place-items-center rounded-full bg-primary text-ui-xs font-medium text-primary-foreground'>
                {(user?.display_name || user?.username || 'U').slice(0, 1).toUpperCase()}
              </span>
              <span className='min-w-0 flex-1'>
                <span className='block truncate text-ui-sm font-medium text-foreground'>
                  {user?.display_name || user?.username || '用户'}
                </span>
                <span className='block truncate text-ui-xs text-foreground-subtlest'>
                  {user?.email || '已登录'}
                </span>
              </span>
            </RouterLink>
            <RouterLink
              href='/settings'
              onClick={onClose}
              aria-label='设置'
              className='inline-flex size-7 shrink-0 items-center justify-center rounded-md text-foreground-subtle transition-colors hover:bg-hover hover:text-foreground'
            >
              <Settings2 className='size-4' />
            </RouterLink>
          </div>
        ) : (
          <RouterLink
            href='/sign-in'
            onClick={onClose}
            className='mt-1 flex h-8 items-center gap-2 rounded-lg px-2 text-ui-base text-foreground transition-colors hover:bg-hover'
          >
            <LogIn className='size-4 text-foreground-subtle' />
            登录 / 注册
          </RouterLink>
        )}
      </div>
    </aside>
  )
}

