// Xingji customization: /privacy 原生内容页（布局、主题、导航走应用自身，不再由 nginx 直出静态 HTML）
import { createFileRoute } from '@tanstack/react-router'

import { PrivacyPage } from '@/features/site-pages/pages'

export const Route = createFileRoute('/privacy/')({
  component: PrivacyPage,
})
