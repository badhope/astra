import { createFileRoute } from '@tanstack/react-router'

import { SettingsPrivacy } from '@/features/astra-settings'

export const Route = createFileRoute('/_authenticated/settings/privacy')({
  component: SettingsPrivacy,
})
