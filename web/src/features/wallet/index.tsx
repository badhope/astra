// Astra customization: native card-code wallet.
// This deployment has no direct online payment. Top-ups are sold as prepaid
// card codes through a third-party card platform (kufaka). Wallet is the single
// place to see balance, buy a card code, redeem a card code and open usage logs.
import { openExternalUrl } from '@/lib/open-external-url'
import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ExternalLink,
  LifeBuoy,
  MessagesSquare,
  Receipt,
  ShieldCheck,
  Ticket,
  WalletCards,
} from 'lucide-react'
import { toast } from 'sonner'

import { SectionPageLayout } from '@/components/layout/components/section-page-layout'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { IconBadge } from '@/components/ui/icon-badge'
import { Input } from '@/components/ui/input'
import { copyToClipboard } from '@/lib/copy-to-clipboard'
import { api, getSelf } from '@/lib/api'
import { formatQuota } from '@/lib/format'

import { OnlineTopupCard } from './components/online-topup-card'
import { WalletStatsCard } from './components/wallet-stats-card'
import { useRedemption } from './hooks'
import { extractRedemptionKey } from './lib/redemption'
import type { UserWalletData } from './types'

type PayChannel = {
  id: string
  name: string
  url: string
  order_url?: string
  note?: string
}

// 支付通道走 /brand/pay-channels.json，新增通道改配置即可，不用重新构建前端
const DEFAULT_CHANNELS: PayChannel[] = [
  {
    id: 'kufaka',
    name: '酷发卡（支付宝）',
    url: 'https://kufaka.com/shop/DYSA3WWE',
    order_url: 'https://kufaka.com/order',
    note: '自动发码，实付 = 标价 + 平台手续费约 5%',
  },
]

const QUOTA_PER_CNY = 68493
const QQ_GROUP = '1140276466'
const TIER_PRICES: Array<{ id: string; price: number; tag: string }> = [
  { id: 't1', price: 1, tag: '试水' },
  { id: 't2', price: 2, tag: '入门' },
  { id: 't5', price: 5, tag: '轻量' },
  { id: 't10', price: 10, tag: '最划算' },
  { id: 't20', price: 20, tag: '常用' },
  { id: 't50', price: 50, tag: '跑量' },
  { id: 't100', price: 100, tag: '进阶' },
  { id: 't200', price: 200, tag: '重度' },
  { id: 't500', price: 500, tag: '长期' },
]
const TIERS = TIER_PRICES.map((tier) => {
  const wan = (tier.price * QUOTA_PER_CNY) / 10000
  return {
    ...tier,
    quota:
      `${wan >= 100 ? Math.round(wan).toLocaleString() : wan.toFixed(1)  } 万`,
  }
})

