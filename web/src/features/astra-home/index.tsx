import { Link } from '@tanstack/react-router'
import {
  ArrowRight,
  ArrowUp,
  BookOpen,
  Code2,
  Globe,
  KeyRound,
  Layers,
  Lightbulb,
  LogIn,
  Paperclip,
  PenLine,
  Plug,
  Route,
  Sparkles,
} from 'lucide-react'

import { AstraMark, WorkspaceShell } from '@/components/layout/workspace-shell'
import { TOOL_COUNT } from '@/features/site-pages/apps-tool-directory'
import { useSiteStats } from '@/features/site-pages/lib/site-stats'
import { useAuthStore } from '@/stores/auth-store'

const PROMPTS = [
  { text: '帮我写一段代码', detail: '生成、调试或解释代码', icon: Code2 },
  { text: '解释一个技术概念', detail: '用例子把原理讲清楚', icon: Lightbulb },
  { text: '帮我润色一段文字', detail: '让表达更准确、自然', icon: PenLine },
  { text: '规划一个学习路线', detail: '拆成可执行的阶段', icon: Route },
] as const

export function AstraHomePage() {
  const user = useAuthStore((s) => s.auth.user)
  const stats = useSiteStats()

  const startHref = (q?: string) => {
    const target = q ? `/?view=chat&q=${encodeURIComponent(q)}` : '/?view=chat'
    return user ? target : `/sign-in?redirect=${encodeURIComponent(target)}`
  }

  return (
    <WorkspaceShell active='home' compactSidebar title='首页'>
      <div className='astra-home-studio'>
        <div className='astra-home-aura' aria-hidden='true' />
        <div className='astra-home-wrap'>
          <section className='astra-home-hero' aria-labelledby='astra-home-title'>
            <div className='astra-home-eyebrow'>
              <span className='astra-home-eyebrow-dot' aria-hidden='true' />
              ASTRA · AI GATEWAY &amp; AGENT WORKSPACE
            </div>
            <h1 id='astra-home-title' className='astra-home-title'>
              有什么可以帮你？
            </h1>
            <p className='astra-home-lead'>
              对话、写代码、查资料，或把一个完整任务交给可托管的 Agent。
              <br className='astra-home-lead-break' />
              一个入口，调用全部模型与工具。
            </p>

            <div className='astra-home-stats' aria-label='平台实时概览'>
              <span><b>{stats.total}</b> 个模型</span>
              <i aria-hidden='true' />
              <span><b>{stats.lines}</b> 条实时线路</span>
              <i aria-hidden='true' />
              <span><b>{stats.free}</b> 个免费模型</span>
              <i aria-hidden='true' />
              <span className='astra-home-stats-compat'>OpenAI / Anthropic 兼容</span>
            </div>

            <a href={startHref()} className='astra-home-composer' aria-label='开始与 Astra 对话'>
              <span className='astra-home-composer-placeholder'>
                给 Astra 发消息、写代码，或交给 Agent 一个任务…
              </span>
              <span className='astra-home-composer-bar'>
                <span className='astra-home-composer-chips'>
                  <span><Sparkles />自动选模型</span>
                  <span><Globe />联网搜索</span>
                  <span><Paperclip />读取文件</span>
                  <span className='astra-home-composer-new'><AstraMark />Agent 任务</span>
                </span>
                <span className='astra-home-composer-send' aria-hidden='true'>
                  <ArrowUp />
                </span>
              </span>
            </a>

            <div className='astra-home-prompts' aria-label='快速开始'>
              {PROMPTS.map((p) => {
                const Icon = p.icon
                return (
                  <a key={p.text} href={startHref(p.text)} className='astra-home-prompt'>
                    <span className='astra-home-prompt-icon'><Icon /></span>
                    <span className='astra-home-prompt-copy'>
                      <b>{p.text}</b>
                      <small>{p.detail}</small>
                    </span>
                    <ArrowRight className='astra-home-prompt-arrow' />
                  </a>
                )
              })}
            </div>
          </section>

          <section className='astra-home-features' aria-label='平台入口'>
            <div className='astra-home-features-head'>
              <span>探索 Astra</span>
              <i aria-hidden='true' />
            </div>
            <div className='astra-home-feature-grid'>
              <Link to='/models' className='astra-home-feature'>
                <span className='astra-home-feature-icon tone-blue'><Layers /></span>
                <span className='astra-home-feature-copy'>
                  <b>模型广场</b>
                  <small>{stats.lines ? `${stats.lines} 条实时线路 · 价格、缓存与速度对比` : '价格、缓存与速度对比'}</small>
                </span>
                <ArrowRight className='astra-home-feature-arrow' />
              </Link>
              <Link to='/developer' className='astra-home-feature'>
                <span className='astra-home-feature-icon tone-violet'><KeyRound /></span>
                <span className='astra-home-feature-copy'>
                  <b>接入中心</b>
                  <small>OpenAI / Anthropic 兼容接口与密钥管理</small>
                </span>
                <ArrowRight className='astra-home-feature-arrow' />
              </Link>
              <Link to='/apps' className='astra-home-feature'>
                <span className='astra-home-feature-icon tone-teal'><Plug /></span>
                <span className='astra-home-feature-copy'>
                  <b>客户端与工具</b>
                  <small>{TOOL_COUNT} 个客户端、IDE 与平台入口</small>
                </span>
                <ArrowRight className='astra-home-feature-arrow' />
              </Link>
              <Link to='/docs' className='astra-home-feature'>
                <span className='astra-home-feature-icon tone-amber'><BookOpen /></span>
                <span className='astra-home-feature-copy'>
                  <b>API 文档</b>
                  <small>接口说明、参数与可直接运行的示例</small>
                </span>
                <ArrowRight className='astra-home-feature-arrow' />
              </Link>
            </div>
          </section>

          <footer className='astra-home-footer'>
            <Link to='/guide'>新手指南</Link>
            <Link to='/docs'>API 文档</Link>
            <Link to='/status'>服务状态</Link>
            {!user ? (
              <Link to='/sign-in' className='inline-flex items-center gap-1'>
                <LogIn className='size-3.5' />登录 / 注册
              </Link>
            ) : null}
          </footer>
        </div>
      </div>
    </WorkspaceShell>
  )
}
