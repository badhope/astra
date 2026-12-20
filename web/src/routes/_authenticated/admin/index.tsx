// Xingji customization: unified operations console.
import { createFileRoute, redirect } from '@tanstack/react-router'

import { AdminConsole } from '@/features/admin-console'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

export const Route = createFileRoute('/_authenticated/admin/')({
  beforeLoad: () => {
    const { auth } = useAuthStore.getState()
    if (!auth.user || Number(auth.user.role) < ROLE.ADMIN) {
      throw redirect({ to: '/403' })
    }
  },
  component: AdminConsole,
})
