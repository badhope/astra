import { useMemo } from 'react'

import { useAuthStore } from '@/stores/auth-store'

export type TopNavLink = {
  title: string
  href: string
  disabled?: boolean
  requiresAuth?: boolean
  external?: boolean
}

/**
 * Astra统一顶部导航：对话 / 模型广场 / 开发者 / 钱包。
 * 不再读取 old new-api 的 HeaderNavModules，保证公共页与登录后壳层一致。
 */
export function useTopNavLinks(): TopNavLink[] {
  const { auth } = useAuthStore()
  const isAuthed = !!auth?.user

  return useMemo<TopNavLink[]>(() => {
    const links: TopNavLink[] = [
      { title: '对话', href: '/' },
      { title: '模型广场', href: '/models' },
    ]
    if (isAuthed) {
      links.push({ title: '接入', href: '/developer' })
      links.push({ title: '钱包', href: '/wallet' })
    } else {
      links.push({ title: '接入', href: '/developer', requiresAuth: true })
      links.push({ title: '钱包', href: '/wallet', requiresAuth: true })
    }
    return links
  }, [isAuthed])
}
