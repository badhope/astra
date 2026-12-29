import { createFileRoute } from '@tanstack/react-router'

import { SettingsTwoFactor } from '@/features/xj-settings'

export const Route = createFileRoute('/_authenticated/settings/two-factor')({
  component: SettingsTwoFactor,
})
