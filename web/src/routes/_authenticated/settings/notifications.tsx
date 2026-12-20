import { createFileRoute } from '@tanstack/react-router'

import { SettingsNotifications } from '@/features/xj-settings'

export const Route = createFileRoute('/_authenticated/settings/notifications')({
  component: SettingsNotifications,
})
