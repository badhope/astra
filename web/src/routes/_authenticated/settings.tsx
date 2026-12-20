import { createFileRoute } from '@tanstack/react-router'

import { SettingsLayout } from '@/features/xj-settings'

export const Route = createFileRoute('/_authenticated/settings')({
  component: SettingsLayout,
})
