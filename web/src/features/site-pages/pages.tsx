import { useEffect, useState } from 'react'

import { getAstraSiteContent } from '@/lib/astra-site-content'

import { DocVisualGuide } from './doc-visual-guide'
import { docPages } from './content/native'
import { SiteDocPage } from './site-doc-page'


const DOC_QUICK_LINKS = [
  { href: '/apps', label: '客户端与工具接入', desc: '86 国内外客户端、IDE、API 与自动化平台' },
  { href: '/developer/keys', label: 'API 密钥', desc: '创建、复制或重置密钥' },
  { href: '/models', label: '模型广场', desc: '查看价格、分组与完整模型 ID' },
  { href: '/tools', label: '在线工具台', desc: '不用装软件：解析文档、抓网页、直接对话' },
  { href: '/developer/usage', label: '调用记录', desc: '查看每次请求与消耗明细' },
  { href: '/help', label: '帮助中心', desc: '购买、兑换、找回、退款与报错' },
]

function DocQuickLinks() {
  return (
    <div className='mb-5'>
      <div className='mb-2 text-xs font-semibold tracking-wide text-muted-foreground'>常用入口 · 随时直达</div>
      <div className='grid gap-2 sm:grid-cols-2 lg:grid-cols-3'>
        {DOC_QUICK_LINKS.map((item) => (
          <a
            key={item.href}
            href={item.href}
            className='rounded-xl border border-border bg-card/75 px-3.5 py-3 shadow-sm backdrop-blur transition-colors hover:bg-accent'
          >
            <b className='block text-[13px] font-semibold text-foreground'>{item.label} →</b>
            <span className='mt-1 block text-[11.5px] leading-5 text-muted-foreground'>{item.desc}</span>
          </a>
        ))}
      </div>
    </div>
  )
}

export function AboutPage() {
  return (
    <SiteDocPage
      pageKey='about'
      title='关于Astra'
      subtitle='一句话版本：一个密钥，调 {{model_total}} 个模型，模型广场明码标价，按量计费。'
      nodes={docPages.about}
    />
  )
}

export function DocsPage() {
  return (
    <SiteDocPage
      pageKey='docs'
      title='API 文档'
      subtitle='OpenAI 兼容接口 · 一个密钥调用全部模型 · 按 token 计费'
      nodes={docPages.docs}
      extra={
        <>
          <div className='mb-5 flex flex-wrap items-center gap-2 rounded-2xl border border-border bg-card/70 px-3.5 py-2.5 text-xs shadow-sm backdrop-blur'>
            <span className='text-muted-foreground'>下面这套接口用本站密钥和余额；想在网页里聊天，回「对话」填自己的中转 Key 即可，两套互不影响。</span>
            <a
              href='/developer/keys'
              className='inline-flex items-center rounded-lg bg-foreground px-2.5 py-1.5 font-medium text-background shadow-sm transition-opacity hover:opacity-90'
            >
              管理 API 密钥 →
            </a>
            <a
              href='/developer/usage'
              className='inline-flex items-center rounded-lg border border-border bg-card px-2.5 py-1.5 text-foreground transition-colors hover:bg-accent'
            >
              查看调用记录
            </a>
            <a
              href='/apps'
              className='inline-flex items-center rounded-lg border border-border bg-card px-2.5 py-1.5 text-foreground transition-colors hover:bg-accent'
            >
              客户端与工具接入（86 工具）→
            </a>
          </div>
          <DocQuickLinks />
          <DocVisualGuide kind='docs' />
        </>
      }
    />
  )
}

export function GuidePage() {
  return (
    <SiteDocPage
      pageKey='guide'
      title='新手指南'
      subtitle='不用会写代码 · 五分钟左右能跑通 · 全程中文 · 含 86 客户端与工具入口'
      nodes={docPages.guide}
      extra={
        <>
          <div className='mb-5 flex flex-wrap items-center gap-2 rounded-2xl border border-border bg-card/70 px-3.5 py-2.5 text-xs shadow-sm backdrop-blur'>
            <span className='text-muted-foreground'>要在 WorkBuddy、ZCode、Codex、Claude Code 里用？</span>
            <a
              href='/apps'
              className='inline-flex items-center rounded-lg bg-foreground px-2.5 py-1.5 font-medium text-background shadow-sm transition-opacity hover:opacity-90'
            >
              查看客户端与工具接入 →
            </a>
          </div>
          <DocQuickLinks />
          <DocVisualGuide kind='guide' />
        </>
      }
    />
  )
}

export function HelpPage() {
  const [customHtml, setCustomHtml] = useState('')
  useEffect(() => {
    let alive = true
    getAstraSiteContent().then((c) => {
      if (alive && c.faqHtml) setCustomHtml(c.faqHtml)
    }).catch(() => {})
    return () => {
      alive = false
    }
  }, [])
  return (
    <SiteDocPage
      key={customHtml ? 'help-custom' : 'help'}
      pageKey='help'
      title='帮助中心'
      subtitle='购买 · 兑换 · 找回 · 退款 · 客服 · 限流，一页说清'
      nodes={docPages.help}
      html={customHtml || undefined}
      extra={<><DocQuickLinks /><DocVisualGuide kind='help' /></>}
    />
  )
}

export function TermsPage() {
  return (
    <SiteDocPage pageKey='terms' title='服务条款' subtitle='适用于 astra.badhope.top' nodes={docPages.terms} />
  )
}

export function PrivacyPage() {
  return <SiteDocPage pageKey='privacy' title='隐私政策' nodes={docPages.privacy} />
}

export function AupPage() {
  return <SiteDocPage pageKey='aup' title='可接受使用政策（AUP）' nodes={docPages.aup} />
}
