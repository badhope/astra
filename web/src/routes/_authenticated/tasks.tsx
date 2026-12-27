import { createFileRoute } from '@tanstack/react-router'

import { AgentTasksPage } from '@/features/agent-tasks'

export const Route = createFileRoute('/_authenticated/tasks')({
  component: AgentTasksPage,
})
