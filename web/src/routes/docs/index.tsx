// Xingji customization: /docs 原生内容页（布局、主题、导航走应用自身，不再由 nginx 直出静态 HTML）
import { createFileRoute } from '@tanstack/react-router'

import { DocsPage } from '@/features/site-pages/pages'

export const Route = createFileRoute('/docs/')({
  component: DocsPage,
})
