import { createFileRoute } from '@tanstack/react-router'

import { SettingsSessions } from '@/features/astra-settings'

export const Route = createFileRoute('/_authenticated/settings/sessions')({
  component: SettingsSessions,
})
