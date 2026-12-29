/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { lazy, Suspense } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import z from 'zod'

import { AstraHomePage } from '@/features/astra-home'
import { useAuthStore } from '@/stores/auth-store'

const AstraChatPage = lazy(() =>
  import('@/features/astra-chat').then((m) => ({ default: m.AstraChatPage }))
)

const rootSearchSchema = z.object({
  // 前置入口：不带 view 时是入口页，?view=chat 进入对话
  view: z.enum(['chat']).optional().catch(undefined),
  // 链接 /?view=chat&new=1 中的 1 会被查询串解析成 number，这里兼容字符串和数字
  new: z.preprocess((v) => (typeof v === 'number' ? String(v) : v), z.string().optional()).catch(undefined),
  model: z.string().optional(),
  q: z.string().max(2000).optional().catch(undefined),
  task: z.coerce.number().int().positive().optional().catch(undefined),
})

function RootEntry() {
  const { view } = Route.useSearch()
  const user = useAuthStore((s) => s.auth.user)
  // 登录后像 Codex / 豆包一样直接进入对话工作台；游客仍可看到概览入口。
  if (view !== 'chat' && !user) return <AstraHomePage />
  return (
    <Suspense
      fallback={
        <div className='flex h-dvh items-center justify-center text-sm text-muted-foreground'>
          正在进入对话…
        </div>
      }
    >
      <AstraChatPage />
    </Suspense>
  )
}

export const Route = createFileRoute('/')({
  validateSearch: rootSearchSchema,
  component: RootEntry,
})
