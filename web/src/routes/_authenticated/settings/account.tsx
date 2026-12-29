import { createFileRoute } from '@tanstack/react-router'

import { SettingsAccount } from '@/features/xj-settings'

export const Route = createFileRoute('/_authenticated/settings/account')({
  component: SettingsAccount,
})
