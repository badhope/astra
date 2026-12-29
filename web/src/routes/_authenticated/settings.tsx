import { createFileRoute } from '@tanstack/react-router'

import { SettingsLayout } from '@/features/astra-settings'

export const Route = createFileRoute('/_authenticated/settings')({
  component: SettingsLayout,
})
