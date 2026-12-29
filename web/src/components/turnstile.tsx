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
import { Turnstile as CloudflareTurnstile } from '@marsidev/react-turnstile'

interface TurnstileProps {
  siteKey: string
  onVerify: (token: string) => void
  onExpire?: () => void
  className?: string
}

/**
 * Thin wrapper around @marsidev/react-turnstile for explicit script loading,
 * widget lifecycle, expired-token handling and error retries.
 */
export function Turnstile({
  siteKey,
  onVerify,
  onExpire,
  className,
}: TurnstileProps) {
  return (
    <CloudflareTurnstile
      siteKey={siteKey}
      className={className}
      onSuccess={onVerify}
      onExpire={() => onExpire?.()}
      onError={() => onExpire?.()}
      options={{ refreshExpired: 'auto', retry: 'auto' }}
    />
  )
}
