import { Link } from '@tanstack/react-router'
import { Fragment, useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { useSystemConfig } from '@/hooks/use-system-config'
import { cn } from '@/lib/utils'

interface FooterLink {
  text: string
  href: string
}

interface FooterColumnProps {
  title: string
  links: FooterLink[]
}

interface FooterProps {
  logo?: string
  name?: string
  columns?: FooterColumnProps[]
  copyright?: string
  className?: string
}

function FooterLinkItem(props: { link: FooterLink }) {
  const { t } = useTranslation()
  const isExternal = props.link.href.startsWith('http')
  const label = t(props.link.text)
  const className =
    'text-muted-foreground/78 hover:text-foreground inline-flex text-[13px] leading-6 transition-colors duration-200'

  if (isExternal) {
    return (
      <a
        href={props.link.href}
        target='_blank'
        rel='noopener noreferrer'
        className={className}
      >
        {label}
      </a>
    )
  }

  if (props.link.href.includes('?') || props.link.href.includes('#')) {
    return (
      <a href={props.link.href} className={className}>
        {label}
      </a>
    )
  }

  return (
    <Link to={props.link.href} className={className}>
      {label}
    </Link>
  )
}

export function Footer(props: FooterProps) {
  const { t } = useTranslation()
  const { systemName, logo: systemLogo } = useSystemConfig()

  const displayLogo = systemLogo || props.logo || '/logo.png'
  const displayName = systemName || props.name || '星际'
  const currentYear = new Date().getFullYear()

  const fallbackColumns = useMemo<FooterColumnProps[]>(
    () => [
      {
        title: '产品',
        links: [
          { text: '开始对话', href: '/' },
          { text: '模型广场', href: '/models' },
          { text: '速度榜', href: '/models?board=speed' },
          { text: '免费模型', href: '/models?costType=free' },
          { text: '服务状态', href: '/status' },
        ],
      },
      {
        title: '开发者',
        links: [
          { text: '接入中心', href: '/developer' },
          { text: '客户端与工具接入', href: '/apps' },
          { text: 'API 密钥', href: '/developer/keys' },
          { text: 'API 文档', href: '/docs' },
          { text: 'API 调试台', href: '/developer/playground' },
          { text: '在线工具台', href: '/tools' },
        ],
      },
      {
        title: '账户',
        links: [
          { text: '钱包充值', href: '/wallet' },
          { text: '用量日志', href: '/developer/usage' },
          { text: '账号设置', href: '/settings/profile' },
          { text: '新手指南', href: '/guide' },
        ],
      },
      {
        title: '关于与条款',
        links: [
          { text: '关于我们', href: '/about' },
          { text: '帮助中心', href: '/help' },
          { text: '提交工单', href: '/support' },
          { text: '服务条款', href: '/terms' },
          { text: '隐私政策', href: '/privacy' },
        ],
      },
    ],
    []
  )

  const displayColumns = props.columns ?? fallbackColumns

  return (
    <footer
      className={cn(
        'border-border/45 relative z-10 mt-8 border-t bg-gradient-to-b from-transparent to-white/35 dark:to-slate-950/30',
        props.className
      )}
    >
      <div className='mx-auto w-full max-w-[1240px] px-4 pt-10 pb-7 sm:px-6 sm:pt-12 xl:px-8'>
        <div className='grid gap-9 lg:grid-cols-[minmax(240px,1.05fr)_minmax(0,2.4fr)] lg:gap-16'>
          {/* 品牌区 */}
          <div className='min-w-0'>
            <Link to='/' className='group inline-flex items-center gap-2.5'>
              <span className='flex size-9 items-center justify-center rounded-xl border border-primary/15 bg-white/75 p-1.5 shadow-sm backdrop-blur dark:bg-white/10'>
                <img
                  src={displayLogo}
                  alt={displayName}
                  className='size-full rounded-lg object-contain'
                  loading='lazy'
                />
              </span>
              <span className='flex flex-col leading-none'>
                <span className='text-[15px] font-bold tracking-tight text-foreground'>
                  {displayName}
                </span>
                <span className='mt-1 text-[10px] font-medium tracking-[0.18em] text-muted-foreground/70 uppercase'>
                  Xingji AI Cloud
                </span>
              </span>
            </Link>
            <p className='text-muted-foreground/78 mt-4 max-w-[280px] text-[13px] leading-6'>
              一个入口，对话与调用全球前沿模型。价格透明、按量计费，让每一次推理都更简单。
            </p>
            <div className='mt-4 inline-flex items-center gap-2 rounded-full border border-emerald-500/20 bg-emerald-500/10 px-2.5 py-1 text-[11px] font-medium text-emerald-700 dark:text-emerald-300'>
              <span className='relative flex size-1.5'>
                <span className='absolute inline-flex size-full animate-ping rounded-full bg-emerald-500 opacity-60' />
                <span className='relative inline-flex size-1.5 rounded-full bg-emerald-500' />
              </span>
              多模型路由服务在线
            </div>
          </div>

          {/* 链接列 */}
          <nav
            aria-label='页脚导航'
            className='grid grid-cols-2 gap-x-5 gap-y-8 sm:grid-cols-4 sm:gap-x-8'
          >
            {displayColumns.map((column) => (
              <div key={column.title} className='min-w-0'>
                <p className='text-foreground/80 mb-3 text-[12px] font-semibold tracking-[0.08em]'>
                  {t(column.title)}
                </p>
                <ul className='space-y-2.5'>
                  {column.links.map((link) => (
                    <li key={`${link.text}:${link.href}`}>
                      <FooterLinkItem link={link} />
                    </li>
                  ))}
                </ul>
              </div>
            ))}
          </nav>
        </div>

        <div className='border-border/50 mt-10 flex flex-col gap-2.5 border-t pt-5 text-[11px] leading-relaxed text-muted-foreground/65 sm:flex-row sm:items-center sm:justify-between'>
          <div className='flex flex-wrap items-center gap-x-2 gap-y-1'>
            <span>
              &copy; {currentYear} {displayName}.{' '}
              {props.copyright ?? '保留所有权利。'}
            </span>
            <Fragment>
              <span aria-hidden='true' className='text-muted-foreground/30'>·</span>
              <Link to='/terms' className='hover:text-foreground transition-colors'>
                服务条款
              </Link>
              <span aria-hidden='true' className='text-muted-foreground/30'>·</span>
              <Link to='/privacy' className='hover:text-foreground transition-colors'>
                隐私政策
              </Link>
              <span aria-hidden='true' className='text-muted-foreground/30'>·</span>
              <Link to='/aup' className='hover:text-foreground transition-colors'>
                使用政策
              </Link>
            </Fragment>
          </div>
          <span className='text-muted-foreground/55'>
            基于开源项目构建 · 遵循 AGPL-3.0 · 需要源代码可联系客服索取
          </span>
        </div>
      </div>
    </footer>
  )
}
