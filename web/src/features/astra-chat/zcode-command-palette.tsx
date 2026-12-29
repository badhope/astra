import {
  Brain,
  Clock,
  Command as CommandIcon,
  KeyRound,
  Layers,
  ListChecks,
  Plug,
  Settings,
  Shield,
  SquarePen,
  BookText,
  Sparkles,
  WalletCards,
  CalendarCheck,
} from 'lucide-react'
import { useEffect } from 'react'

import {
  Command,
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/command'

import type { Conversation } from './types'

export type ZCodeCommandPaletteProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  conversations: Conversation[]
  activeId: string
  isAdmin?: boolean
  onNewChat: () => void
  onSelectConv: (id: string) => void
  onOpenMemory: () => void
  onOpenSkills: () => void
  onOpenPrompts: () => void
}

/**
 * ZCode 参照：packages/ui/src/command-center + shortcuts —— ⌘/Ctrl+K 命令中心：
 * 搜索并切换最近对话，执行新任务/记忆/技能/指令，或跳转站内页面。
 */
export function ZCodeCommandPalette({
  open,
  onOpenChange,
  conversations,
  activeId,
  isAdmin,
  onNewChat,
  onSelectConv,
  onOpenMemory,
  onOpenSkills,
  onOpenPrompts,
}: ZCodeCommandPaletteProps) {
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault()
        onOpenChange(!open)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [open, onOpenChange])

  const run = (action: () => void) => {
    onOpenChange(false)
    window.setTimeout(action, 0)
  }
  const go = (href: string) => {
    onOpenChange(false)
    window.location.href = href
  }

  const recent = [...conversations]
    .sort((a, b) => (b.createdAt || 0) - (a.createdAt || 0))
    .slice(0, 12)

  const pages: Array<{ label: string; href: string; icon: typeof Layers }> = [
    { label: '模型广场', href: '/models', icon: Layers },
    { label: '接入中心', href: '/developer', icon: KeyRound },
    { label: '客户端与工具', href: '/apps', icon: Plug },
    { label: 'API 文档', href: '/docs', icon: BookText },
    { label: 'Agent 任务', href: '/agent-tasks', icon: ListChecks },
    { label: '钱包与用量', href: '/wallet', icon: WalletCards },
    { label: '签到积分', href: '/points', icon: CalendarCheck },
    { label: '设置', href: '/settings', icon: Settings },
  ]
  if (isAdmin) pages.push({ label: '管理后台', href: '/admin', icon: Shield })

  return (
    <CommandDialog
      open={open}
      onOpenChange={onOpenChange}
      title='命令面板'
      description='搜索对话或执行操作'
      className='sm:max-w-[560px]'
    >
      <Command className='rounded-none border-0 bg-transparent'>
        <CommandInput placeholder='搜索对话或输入命令…' />
        <CommandList className='max-h-[420px]'>
          <CommandEmpty>没有匹配的结果</CommandEmpty>

          <CommandGroup heading='操作'>
            <CommandItem value='新任务 新对话 new chat' onSelect={() => run(onNewChat)}>
              <SquarePen className='size-4' />
              <span>新任务</span>
            </CommandItem>
            <CommandItem value='记忆 memory' onSelect={() => run(onOpenMemory)}>
              <Brain className='size-4' />
              <span>打开记忆</span>
            </CommandItem>
            <CommandItem value='技能 skills' onSelect={() => run(onOpenSkills)}>
              <Sparkles className='size-4' />
              <span>打开技能</span>
            </CommandItem>
            <CommandItem value='指令 提示词 prompts' onSelect={() => run(onOpenPrompts)}>
              <CommandIcon className='size-4' />
              <span>打开斜杠指令</span>
            </CommandItem>
          </CommandGroup>

          {recent.length > 0 && (
            <CommandGroup heading='最近对话'>
              {recent.map((conv) => (
                <CommandItem
                  key={conv.id}
                  value={`${conv.title || '新对话'} ${conv.id}`}
                  onSelect={() => run(() => onSelectConv(conv.id))}
                >
                  <Clock className='size-4' />
                  <span className='min-w-0 flex-1 truncate'>{conv.title || '新对话'}</span>
                  {conv.id === activeId ? (
                    <span className='text-foreground-subtlest text-ui-xs'>当前</span>
                  ) : null}
                </CommandItem>
              ))}
            </CommandGroup>
          )}

          <CommandGroup heading='前往'>
            {pages.map((page) => {
              const Icon = page.icon
              return (
                <CommandItem key={page.href} value={`前往 ${page.label}`} onSelect={() => go(page.href)}>
                  <Icon className='size-4' />
                  <span>{page.label}</span>
                </CommandItem>
              )
            })}
          </CommandGroup>
        </CommandList>
      </Command>
    </CommandDialog>
  )
}
