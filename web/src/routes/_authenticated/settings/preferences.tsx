import { createFileRoute } from '@tanstack/react-router'

import { SettingsPreferences } from '@/features/astra-settings'

export const Route = createFileRoute('/_authenticated/settings/preferences')({
  component: SettingsPreferences,
})
