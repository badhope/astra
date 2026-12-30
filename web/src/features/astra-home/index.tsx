import { Link } from '@tanstack/react-router'
import {
  ArrowUp,
  BookOpen,
  Globe,
  KeyRound,
  Layers,
  LogIn,
  Paperclip,
  Plug,
  Sparkles,
} from 'lucide-react'

import { AstraMark, WorkspaceShell } from '@/components/layout/workspace-shell'
import { TOOL_COUNT } from '@/features/site-pages/apps-tool-directory'
import { useSiteStats } from '@/features/site-pages/lib/site-stats'
import { useAuthStore } from '@/stores/auth-store'

const PROMPTS = [
  '帮我写一段代码',
  '解释一个技术概念',
  '帮我润色一段文字',
  '规划一个学习路线',
]

export function AstraHomePage() {
  const user = useAuthStore((s) => s.auth.user)
  const stats = useSiteStats()

  const startHref = (q?: string) => {
    const target = q ? `/?view=chat&q=${encodeURIComponent(q)}` : '/?view=chat'
    return user ? target : `/sign-in?redirect=${encodeURIComponent(target)}`
  }

  return (
    <WorkspaceShell active='home' compactSidebar title='首页'>
      <div className='bg-background flex min-h-[calc(100dvh-48px)] items-center justify-center px-4 py-10'>
        <div className='flex w-full max-w-[720px] flex-col items-center'>
          <AstraMark className='text-foreground size-6' />
          <h1 className='text-foreground mt-4 text-center text-ui-settings-title font-semibold tracking-tight lg:text-ui-settings-title-lg'>
            有什么可以帮你？
          </h1>
          <p className='text-foreground-subtle mt-2 max-w-[520px] text-center text-ui-base leading-relaxed'>
            对话、写代码、查资料，或者接入 API 调用全部模型。
          </p>

          <a
            href={startHref()}
            className='border-border bg-card hover:bg-menu-hover mt-8 flex w-full flex-col gap-3 rounded-xl border px-4 py-3 transition-colors'
          >
            <span className='text-foreground-subtlest text-ui-base'>给 Astra 发消息…</span>
            <div className='flex items-center justify-between gap-2'>
              <div className='text-foreground-subtle flex flex-wrap items-center gap-3 text-ui-sm'>
                <span className='flex items-center gap-1'><Sparkles className='size-3.5' />自动选模型</span>
                <span className='flex items-center gap-1'><Globe className='size-3.5' />联网搜索</span>
                <span className='flex items-center gap-1'><Paperclip className='size-3.5' />读取文件</span>
              </div>
              <span className='bg-primary text-primary-foreground flex size-8 shrink-0 items-center justify-center rounded-full' aria-hidden='true'>
                <ArrowUp className='size-4' />
              </span>
            </div>
          </a>

          <div className='mt-4 flex flex-wrap justify-center gap-2' aria-label='快速开始'>
            {PROMPTS.map((prompt) => (
              <a
                key={prompt}
                href={startHref(prompt)}
                className='border-border bg-card text-foreground-subtle hover:bg-menu-hover hover:text-foreground rounded-full border px-3 py-1.5 text-ui-caption transition-colors'
              >
                {prompt}
              </a>
            ))}
          </div>

          <div className='border-border mt-10 grid w-full grid-cols-2 gap-1 border-t pt-5 sm:grid-cols-4'>
            <Link to='/models' className='hover:bg-menu-hover flex flex-col gap-1 rounded-lg px-3 py-2.5 transition-colors'>
              <span className='text-foreground flex items-center gap-2 text-ui-caption font-medium'>
                <Layers className='size-4' />模型广场
              </span>
              <small className='text-foreground-subtlest text-ui-sm'>
                {stats.lines ? `${stats.lines} 条实时线路` : '价格、缓存与速度对比'}
              </small>
            </Link>
            <Link to='/developer' className='hover:bg-menu-hover flex flex-col gap-1 rounded-lg px-3 py-2.5 transition-colors'>
              <span className='text-foreground flex items-center gap-2 text-ui-caption font-medium'>
                <KeyRound className='size-4' />接入中心
              </span>
              <small className='text-foreground-subtlest text-ui-sm'>OpenAI / Anthropic 兼容接口</small>
            </Link>
            <Link to='/apps' className='hover:bg-menu-hover flex flex-col gap-1 rounded-lg px-3 py-2.5 transition-colors'>
              <span className='text-foreground flex items-center gap-2 text-ui-caption font-medium'>
                <Plug className='size-4' />客户端与工具
              </span>
              <small className='text-foreground-subtlest text-ui-sm'>{TOOL_COUNT} 个客户端、IDE 与平台入口</small>
            </Link>
            <Link to='/docs' className='hover:bg-menu-hover flex flex-col gap-1 rounded-lg px-3 py-2.5 transition-colors'>
              <span className='text-foreground flex items-center gap-2 text-ui-caption font-medium'>
                <BookOpen className='size-4' />API 文档
              </span>
              <small className='text-foreground-subtlest text-ui-sm'>接口说明与示例代码</small>
            </Link>
          </div>

          <div className='text-foreground-subtlest mt-5 flex flex-wrap items-center justify-center gap-x-4 gap-y-1 text-ui-sm'>
            <Link to='/guide' className='hover:text-foreground'>新手指南</Link>
            <Link to='/docs' className='hover:text-foreground'>API 文档</Link>
            <Link to='/status' className='hover:text-foreground'>服务状态</Link>
            {!user ? (
              <Link to='/sign-in' className='hover:text-foreground inline-flex items-center gap-1'>
                <LogIn className='size-3.5' />登录 / 注册
              </Link>
            ) : null}
          </div>
        </div>
      </div>
    </WorkspaceShell>
  )
}
