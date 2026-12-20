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
import { useNavigate, useRouter } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

import { PublicLayout } from '@/components/layout/components/public-layout'
import { Button } from '@/components/ui/button'

const STATIC_BRIDGE_PATHS = new Set(['/models'])

export function NotFoundError() {
  // 这些页面由 nginx 直接返回 HTML，客户端路由跳转命中 404 时做一次硬跳转
  if (
    typeof window !== 'undefined' &&
    STATIC_BRIDGE_PATHS.has(window.location.pathname.replace(/\/$/, ''))
  ) {
    window.location.replace(
      window.location.pathname + window.location.search + window.location.hash
    )
  }
  const { t } = useTranslation()
  const navigate = useNavigate()
  const { history } = useRouter()
  return (
    <PublicLayout>
      <div className='mx-auto flex min-h-[70vh] w-full max-w-[680px] flex-col justify-center px-6 py-16'>
        <h1 className='text-[clamp(64px,14vw,100px)] leading-none font-extrabold tracking-tighter text-[var(--cos-ink)]'>
          4<span className='cosmic-gradient-text'>0</span>4
        </h1>
        <span className='mt-4 text-lg font-semibold'>{t('Oops! Page Not Found!')}</span>
        <p className='text-muted-foreground text-center'>
          {t("It seems like the page you're looking for")} <br />
          {t('does not exist or might have been removed.')}
        </p>
        <div className='text-muted-foreground mt-3 flex flex-wrap gap-x-5 gap-y-2 text-sm'>
          <a className='hover:text-foreground underline-offset-4 hover:underline' href='/models'>
            模型广场
          </a>
          <a className='hover:text-foreground underline-offset-4 hover:underline' href='/docs'>
            API 文档
          </a>
          <a className='hover:text-foreground underline-offset-4 hover:underline' href='/guide'>
            新手指南
          </a>
          <a className='hover:text-foreground underline-offset-4 hover:underline' href='/help'>
            帮助中心
          </a>
        </div>
        <div className='mt-7 flex gap-3'>
          <Button variant='outline' className='rounded-full' onClick={() => history.go(-1)}>
            {t('Go Back')}
          </Button>
          <Button className='cosmic-glow-btn rounded-full' onClick={() => navigate({ to: '/' })}>
            {t('Back to Home')}
          </Button>
        </div>
      </div>
    </PublicLayout>
  )
}
