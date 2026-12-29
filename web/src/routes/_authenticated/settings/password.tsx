import { createFileRoute } from '@tanstack/react-router'

import { SettingsPassword } from '@/features/xj-settings'

export const Route = createFileRoute('/_authenticated/settings/password')({
  component: SettingsPassword,
})
