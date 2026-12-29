import { createFileRoute } from '@tanstack/react-router'

import { SettingsBindings } from '@/features/xj-settings'

export const Route = createFileRoute('/_authenticated/settings/bindings')({
  component: SettingsBindings,
})
