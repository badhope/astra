import { createFileRoute } from '@tanstack/react-router'

import { SharedConversation } from '@/features/astra-share'

function ShareRoute() {
  const { slug } = Route.useParams()
  return <SharedConversation slug={slug} />
}

export const Route = createFileRoute('/share/$slug/')({
  component: ShareRoute,
})
