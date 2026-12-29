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
import i18next from 'i18next'
import { useState, useCallback } from 'react'
import { toast } from 'sonner'

import { getSelf } from '@/lib/api'
import { formatQuota } from '@/lib/format'

import { redeemTopupCode } from '../api'

// ============================================================================
// Redemption Hook
// ============================================================================

export function useRedemption() {
  const [redeeming, setRedeeming] = useState(false)

  const redeemCode = useCallback(async (code: string): Promise<boolean> => {
    if (!code || code.trim() === '') {
      toast.error(i18next.t('Please enter a redemption code'))
      return false
    }

    // 卡密统一成大写、去空白；整张卡文本粘进来时自动抠出 ASTRA 开头的那段
    const normalized = (() => {
      const s = code.toUpperCase().replaceAll(/\s+/g, '')
      const hit = s.match(/ASTRA[A-Z0-9]{30}/)
      return hit ? hit[0] : s
    })()

    const allowedLengths = [35, 29, 26, 25]
    if (!normalized.startsWith('ASTRA') || !allowedLengths.includes(normalized.length)) {
      toast.error('兑换码格式不对', {
        description:
          `卡密是 ASTRA 开头、共 35 位（旧卡可能 25/26/29 位）。你现在这串是 ${normalized.length} 位，多半是漏字符或把 S 看成 5、O 看成 0 了，对着卡密原文再核一遍。`,
      })
      return false
    }

    try {
      setRedeeming(true)
      const response = await redeemTopupCode({ key: normalized })

      if (response.success && response.data) {
        const quotaAdded = response.data
        toast.success(
          i18next.t('Redemption successful! Added: {{quota}}', {
            quota: formatQuota(quotaAdded),
          })
        )
        await getSelf()
        return true
      }

      toast.error(i18next.t('Redemption failed'), {
        description:
          '格式没问题但服务端没通过：可能已被使用、已停用，或卡密抄错了。请核对卡密原文，仍不行把卡密截图发给客服后台核销。',
      })
      return false
    } catch {
      toast.error(i18next.t('Redemption failed'), {
        description:
          '网络或服务瞬时异常，重试一次；连续失败把卡密原文发给客服。',
      })
      return false
    } finally {
      setRedeeming(false)
    }
  }, [])

  return {
    redeeming,
    redeemCode,
  }
}
