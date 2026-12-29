import { useMemo } from 'react'

import { WorkspaceShell } from '../workspace-shell'
import type { TopNavLink } from '../types'
import type { PublicHeaderProps } from './public-header'

type PublicLayoutProps = {
  children: React.ReactNode
  showMainContainer?: boolean
  navContent?: React.ReactNode
  headerProps?: Omit<PublicHeaderProps, 'navContent'>
  navLinks?: TopNavLink[]
  showThemeSwitch?: boolean
  showAuthButtons?: boolean
  showNotifications?: boolean
  logo?: React.ReactNode
  siteName?: string
  showFooter?: boolean
}

const AUTH_PATHS = ['/sign-in', '/sign-up', '/forgot-password', '/reset', '/oauth', '/otp', '/user/reset', '/setup']

export function PublicLayout(props: PublicLayoutProps) {
  const pathname = useMemo(
    () => (typeof window === 'undefined' ? '/' : window.location.pathname),
    []
  )
  const isAuth = AUTH_PATHS.some(
    (p) => pathname === p || pathname.startsWith(`${p}/`)
  )
  if (isAuth) {
    return <div className='astra-v-auth-shell'>{props.children}</div>
  }
  return <WorkspaceShell>{props.children}</WorkspaceShell>
}
