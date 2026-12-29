import { createFileRoute, lazyRouteComponent } from '@tanstack/react-router'

export const Route = createFileRoute('/_authenticated/developer/keys')({
  component: lazyRouteComponent(() => import('@/features/astra-keys'), 'AstraApiKeysPage'),
})
