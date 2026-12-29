import { createFileRoute } from '@tanstack/react-router'

import { SimpleUsageLogs } from '@/features/astra-usage'

export const Route = createFileRoute('/_authenticated/developer/usage')({
  component: SimpleUsageLogs,
})
