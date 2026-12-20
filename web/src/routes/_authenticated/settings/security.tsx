import { createFileRoute } from '@tanstack/react-router'

import { SettingsSecurity } from '@/features/xj-settings'

export const Route = createFileRoute('/_authenticated/settings/security')({
  component: SettingsSecurity,
})
