// 原生内容页：统一布局 + 内容树由 React 组件渲染，不使用 dangerouslySetInnerHTML
import { ArrowLeft } from 'lucide-react'
import { createElement, type MouseEvent, type ReactNode, useEffect, useMemo, useRef, useState } from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

import { PublicLayout } from '@/components/layout/components/public-layout'
import { PageTransition } from '@/components/page-transition'

import './site-doc.css'
import type { DocNode } from './content/native'
import { fillStats, tierRowsData, useSiteStats, type SiteStats } from './lib/site-stats'

type Props = {
  title: string
  subtitle?: string
  nodes?: DocNode[]
  /** 管理后台自定义帮助内容（用户/站长自行填写的 HTML），客户端解析为 React 节点渲染。 */
  html?: string
  footnote?: string
  extra?: ReactNode
  pageKey: string
}

function parseHtmlToNodes(html: string): DocNode[] {
  if (!html || typeof window === 'undefined' || typeof DOMParser === 'undefined') return []
  const doc = new DOMParser().parseFromString(html, 'text/html')
  const convert = (child: ChildNode): DocNode | null => {
    if (child.nodeType === Node.TEXT_NODE) return { t: 'text', v: child.textContent || '' }
    if (child.nodeType !== Node.ELEMENT_NODE) return null
    const el = child as HTMLElement
    const tag = el.tagName.toLowerCase()
    if (tag === 'script' || tag === 'style') return null
    const node: Extract<DocNode, { t: 'el' }> = { t: 'el', tag, c: [] }
    const cls = el.getAttribute('class')
    if (cls) node.cls = cls
    const id = el.getAttribute('id')
    if (id) node.id = id
    const href = el.getAttribute('href')
    if (href) node.href = href
    const target = el.getAttribute('target')
    if (target) node.target = target
    const rel = el.getAttribute('rel')
    if (rel) node.rel = rel
    const title = el.getAttribute('title')
    if (title) node.title = title
    const copy = el.getAttribute('data-copy')
    if (copy) node.copy = copy
    node.c = Array.from(el.childNodes)
      .map(convert)
      .filter((n): n is DocNode => Boolean(n))
    return node
  }
  return Array.from(doc.body.childNodes)
    .map(convert)
    .filter((n): n is DocNode => Boolean(n))
}


type DocHeading = { id: string; text: string; level: 2 | 3 }

function nodePlainText(node: DocNode): string {
  if (node.t === 'text') return node.v
  return (node.c || []).map(nodePlainText).join('')
}

function collectDocHeadings(nodes: DocNode[]): { nodes: DocNode[]; headings: DocHeading[] } {
  const headings: DocHeading[] = []
  let seq = 0
  const walk = (list: DocNode[]): DocNode[] =>
    list.map((node) => {
      if (node.t !== 'el') return node
      if (node.tag === 'h2' || node.tag === 'h3') {
        const text = nodePlainText(node).replace(/\s+/g, ' ').trim()
        if (text) {
          const id = node.id || `doc-sec-${++seq}`
          headings.push({ id, text, level: node.tag === 'h2' ? 2 : 3 })
          return node.c ? { ...node, id, c: walk(node.c) } : { ...node, id }
        }
      }
      return node.c ? { ...node, c: walk(node.c) } : node
    })
  return { nodes: walk(nodes), headings }
}

function CopyTextButton(props: { text: string; className?: string; children: ReactNode }) {
  const [copied, setCopied] = useState(false)
  const onClick = () => {
    const done = () => {
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1500)
    }
    if (navigator.clipboard?.writeText) {
      navigator.clipboard.writeText(props.text).then(done).catch(done)
    } else {
      done()
    }
  }
  return (
    <button type='button' className={props.className} onClick={onClick}>
      {copied ? '已复制' : props.children}
    </button>
  )
}

function TierRows() {
  return (
    <>
      {tierRowsData(false).map((row) => (
        <tr key={row.name}>
          <td>{row.name}</td>
          <td>¥{row.price}</td>
          <td>{row.quota}</td>
          <td>{row.fit}</td>
        </tr>
      ))}
    </>
  )
}

