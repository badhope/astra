import { createFileRoute } from '@tanstack/react-router'

import { SettingsUsage } from '@/features/astra-settings'

export const Route = createFileRoute('/_authenticated/settings/usage')({
  component: SettingsUsage,
})
