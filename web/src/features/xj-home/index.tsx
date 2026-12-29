import { Link } from '@tanstack/react-router'
import {
  ArrowRight,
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
      <div className='astra-home'>
        <div className='astra-home-center'>
          <div className='astra-home-brand' aria-hidden='true'>
            <AstraMark className='h-5 w-5' />
          </div>
          <h1>有什么可以帮你？</h1>
          <p className='astra-home-sub'>
            对话、写代码、查资料，或者接入 API 调用全部模型。
          </p>

          <a href={startHref()} className='astra-home-composer'>
            <span className='astra-home-placeholder'>给 Astra 发消息…</span>
            <div className='astra-home-composer-foot'>
              <div className='astra-home-tools'>
                <span><Sparkles className='h-3.5 w-3.5' />自动选模型</span>
                <span><Globe className='h-3.5 w-3.5' />联网搜索</span>
                <span><Paperclip className='h-3.5 w-3.5' />读取文件</span>
              </div>
              <span className='astra-home-send' aria-hidden='true'>
                <ArrowUp className='h-4 w-4' />
              </span>
            </div>
          </a>

          <div className='astra-home-prompts' aria-label='快速开始'>
            {PROMPTS.map((prompt) => (
              <a key={prompt} href={startHref(prompt)} className='astra-prompt-chip'>
                {prompt}
              </a>
            ))}
          </div>

          <div className='astra-home-links'>
            <Link to='/models' className='astra-home-card'>
              <span className='astra-home-card-icon'><Layers className='h-4 w-4' /></span>
              <b>模型广场</b>
              <small>{stats.lines ? `${stats.lines} 条实时线路` : '价格、缓存与速度对比'}</small>
              <em>查看模型 <ArrowRight className='h-3.5 w-3.5' /></em>
            </Link>
            <Link to='/developer' className='astra-home-card'>
              <span className='astra-home-card-icon'><KeyRound className='h-4 w-4' /></span>
              <b>接入中心</b>
              <small>OpenAI / Anthropic 兼容接口</small>
              <em>创建 API 密钥 <ArrowRight className='h-3.5 w-3.5' /></em>
            </Link>
            <Link to='/apps' className='astra-home-card'>
              <span className='astra-home-card-icon'><Plug className='h-4 w-4' /></span>
              <b>客户端与工具</b>
              <small>{TOOL_COUNT} 个客户端、IDE 与平台入口</small>
              <em>查看接入方式 <ArrowRight className='h-3.5 w-3.5' /></em>
            </Link>
            <Link to='/docs' className='astra-home-card'>
              <span className='astra-home-card-icon'><BookOpen className='h-4 w-4' /></span>
              <b>API 文档</b>
              <small>接口说明与示例代码</small>
              <em>阅读文档 <ArrowRight className='h-3.5 w-3.5' /></em>
            </Link>
          </div>

          <div className='astra-home-footer'>
            <Link to='/guide'>新手指南</Link>
            <Link to='/docs'>API 文档</Link>
            <Link to='/status'>服务状态</Link>
            {!user ? (
              <Link to='/sign-in'><LogIn className='mr-1 inline h-3.5 w-3.5' />登录 / 注册</Link>
            ) : null}
          </div>
        </div>
      </div>
    </WorkspaceShell>
  )
}
