import { useEffect, useState } from 'react'

import { getXjSiteContent } from '@/lib/xj-site-content'

import { DocVisualGuide } from './doc-visual-guide'
import { docPages } from './content/native'
import { SiteDocPage } from './site-doc-page'

export function AboutPage() {
  return (
    <SiteDocPage
      pageKey='about'
      title='关于星际'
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
          </div>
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
      subtitle='不用会写代码 · 五分钟左右能跑通 · 全程中文'
      nodes={docPages.guide}
      extra={<DocVisualGuide kind='guide' />}
    />
  )
}

export function HelpPage() {
  const [customHtml, setCustomHtml] = useState('')
  useEffect(() => {
    let alive = true
    getXjSiteContent().then((c) => {
      if (alive && c.faqHtml) setCustomHtml(c.faqHtml)
    })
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
      extra={<DocVisualGuide kind='help' />}
    />
  )
}

export function TermsPage() {
  return (
    <SiteDocPage pageKey='terms' title='服务条款' subtitle='适用于 xingji.badhope.top' nodes={docPages.terms} />
  )
}

export function PrivacyPage() {
  return <SiteDocPage pageKey='privacy' title='隐私政策' nodes={docPages.privacy} />
}

export function AupPage() {
  return <SiteDocPage pageKey='aup' title='可接受使用政策（AUP）' nodes={docPages.aup} />
}
