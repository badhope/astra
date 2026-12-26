import { Link } from '@tanstack/react-router'
import {
  ArrowRight,
  ArrowUpRight,
  CalendarCheck,
  Check,
  Copy,
  Gauge,
  KeyRound,
  Layers,
  LogIn,
  MessageSquare,
  Plug,
  Wallet,
} from 'lucide-react'
import { useMemo, useState } from 'react'

import { WorkspaceShell } from '@/components/layout/workspace-shell'
import { TOOL_COUNT } from '@/features/site-pages/apps-tool-directory'
import { useSiteStats } from '@/features/site-pages/lib/site-stats'
import { copyToClipboard } from '@/lib/copy-to-clipboard'
import { useAuthStore } from '@/stores/auth-store'

const BASE_URL = 'https://astra.badhope.top/v1'
const FREE_DAILY_LIMIT = 20

function useAccount() {
  const user = useAuthStore((s) => s.auth.user)
  const balance = useMemo(() => (((Number(user?.quota) || 0) / 500000) * 7.3).toFixed(2), [user?.quota])
  return { user, balance }
}

export function AstraHomePage() {
  const { user, balance } = useAccount()
  const stats = useSiteStats()
  const [copiedBase, setCopiedBase] = useState(false)

  const copyBase = () => {
    void copyToClipboard(BASE_URL).then((ok) => {
      if (!ok) return
      setCopiedBase(true)
      window.setTimeout(() => setCopiedBase(false), 1600)
    })
  }

  return (
    <WorkspaceShell active='home' compactSidebar title='总览'>
      <div className='xjh-wrap'>
        <section className='xjh-hero'>
          <div>
            <div className='xjh-eyebrow'>ASTRA WORKSPACE · 统一入口</div>
            <h1>一个入口，<br />进入全部模型与工具。</h1>
            <p className='xjh-lead'>
              对话用你自己的 Key，或注册后用站内余额调用全部模型。挑模型、接客户端、查文档、管密钥，都从这里开始。
            </p>
          </div>
          <div className='xjh-hero-stats' aria-label='站点概览'>
            <div className='xjh-stat'>
              <b>{stats.lines || '—'}</b>
              <span>条模型线路<br />实时价格与速度</span>
            </div>
            <div className='xjh-stat'>
              <b>{TOOL_COUNT}</b>
              <span>个接入工具<br />国内外客户端与 IDE</span>
            </div>
            <div className='xjh-stat'>
              <b>{FREE_DAILY_LIMIT}</b>
              <span>次每日免费<br />登录用户免费模型额度</span>
            </div>
          </div>
        </section>

        <div className='xjh-entry-grid'>
          <Link to='/' search={{ view: 'chat' } as never} className='xjh-card xjh-chat-entry'>
            <div className='xjh-entry-head'>
              <span className='xjh-icon dark'><MessageSquare className='h-[19px] w-[19px]' /></span>
              <div>
                <h2>开始对话</h2>
                <p>写代码、读文件、跑 Agent 任务，从同一个输入框开始。</p>
              </div>
            </div>
            <div className='xjh-chat-box'>
              <span className='xjh-chat-ph'>问点什么，或把文件拖到这里…</span>
              <div className='xjh-chat-foot'>
                <div className='xjh-chips'>
                  <span className='xjh-chip'>自动选模型</span>
                  <span className='xjh-chip'>联网搜索</span>
                  <span className='xjh-chip'>读取文件</span>
                </div>
                <span className='xjh-send' aria-hidden='true'><ArrowUpRight className='h-4 w-4' /></span>
              </div>
            </div>
            <div className='xjh-chat-links'>
              <span>也可接自己的 Base URL 与 API Key，不经过本站余额。</span>
              <span className='xjh-arrow-link'>进入对话 <ArrowRight className='h-3.5 w-3.5' /></span>
            </div>
          </Link>

          <section className='xjh-card xjh-api-entry'>
            <div className='xjh-entry-head'>
              <span className='xjh-icon'><KeyRound className='h-[19px] w-[19px]' /></span>
              <div>
                <h2>调用 API</h2>
                <p>兼容 OpenAI / Anthropic / Responses 协议，一个密钥调用全部模型。</p>
              </div>
            </div>
            <div className='xjh-step'>
              <span className='xjh-step-n'>1</span>
              <div style={{ flex: 1, minWidth: 0 }}>
                <div className='xjh-step-title'>复制 Base URL</div>
                <div className='xjh-api-base'>
                  <code>{BASE_URL}</code>
                  <button type='button' className='xjh-copy-dark' onClick={copyBase} aria-label='复制 Base URL'>
                    {copiedBase ? <Check className='h-3 w-3' /> : <Copy className='h-3 w-3' />}
                    {copiedBase ? '已复制' : '复制'}
                  </button>
                </div>
              </div>
            </div>
            <div className='xjh-step'>
              <span className='xjh-step-n'>2</span>
              <div>
                <div className='xjh-step-title'>创建密钥并选择分组</div>
                <div className='xjh-step-desc'>默认分组即可调用全部在售模型；生成后可随时停用或重置。</div>
              </div>
            </div>
            <div className='xjh-api-actions'>
              <Link to='/developer' className='xjh-btn-dark'>进入接入中心 <ArrowRight className='h-3.5 w-3.5' /></Link>
              <Link to='/developer/playground' className='xjh-btn-dark ghost'>在线调试台</Link>
            </div>
          </section>
        </div>

        <div className='xjh-shortcuts'>
          <Link to='/models' className='xjh-shortcut'>
            <div className='xjh-shortcut-top'>
              <span className='xjh-icon'><Layers className='h-[17px] w-[17px]' /></span>
              <span className='metric'>{stats.lines || '—'} 条线路</span>
            </div>
            <div>
              <h3>模型广场</h3>
              <p>按价格、缓存命中率与实测速度比较，挑好再回到对话。</p>
            </div>
            <span className='xjh-arrow-link'>去挑模型 <ArrowRight className='h-3.5 w-3.5' /></span>
          </Link>
          <Link to='/apps' className='xjh-shortcut'>
            <div className='xjh-shortcut-top'>
              <span className='xjh-icon'><Plug className='h-[17px] w-[17px]' /></span>
              <span className='metric'>{TOOL_COUNT} 个入口</span>
            </div>
            <div>
              <h3>客户端与工具</h3>
              <p>WorkBuddy、ZCode、Codex、Cursor、Claude Code 的接入说明。</p>
            </div>
            <span className='xjh-arrow-link'>查看全部工具 <ArrowRight className='h-3.5 w-3.5' /></span>
          </Link>
          <Link to='/wallet' className='xjh-shortcut'>
            <div className='xjh-shortcut-top'>
              <span className='xjh-icon'><Wallet className='h-[17px] w-[17px]' /></span>
              <span className='metric'>按量计费</span>
            </div>
            <div>
              <h3>钱包与用量</h3>
              <p>{user ? `当前余额 ¥${balance}` : '余额、卡密兑换和每次调用的消耗明细。'}</p>
            </div>
            <span className='xjh-arrow-link'>打开钱包 <ArrowRight className='h-3.5 w-3.5' /></span>
          </Link>
          <Link to='/points' className='xjh-shortcut'>
            <div className='xjh-shortcut-top'>
              <span className='xjh-icon'><CalendarCheck className='h-[17px] w-[17px]' /></span>
              <span className='metric'>+5 / 天</span>
            </div>
            <div>
              <h3>签到积分</h3>
              <p>每日签到领积分，免费额度用完后继续调用。</p>
            </div>
            <span className='xjh-arrow-link'>去签到 <ArrowRight className='h-3.5 w-3.5' /></span>
          </Link>
        </div>

        <div className='xjh-bottom-strip'>
          <span>
            不知道从哪里开始？先看 <b style={{ color: 'var(--xjv-ink)' }}>4 步接入图解</b>，或直接复制 Base URL 跑一条请求。
          </span>
          <div className='xjh-bottom-links'>
            <Link to='/guide'>新手指南</Link>
            <Link to='/docs'>API 文档</Link>
            <a href='/models?board=speed'><Gauge className='mr-1 inline h-3.5 w-3.5' />速度榜</a>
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
