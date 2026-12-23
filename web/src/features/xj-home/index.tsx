import { Link } from '@tanstack/react-router'
import {
  ArrowRight,
  BookOpen,
  Gauge,
  KeyRound,
  Layers,
  LogIn,
  MessageSquare,
  Plug,
  Wallet,
} from 'lucide-react'
import { useMemo } from 'react'

import { WorkspaceShell, XingjiMark } from '@/components/layout/workspace-shell'
import { useAuthStore } from '@/stores/auth-store'

function useAccount() {
  const user = useAuthStore((s) => s.auth.user)
  const balance = useMemo(() => (((Number(user?.quota) || 0) / 500000) * 7.3).toFixed(2), [user?.quota])
  return { user, balance }
}

export function XingjiHomePage() {
  const { user, balance } = useAccount()

  return (
    <WorkspaceShell active='home' compactSidebar title='Astra'>
      <div className='xjh-wrap'>
        <style>{HOME_CSS}</style>

        <section className='xjh-hero'>
          <div className='xjh-mark'>
            <XingjiMark className='h-6 w-6' />
          </div>
          <p className='xjh-eyebrow'>Astra · 一个账号，对话与 API 共用</p>
          <h1>从对话开始，或先去挑模型</h1>
          <p className='xjh-sub'>
            两条路各走各的：对话用自己的中转 Key 直接聊；模型广场先看清价格、缓存和实测速度。
          </p>
        </section>

        <section className='xjh-cards'>
          <Link to='/' search={{ view: 'chat' } as never} className='xjh-card xjh-card-chat'>
            <span className='xjh-card-icon'>
              <MessageSquare className='h-5 w-5' />
            </span>
            <div className='xjh-card-body'>
              <h2>对话</h2>
              <p>登录后可用站内余额，也可以接入自己的 API Key。写代码、读文件、跑 Agent 任务都在这一个输入框里。</p>
              <span className='xjh-card-cta'>
                进入对话
                <ArrowRight className='h-3.5 w-3.5' />
              </span>
            </div>
          </Link>

          <Link to='/models' className='xjh-card'>
            <span className='xjh-card-icon'>
              <Layers className='h-5 w-5' />
            </span>
            <div className='xjh-card-body'>
              <h2>模型广场</h2>
              <p>按价格、分组、缓存命中与速度横向比较，每一档都写明倍率和实测数据，挑好再回来聊。</p>
              <span className='xjh-card-cta'>
                逛模型广场
                <ArrowRight className='h-3.5 w-3.5' />
              </span>
            </div>
          </Link>
        </section>

        <Link to='/apps' className='xjh-apps'>
          <span className='xjh-apps-icon'>
            <Plug className='h-5 w-5' />
          </span>
          <div className='xjh-apps-body'>
            <div className='xjh-apps-title'>
              外部应用接入
              <span className='xjh-apps-badge'>CC Switch 一键导入</span>
            </div>
            <p>WorkBuddy、ZCode、Codex、Claude Code——同一个地址和 Key，照着教程填就能用。</p>
          </div>
          <div className='xjh-apps-chips'>
            <span>WorkBuddy</span>
            <span>ZCode</span>
            <span>Codex</span>
            <span>CC Switch</span>
          </div>
          <ArrowRight className='xjh-apps-arrow' />
        </Link>

        <section className='xjh-links'>
          <a href='/models?board=speed' className='xjh-link'>
            <Gauge className='h-4 w-4' />
            <span>
              <b>速度榜</b>
              <small>各家线路实测吞吐</small>
            </span>
          </a>
          <Link to='/developer' className='xjh-link'>
            <KeyRound className='h-4 w-4' />
            <span>
              <b>接入 API</b>
              <small>OpenAI 兼容端点与密钥</small>
            </span>
          </Link>
          <Link to='/wallet' className='xjh-link'>
            <Wallet className='h-4 w-4' />
            <span>
              <b>钱包</b>
              <small>{user ? `余额 ¥${balance}` : '登录后查看余额'}</small>
            </span>
          </Link>
          <Link to='/docs' className='xjh-link'>
            <BookOpen className='h-4 w-4' />
            <span>
              <b>文档</b>
              <small>接口、参数与示例</small>
            </span>
          </Link>
        </section>

        <footer className='xjh-foot'>
          {user ? (
            <span>
              已登录 <b>{user.display_name || user.username}</b> · 余额 ¥{balance}
            </span>
          ) : (
            <Link to='/sign-in' className='xjh-login'>
              <LogIn className='h-3.5 w-3.5' />
              登录 / 注册
            </Link>
          )}
        </footer>
      </div>
    </WorkspaceShell>
  )
}

