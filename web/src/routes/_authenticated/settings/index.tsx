import { createFileRoute } from '@tanstack/react-router'

import { SettingsIndex } from '@/features/xj-settings'

export const Route = createFileRoute('/_authenticated/settings/')({
  component: SettingsIndex,
})