function DocLink(props: {
  href: string
  className?: string
  target?: string
  rel?: string
  title?: string
  children: ReactNode
}) {
  const navigate = useNavigate()
  const { href } = props
  const isInternal = href.startsWith('/') && !href.startsWith('//') && !href.includes('#')
  const onClick = (e: MouseEvent<HTMLAnchorElement>) => {
    if (!isInternal || e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) {
      return
    }
    e.preventDefault()
    const [pathname, query = ''] = href.split('?')
    const search: Record<string, string> = {}
    new URLSearchParams(query).forEach((value, key) => {
      search[key] = value
    })
    void navigate({
      to: pathname as never,
      search: (Object.keys(search).length > 0 ? search : undefined) as never,
    })
  }
  return (
    <a
      href={href}
      className={props.className}
      target={props.target}
      rel={props.rel}
      title={props.title}
      onClick={onClick}
    >
      {props.children}
    </a>
  )
}

function renderText(value: string, stats: SiteStats): ReactNode {
  if (!value.includes('{{tier_rows}}')) return fillStats(value, stats)
  const parts = value.split('{{tier_rows}}')
  const out: ReactNode[] = []
  parts.forEach((part, idx) => {
    if (part.trim()) out.push(fillStats(part.trim(), stats))
    if (idx < parts.length - 1) out.push(<TierRows key={`tier-${idx}`} />)
  })
  return out
}

function DocNodeView(props: { node: DocNode; stats: SiteStats; index: number }) {
  const { node, stats } = props
  if (node.t === 'text') return <>{renderText(node.v, stats)}</>
  const tag = node.tag
  const tableGroup = ['table', 'thead', 'tbody', 'tfoot', 'tr', 'colgroup'].includes(tag)
  const children = (node.c || [])
    .map((child, idx) => {
      if (tableGroup && child.t === 'text' && !child.v.trim()) return null
      return <DocNodeView key={idx} node={child} stats={stats} index={idx} />
    })
    .filter((n) => n !== null)
  if (tag === 'a') {
    return (
      <DocLink
        href={node.href || '#'}
        className={node.cls}
        target={node.target}
        rel={node.rel}
        title={node.title}
      >
        {children}
      </DocLink>
    )
  }
  if (tag === 'button' && node.copy) {
    return (
      <CopyTextButton text={node.copy} className={node.cls}>
        {children}
      </CopyTextButton>
    )
  }
  const attrs: Record<string, unknown> = {}
  if (node.cls) attrs.className = node.cls
  if (node.id) attrs.id = node.id
  if (node.title) attrs.title = node.title
  if (node.target) attrs.target = node.target
  if (node.rel) attrs.rel = node.rel
  return createElement(tag, attrs, ...children)
}

