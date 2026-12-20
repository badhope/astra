import { createFileRoute } from '@tanstack/react-router'

import { StatusPage } from '@/features/site-pages/status-page'

export const Route = createFileRoute('/status/')({
  component: StatusPage,
})
