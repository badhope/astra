import { Sparkles } from 'lucide-react'

import { PublicLayout } from '@/components/layout/components/public-layout'

type AuthLayoutProps = {
  children: React.ReactNode
}

export function AuthLayout({ children }: AuthLayoutProps) {
  return (
    <PublicLayout showMainContainer={false} showFooter={false}>
      <div className='bg-background flex min-h-svh items-center justify-center px-4 py-8'>
        <div className='w-full max-w-[400px]'>
          <div className='mb-5 flex flex-col items-center gap-2 text-center'>
            <span className='bg-primary text-primary-foreground flex size-10 items-center justify-center rounded-lg'>
              <Sparkles className='size-5' />
            </span>
            <span>
              <span className='text-ui-lg block font-semibold tracking-tight text-foreground'>Astra</span>
              <span className='text-ui-caption text-foreground-subtle mt-0.5 block'>一个账号，对话与 API 都用它</span>
            </span>
          </div>
          <div className='border-border bg-card rounded-xl border px-5 py-6 sm:px-7 sm:py-7'>
            {children}
          </div>
        </div>
      </div>
    </PublicLayout>
  )
}
