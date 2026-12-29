import { createFileRoute } from '@tanstack/react-router'

import { SettingsPrivacy } from '@/features/xj-settings'

export const Route = createFileRoute('/_authenticated/settings/privacy')({
  component: SettingsPrivacy,
})
