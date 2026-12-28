import { Link } from '@tanstack/react-router'
import type { ReactNode } from 'react'

/**
 * 站内客户端路由链接：把 `/?view=chat` 这类 href 拆成 TanStack Router 的
 * pathname + search，避免原生 <a> 触发整页刷新导致正在进行的对话/任务状态丢失。
 */
export function RouterLink({
  href,
  className,
  onClick,
  children,
  'aria-label': ariaLabel,
}: {
  href: string
  className?: string
  onClick?: () => void
  children?: ReactNode
  'aria-label'?: string
}) {
  const [pathname, query = ''] = href.split('?')
  const search = query ? Object.fromEntries(new URLSearchParams(query)) : undefined
  return (
    <Link
      to={pathname}
      search={(search ?? {}) as never}
      className={className}
      onClick={onClick}
      aria-label={ariaLabel}
    >
      {children}
    </Link>
  )
}