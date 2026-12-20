// Xingji customization: /tools 原生工具台（文件解析 + 网页抓取 + 对话，走 /api/tools/*）
import { createFileRoute } from '@tanstack/react-router'

import { ToolsPage } from '@/features/site-pages/tools/tools-page'

export const Route = createFileRoute('/tools/')({
  component: ToolsPage,
})
