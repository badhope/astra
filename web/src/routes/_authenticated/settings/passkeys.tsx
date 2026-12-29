import { createFileRoute } from '@tanstack/react-router'

import { SettingsPasskeys } from '@/features/astra-settings'

export const Route = createFileRoute('/_authenticated/settings/passkeys')({
  component: SettingsPasskeys,
})
