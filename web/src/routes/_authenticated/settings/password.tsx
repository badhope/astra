import { createFileRoute } from '@tanstack/react-router'

import { SettingsPassword } from '@/features/astra-settings'

export const Route = createFileRoute('/_authenticated/settings/password')({
  component: SettingsPassword,
})