const HOME_CSS = `
.xjh-wrap { max-width: 980px; margin: 0 auto; padding: 56px 20px 72px; }
.xjh-hero { text-align: center; }
.xjh-mark { width: 48px; height: 48px; margin: 0 auto 18px; display: flex; align-items: center; justify-content: center; border-radius: 14px; background: var(--xjv-ink, #111); color: #fff; }
.xjh-eyebrow { font-size: 12px; letter-spacing: .04em; color: var(--xjv-sub, #667085); margin: 0 0 10px; }
.xjh-hero h1 { font-size: 30px; line-height: 1.25; font-weight: 650; letter-spacing: -.01em; margin: 0 0 12px; color: var(--xjv-ink, #111); }
.xjh-sub { max-width: 620px; margin: 0 auto; font-size: 13.5px; line-height: 1.75; color: var(--xjv-sub, #667085); }
.xjh-cards { display: grid; grid-template-columns: 1fr 1fr; gap: 16px; margin-top: 40px; }
.xjh-card { display: flex; gap: 14px; padding: 22px 22px 20px; border: 1px solid var(--xjv-line, #e6e8ec); border-radius: 18px; background: #fff; text-decoration: none; transition: border-color .18s ease, box-shadow .18s ease, transform .18s ease; }
.xjh-card:hover { border-color: #cfd4dc; box-shadow: 0 10px 28px rgba(16,24,40,.07); transform: translateY(-2px); }
.xjh-card-icon { flex: none; width: 38px; height: 38px; border-radius: 11px; display: flex; align-items: center; justify-content: center; background: #f4f5f7; color: #111; }
.xjh-card-chat .xjh-card-icon { background: #111; color: #fff; }
.xjh-card-body h2 { margin: 2px 0 6px; font-size: 16.5px; font-weight: 650; color: #111; }
.xjh-card-body p { margin: 0 0 14px; font-size: 12.5px; line-height: 1.7; color: #667085; }
.xjh-card-cta { display: inline-flex; align-items: center; gap: 5px; font-size: 12.5px; font-weight: 600; color: #111; }
.xjh-card:hover .xjh-card-cta svg { transform: translateX(2px); transition: transform .18s ease; }
.xjh-apps { display: flex; align-items: center; gap: 13px; margin-top: 16px; padding: 15px 17px; border: 1px solid var(--xjv-line, #e6e8ec); border-radius: 16px; background: #fff; text-decoration: none; transition: border-color .18s ease, box-shadow .18s ease, transform .18s ease; }
.xjh-apps:hover { border-color: #cfd4dc; box-shadow: 0 8px 22px rgba(16,24,40,.06); transform: translateY(-1px); }
.xjh-apps-icon { flex: none; width: 36px; height: 36px; border-radius: 10px; display: flex; align-items: center; justify-content: center; background: #f4f5f7; color: #111; }
.xjh-apps-body { flex: 1; min-width: 0; }
.xjh-apps-title { display: flex; align-items: center; flex-wrap: wrap; gap: 7px; font-size: 14px; font-weight: 650; color: #111; }
.xjh-apps-badge { padding: 2px 7px; border-radius: 999px; background: #f4f5f7; color: #667085; font-size: 10.5px; font-weight: 600; }
.xjh-apps-body p { margin: 3px 0 0; font-size: 12px; line-height: 1.6; color: #667085; }
.xjh-apps-chips { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 6px; }
.xjh-apps-chips span { padding: 3px 8px; border: 1px solid #e6e8ec; border-radius: 999px; background: #fafafa; color: #475467; font-size: 10.5px; }
.xjh-apps-arrow { flex: none; color: #8a93a2; }
.xjh-apps:hover .xjh-apps-arrow { transform: translateX(2px); transition: transform .18s ease; }
.xjh-links { display: grid; grid-template-columns: repeat(4, 1fr); gap: 12px; margin-top: 16px; }
.xjh-link { display: flex; align-items: center; gap: 10px; padding: 14px 14px; border: 1px solid var(--xjv-line, #e6e8ec); border-radius: 14px; background: #fff; text-decoration: none; color: #111; transition: background .16s ease, border-color .16s ease; }
.xjh-link:hover { background: #fafafa; border-color: #d5d9e0; }
.xjh-link svg { flex: none; color: #667085; }
.xjh-link b { display: block; font-size: 12.5px; font-weight: 600; }
.xjh-link small { display: block; margin-top: 2px; font-size: 11px; color: #8a93a2; }
.xjh-foot { margin-top: 34px; text-align: center; font-size: 12px; color: #8a93a2; }
.xjh-login { display: inline-flex; align-items: center; gap: 6px; padding: 8px 16px; border-radius: 999px; border: 1px solid #e6e8ec; color: #111; font-weight: 600; text-decoration: none; }
.xjh-login:hover { background: #f6f7f9; }
@media (min-width: 761px) { .xjh-login { display: none; } }
@media (max-width: 760px) {
  .xjh-wrap { padding: 32px 16px 104px; }
  .xjh-hero h1 { font-size: 23px; }
  .xjh-cards { grid-template-columns: 1fr; gap: 12px; margin-top: 26px; }
  .xjh-links { grid-template-columns: 1fr 1fr; }
  .xjh-card { padding: 18px 16px; }
  .xjh-apps { align-items: flex-start; padding: 14px; }
  .xjh-apps-chips { display: none; }
  .xjh-apps-arrow { margin-top: 2px; }
}
`
