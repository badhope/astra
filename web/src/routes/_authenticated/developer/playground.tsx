import { createFileRoute } from '@tanstack/react-router'

import { DeveloperPlayground } from '@/features/xj-developer/playground'

export const Route = createFileRoute('/_authenticated/developer/playground')({
  component: DeveloperPlayground,
})
