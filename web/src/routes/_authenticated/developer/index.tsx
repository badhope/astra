import { createFileRoute } from '@tanstack/react-router'

import { DeveloperCenter } from '@/features/astra-developer'

export const Route = createFileRoute('/_authenticated/developer/')({
  component: DeveloperCenter,
})
