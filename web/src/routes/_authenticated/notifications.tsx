import { createFileRoute } from '@tanstack/react-router'

import { NotificationsPage } from '@/features/xj-notifications'

export const Route = createFileRoute('/_authenticated/notifications')({
  component: NotificationsPage,
})