import { Sparkles } from 'lucide-react'

import { PublicLayout } from '@/components/layout/components/public-layout'

type AuthLayoutProps = {
  children: React.ReactNode
}

export function AuthLayout({ children }: AuthLayoutProps) {
  return (
    <PublicLayout showMainContainer={false} showFooter={false}>
      <div className='flex min-h-[calc(100svh-4rem)] items-center justify-center bg-[#f7f8fb] px-4 py-8 dark:bg-[#0b0f19]'>
        <div className='w-full max-w-[440px]'>
          <div className='mb-5 flex flex-col items-center gap-2 text-center'>
            <span className='flex size-11 items-center justify-center rounded-2xl bg-primary text-primary-foreground shadow-sm'>
              <Sparkles className='size-5' />
            </span>
            <span>
              <span className='block text-lg font-semibold tracking-tight'>Astra</span>
              <span className='mt-0.5 block text-xs text-muted-foreground'>一个账号，对话与 API 都用它</span>
            </span>
          </div>
          <div className='rounded-3xl border border-[#e8ecf4] bg-white px-5 py-6 shadow-[0_1px_2px_rgba(15,23,42,0.04),0_12px_32px_-24px_rgba(15,23,42,0.18)] sm:px-7 sm:py-7 dark:border-white/10 dark:bg-[#111827]'>
            {children}
          </div>
        </div>
      </div>
    </PublicLayout>
  )
}
