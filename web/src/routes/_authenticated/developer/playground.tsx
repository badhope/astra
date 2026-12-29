import { createFileRoute } from '@tanstack/react-router'

import { DeveloperPlayground } from '@/features/astra-developer/playground'

export const Route = createFileRoute('/_authenticated/developer/playground')({
  component: DeveloperPlayground,
})
