import { createFileRoute } from '@tanstack/react-router'

import { SettingsNotifications } from '@/features/astra-settings'

export const Route = createFileRoute('/_authenticated/settings/notifications')({
  component: SettingsNotifications,
})
