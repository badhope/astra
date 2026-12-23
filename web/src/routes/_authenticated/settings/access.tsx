import { createFileRoute } from '@tanstack/react-router'

import { SettingsAccess } from '@/features/xj-settings'

export const Route = createFileRoute('/_authenticated/settings/access')({
  component: SettingsAccess,
})