export function SiteDocPage(props: Props) {
  const stats = useSiteStats()
  const { i18n } = useTranslation()
  const isEn = String(i18n.resolvedLanguage || i18n.language || 'zh')
    .toLowerCase()
    .startsWith('en')
  const customNodes = useMemo(() => (props.html ? parseHtmlToNodes(props.html) : null), [props.html])
  const rawNodes = customNodes || props.nodes || []
  const { nodes, headings } = useMemo(() => collectDocHeadings(rawNodes), [rawNodes])
  const [activeId, setActiveId] = useState('')
  const progressRef = useRef<HTMLDivElement | null>(null)
  const headingsKey = headings.map((h) => h.id).join('|')

  useEffect(() => {
    if (headings.length === 0) return
    let raf = 0
    const update = () => {
      raf = 0
      let current = headings[0].id
      for (const h of headings) {
        const el = document.getElementById(h.id)
        if (el && el.getBoundingClientRect().top <= 150) current = h.id
      }
      setActiveId(current)
      const scrollable = document.documentElement.scrollHeight - window.innerHeight
      const p = scrollable > 0 ? Math.min(1, Math.max(0, window.scrollY / scrollable)) : 0
      if (progressRef.current) progressRef.current.style.transform = `scaleX(${p})`
    }
    const onScroll = () => {
      if (!raf) raf = window.requestAnimationFrame(update)
    }
    update()
    window.addEventListener('scroll', onScroll, { passive: true })
    window.addEventListener('resize', onScroll)
    return () => {
      if (raf) window.cancelAnimationFrame(raf)
      window.removeEventListener('scroll', onScroll)
      window.removeEventListener('resize', onScroll)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [headingsKey])

  const jumpTo = (event: MouseEvent<HTMLAnchorElement>, id: string) => {
    event.preventDefault()
    const el = document.getElementById(id)
    if (!el) return
    const reduce = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
    el.scrollIntoView({ behavior: reduce ? 'auto' : 'smooth', block: 'start' })
    setActiveId(id)
    try {
      window.history.replaceState(null, '', `#${id}`)
    } catch {
      // ignore
    }
  }

  return (
    <PublicLayout showMainContainer={false}>
      <div ref={progressRef} className='xj-reading-progress' style={{ transform: 'scaleX(0)' }} aria-hidden='true' />
      <PageTransition className='cosmic-card cosmic-doc-sheet mx-auto mt-2 w-full max-w-[1200px] px-4 pb-10 pt-20 sm:mt-6 sm:px-7 sm:pt-11 lg:px-9'>
        <header className='mb-6 flex items-start justify-between gap-3 border-b border-border/60 pb-5'>
          <div className='min-w-0 flex-1 space-y-2'>
            <div className='flex flex-wrap items-center gap-2 text-[11px] font-semibold tracking-[0.12em] text-primary uppercase'>
              <span>ASTRA DOCS</span>
              <span className='h-1 w-1 rounded-full bg-primary/40' />
              <span className='text-muted-foreground/70'>{props.pageKey}</span>
            </div>
            <h1 className='text-[var(--cos-ink)] text-2xl font-bold tracking-tight sm:text-[32px] sm:leading-tight'>
              {props.title}
            </h1>
            {props.subtitle ? (
              <p className='text-muted-foreground max-w-3xl text-sm leading-6 text-pretty'>
                {fillStats(props.subtitle, stats, isEn ? 'en' : 'zh')}
              </p>
            ) : null}
          </div>
          <Link
            to='/'
            className='inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full border border-border/60 bg-card/70 px-3 py-1.5 text-xs text-muted-foreground shadow-sm transition-colors hover:border-primary/35 hover:text-foreground sm:text-[13px]'
          >
            <ArrowLeft className='size-4' />
            {isEn ? 'Back to home' : '返回首页'}
          </Link>
        </header>
        {props.extra}

        {headings.length >= 2 && (
          <details className='mb-5 rounded-2xl border border-border/70 bg-muted/30 px-3.5 py-2.5 lg:hidden'>
            <summary className='cursor-pointer select-none text-xs font-semibold text-foreground'>
              {isEn ? 'On this page' : '本页目录'}
            </summary>
            <nav className='mt-2.5 grid grid-cols-1 gap-1 sm:grid-cols-2' aria-label={isEn ? 'On this page' : '本页目录'}>
              {headings.map((h) => (
                <a
                  key={h.id}
                  href={`#${h.id}`}
                  onClick={(e) => jumpTo(e, h.id)}
                  className='rounded-lg px-2 py-1.5 text-xs leading-snug text-muted-foreground hover:bg-background hover:text-foreground'
                  style={{ paddingLeft: h.level === 3 ? '1.25rem' : undefined }}
                >
                  {h.text}
                </a>
              ))}
            </nav>
          </details>
        )}

        <div className={headings.length >= 2 ? 'xj-doc-layout' : ''}>
          <div className={'site-doc min-w-0 doc-' + props.pageKey}>
            {nodes.map((node, idx) => (
              <DocNodeView key={idx} node={node} stats={stats} index={idx} />
            ))}
            {props.footnote ? (
              <p className='text-muted-foreground mt-10 text-xs'>{props.footnote}</p>
            ) : null}
          </div>

          {headings.length >= 2 && (
            <aside className='hidden lg:block' aria-label={isEn ? 'On this page' : '本页目录'}>
              <nav className='xj-doc-toc'>
                <div className='xj-doc-toc-title'>{isEn ? 'On this page' : '本页目录'}</div>
                <div className='xj-doc-toc-list'>
                  {headings.map((h) => (
                    <a
                      key={h.id}
                      href={`#${h.id}`}
                      onClick={(e) => jumpTo(e, h.id)}
                      data-level={h.level}
                      data-active={activeId === h.id}
                      className='xj-doc-toc-link'
                    >
                      {h.text}
                    </a>
                  ))}
                </div>
              </nav>
            </aside>
          )}
        </div>
      </PageTransition>
    </PublicLayout>
  )
}
