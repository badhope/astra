// Xingji customization: /apps 外部应用接入（WorkBuddy / ZCode / Codex / CC Switch / Claude Code）
import { createFileRoute } from '@tanstack/react-router'

import { AppsPage } from '@/features/site-pages/apps-page'

export const Route = createFileRoute('/apps/')({
  component: AppsPage,
})