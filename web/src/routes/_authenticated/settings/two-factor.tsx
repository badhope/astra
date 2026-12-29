import { createFileRoute } from '@tanstack/react-router'

import { SettingsTwoFactor } from '@/features/astra-settings'

export const Route = createFileRoute('/_authenticated/settings/two-factor')({
  component: SettingsTwoFactor,
})
