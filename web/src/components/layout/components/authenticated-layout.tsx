/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useRouterState } from '@tanstack/react-router'

import { AnimatedOutlet } from '@/components/page-transition'
import { useAuthStore } from '@/stores/auth-store'

import { WorkspaceShell } from '../workspace-shell'

type AuthenticatedLayoutProps = {
  children?: React.ReactNode
}

export function AuthenticatedLayout(props: AuthenticatedLayoutProps) {
  const signedIn = useAuthStore((s) => !!s.auth.user)
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  if (!signedIn) return null

  // ZCode 参照：packages/ui/src/SettingsPage.tsx —— 设置是独立全屏层，不叠在 WorkspaceShell 的项目侧栏里。
  if (pathname === '/settings' || pathname.startsWith('/settings/')) {
    return (
      <div className='bg-sidebar text-foreground h-dvh w-full overflow-hidden'>
        {props.children ?? <AnimatedOutlet />}
      </div>
    )
  }

  return (
    <WorkspaceShell className='astra-v-authenticated-shell'>
      {props.children ?? <AnimatedOutlet />}
    </WorkspaceShell>
  )
}