export function Wallet() {
  const { t } = useTranslation()
  const [user, setUser] = useState<UserWalletData | null>(null)
  const [userLoading, setUserLoading] = useState(true)
  const [redemptionCode, setRedemptionCode] = useState('')
  const [channels, setChannels] = useState<PayChannel[]>(DEFAULT_CHANNELS)
  const [topupInfo, setTopupInfo] = useState<any>(null)
  const { redeeming, redeemCode } = useRedemption()

  const fetchUser = useCallback(async () => {
    try {
      setUserLoading(true)
      const response = await getSelf()
      if (response.success && response.data) {
        setUser(response.data as UserWalletData)
      }
    } catch (error) {
      // eslint-disable-next-line no-console
      console.error('Failed to fetch user data:', error)
    } finally {
      setUserLoading(false)
    }
  }, [])

  useEffect(() => {
    fetchUser()
  }, [fetchUser])

  useEffect(() => {
    let alive = true
    api
      .get('/api/user/topup/info')
      .then((res) => {
        const body = res?.data ?? res
        const data = body?.data ?? body
        if (alive && data && typeof data === 'object') setTopupInfo(data)
      })
      .catch(() => {})
    return () => {
      alive = false
    }
  }, [])

  const onlineMethods = Array.isArray(topupInfo?.pay_methods) ? topupInfo.pay_methods : []
  const showOnline = Boolean(
    topupInfo?.enable_online_topup &&
      topupInfo?.payment_compliance_confirmed !== false &&
      onlineMethods.length > 0
  )

  useEffect(() => {
    let alive = true
    fetch(`/brand/pay-channels.json?v=${  Date.now()}`)
      .then((r) => r.json())
      .then((d) => {
        if (alive && Array.isArray(d?.channels) && d.channels.length > 0) {
          setChannels(d.channels)
        }
      })
      .catch(() => {})
    return () => {
      alive = false
    }
  }, [])

  const primary = channels[0] ?? DEFAULT_CHANNELS[0]
  let recoveryUrl = ''
  try {
    recoveryUrl = primary.order_url || `${new URL(primary.url).origin  }/order`
  } catch {
    recoveryUrl = primary.order_url || ''
  }

  const open = (url: string) => {
    openExternalUrl(url)
  }

  const handleRedeem = async () => {
    if (!redemptionCode) return
    const success = await redeemCode(redemptionCode)
    if (success) {
      setRedemptionCode('')
      await fetchUser()
    }
  }

  const handleCopyQQ = async () => {
    const ok = await copyToClipboard(QQ_GROUP)
    if (ok) {
      toast.success(`QQ 群号已复制：${QQ_GROUP}`)
    } else {
      toast.error(`复制失败，请手动记下群号：${QQ_GROUP}`)
    }
  }

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>{t('Wallet')}</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='x6-page x6-wallet'>
          <WalletStatsCard user={user} loading={userLoading} />

          {showOnline ? <OnlineTopupCard info={topupInfo} /> : null}

          <div className='grid gap-4 lg:grid-cols-[minmax(0,1.15fr)_minmax(0,0.85fr)] lg:items-start'>
            {/* 购买卡密：第三方发卡平台，站内不直接收款 */}
            <Card id='buy-card' className='scroll-mt-4 gap-0 overflow-hidden py-0'>
              <CardHeader className='border-b p-4 !pb-4 sm:p-5 sm:!pb-5'>
                <div className='flex items-center gap-2.5'>
                  <IconBadge tone='success' size='xs'>
                    <Ticket />
                  </IconBadge>
                  <div>
                    <CardTitle className='text-base'>购买卡密</CardTitle>
                    <p className='text-muted-foreground mt-1 text-xs leading-relaxed'>
                      站内不接直接支付，购买走第三方发卡平台（{primary.name}），付款后自动发码，回来兑换即可。
                    </p>
                  </div>
                </div>
              </CardHeader>
              <CardContent className='space-y-4 p-4 sm:p-5'>
                <div className='grid grid-cols-3 gap-2'>
                  {TIERS.map((tier) => (
                    <button
                      key={tier.id}
                      type='button'
                      onClick={() => open(primary.url)}
                      className='group hover:border-primary/60 hover:bg-primary/5 rounded-lg border p-2.5 text-left transition-colors'
                      title='去第三方平台购买'
                    >
                      <div className='flex items-center justify-between gap-1'>
                        <span className='text-base font-semibold'>
                          ¥{tier.price}
                        </span>
                        <span className='text-muted-foreground text-[10px]'>
                          {tier.tag}
                        </span>
                      </div>
                      <div className='text-muted-foreground mt-1 text-[11px]'>
                        {t('About {{quota}} quota', { quota: tier.quota })}
                      </div>
                    </button>
                  ))}
                </div>

                <div className='flex flex-wrap gap-2'>
                  <Button size='sm' onClick={() => open(primary.url)}>
                    {t('Buy card code')}
                    <ExternalLink className='size-3.5' />
                  </Button>
                  {recoveryUrl ? (
                    <Button
                      size='sm'
                      variant='outline'
                      onClick={() => open(recoveryUrl)}
                    >
                      <LifeBuoy className='size-3.5' />
                      {t('Recover my code')}
                    </Button>
                  ) : null}
                </div>

                <p className='text-muted-foreground text-xs leading-relaxed'>
                  实付 = 标价 + 平台手续费（约 5%），手续费由发卡平台收取，本站不加价。付款后关掉页面卡密也不会丢，用下单手机号去发卡平台「找回卡密」。
                </p>
                <div className='text-muted-foreground flex items-start gap-2 text-xs leading-relaxed'>
                  <ShieldCheck className='text-primary mt-0.5 size-4 shrink-0' />
                  <span>
                    本站不保存你的支付账户信息；卡密一次性有效，兑换后余额永不过期、按实际用量扣费，没有月费、没有最低消费。
                  </span>
                </div>
              </CardContent>
            </Card>

            {/* 兑换卡密 */}
            <Card id='redeem-card' className='scroll-mt-4 gap-0 overflow-hidden py-0'>
              <CardHeader className='border-b p-4 !pb-4 sm:p-5 sm:!pb-5'>
                <div className='flex items-center gap-2.5'>
                  <IconBadge tone='warning' size='xs'>
                    <WalletCards />
                  </IconBadge>
                  <div>
                    <CardTitle className='text-base'>兑换卡密</CardTitle>
                    <p className='text-muted-foreground mt-1 text-xs leading-relaxed'>
                      把买到的卡密粘进来，额度即时到账。整张卡文本也可以直接粘，系统会自动提取 XJ 开头的卡密。
                    </p>
                  </div>
                </div>
              </CardHeader>
              <CardContent className='space-y-3 p-4 sm:p-5'>
                <div className='grid grid-cols-[minmax(0,1fr)_auto] gap-2'>
                  <Input
                    id='redemption-code'
                    value={redemptionCode}
                    onChange={(e) => {
                      const raw = e.target.value
                      if (/\s/.test(raw) || raw.length > 32) {
                        setRedemptionCode(extractRedemptionKey(raw))
                      } else {
                        setRedemptionCode(raw)
                      }
                    }}
                    placeholder={t('Enter your redemption code')}
                    className='h-10 min-w-0 font-mono text-xs sm:text-sm'
                  />
                  <Button
                    onClick={handleRedeem}
                    disabled={redeeming}
                    className='h-10 px-4'
                  >
                    {redeeming ? '兑换中…' : t('Redeem')}
                  </Button>
                </div>
                <p className='text-muted-foreground text-xs leading-relaxed'>
                  当前额度：{formatQuota(user?.quota ?? 0)}。兑换成功后会立即刷新余额；如提示无效或已被使用，请核对卡密原文，或去发卡平台订单页查询。
                </p>
              </CardContent>
            </Card>
          </div>

          {/* QQ 售后群：充值、卡密、发票、退款与线路报错都在群里处理 */}
          <div className='flex flex-col gap-3 rounded-lg border p-3.5 sm:flex-row sm:items-center sm:justify-between'>
            <div className='flex items-start gap-2.5'>
              <IconBadge tone='info' size='xs'>
                <MessagesSquare />
              </IconBadge>
              <div className='min-w-0'>
                <div className='text-sm font-medium'>
                  QQ 售后群{' '}
                  <span className='font-mono text-[15px] tracking-wide'>
                    {QQ_GROUP}
                  </span>
                  <span className='text-muted-foreground ml-1.5 text-xs font-normal'>
                    三群
                  </span>
                </div>
                <div className='text-muted-foreground mt-0.5 text-xs leading-relaxed'>
                  充值没到账、卡密兑换失败、发票、退款、线路报错，直接进群找管理。
                </div>
              </div>
            </div>
            <Button
              size='sm'
              variant='outline'
              className='shrink-0'
              onClick={handleCopyQQ}
            >
              复制群号
            </Button>
          </div>

          {/* 钱包常用入口 */}
          <div className='grid gap-3 sm:grid-cols-3'>
            <a
              href='/developer/usage'
              className='hover:border-primary/50 hover:bg-primary/5 flex items-start gap-2.5 rounded-lg border p-3.5 transition-colors'
            >
              <IconBadge tone='info' size='xs'>
                <Receipt />
              </IconBadge>
              <span>
                <span className='block text-sm font-medium'>用量记录</span>
                <span className='text-muted-foreground mt-0.5 block text-xs'>
                  查看每次调用的模型、token 与花费
                </span>
              </span>
            </a>
            <a
              href='/help'
              className='hover:border-primary/50 hover:bg-primary/5 flex items-start gap-2.5 rounded-lg border p-3.5 transition-colors'
            >
              <IconBadge tone='chart-3' size='xs'>
                <LifeBuoy />
              </IconBadge>
              <span>
                <span className='block text-sm font-medium'>帮助中心</span>
                <span className='text-muted-foreground mt-0.5 block text-xs'>
                  卡密丢失、退款、发票、客服与常见报错
                </span>
              </span>
            </a>
            <a
              href={recoveryUrl || primary.url}
              target='_blank'
              rel='noopener noreferrer'
              className='hover:border-primary/50 hover:bg-primary/5 flex items-start gap-2.5 rounded-lg border p-3.5 transition-colors'
            >
              <IconBadge tone='chart-4' size='xs'>
                <ExternalLink />
              </IconBadge>
              <span>
                <span className='block text-sm font-medium'>发卡平台订单查询</span>
                <span className='text-muted-foreground mt-0.5 block text-xs'>
                  用下单手机号找回卡密或查看订单
                </span>
              </span>
            </a>
          </div>
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}