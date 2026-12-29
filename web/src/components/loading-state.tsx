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
import { useTranslation } from 'react-i18next'

import { cn } from '@/lib/utils'

interface LoadingStateProps {
  className?: string
  message?: string
  size?: 'sm' | 'md' | 'lg'
  inline?: boolean
}

export function LoadingState(props: LoadingStateProps) {
  const { t } = useTranslation()
  const size = props.size ?? 'md'
  const dots = (
    <span className='astra-loader-dots' aria-hidden='true'>
      <i />
      <i />
      <i />
    </span>
  )

  if (props.inline) {
    return (
      <span
        role='status'
        className={cn('astra-loader', `astra-loader-${size}`, props.className)}
      >
        {dots}
        {props.message != null && (
          <span className='astra-loader-text'>{props.message}</span>
        )}
      </span>
    )
  }

  return (
    <div
      role='status'
      className={cn(
        'flex min-h-[200px] flex-col items-center justify-center gap-3',
        `astra-loader-${size}`,
        props.className
      )}
    >
      {dots}
      <p className='astra-loader-text'>
        {props.message ?? t('Loading...')}
      </p>
    </div>
  )
}
