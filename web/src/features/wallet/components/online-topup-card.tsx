// Astra: 在线充值卡片。只有后台配置好支付通道（/api/user/topup/info 返回 enable_online_topup）才显示，未配置时保留卡密充值。
import { Check, CreditCard, Loader2, ShieldCheck } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { IconBadge } from '@/components/ui/icon-badge'
import { Input } from '@/components/ui/input'
import { api } from '@/lib/api'
import { cn } from '@/lib/utils'

import { submitPaymentForm } from '../lib'

type PayMethod = { name: string; type: string; color?: string; min_topup?: number }
type TopupInfo = {
  enable_online_topup?: boolean
  pay_methods?: PayMethod[]
  min_topup?: number
  amount_options?: number[]
  discount?: Record<string, number>
  payment_compliance_confirmed?: boolean
}

function unwrap(res: any) {
  const body = res?.data ?? res
  return body?.data ?? body
}

function errorText(res: any, fallback: string) {
  const body = res?.data ?? res
  const raw = body?.data ?? body?.message
  if (typeof raw === 'string' && raw && raw !== 'success') return raw
  return fallback
}

export function OnlineTopupCard(props: { info: TopupInfo }) {
  const methods = Array.isArray(props.info.pay_methods) ? props.info.pay_methods : []
  const minTopup = Number(props.info.min_topup || 1)
  const presets = useMemo(() => {
    const list = Array.isArray(props.info.amount_options) ? props.info.amount_options.filter((v) => Number(v) > 0) : []
    return list.length > 0 ? list : [10, 20, 50, 100, 200, 500]
  }, [props.info.amount_options])
  const [amount, setAmount] = useState<number>(() => Number(presets[0] || 10))
  const [customOpen, setCustomOpen] = useState(false)
  const [customValue, setCustomValue] = useState('')
  const [method, setMethod] = useState<PayMethod>(methods[0] || { name: '支付宝', type: 'alipay' })
  const [payable, setPayable] = useState('')
  const [calcLoading, setCalcLoading] = useState(false)
  const [paying, setPaying] = useState(false)

  useEffect(() => {
    if (methods.length > 0 && !methods.some((m) => m.type === method.type)) {
      setMethod(methods[0])
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [methods])

  useEffect(() => {
    let alive = true
    const n = Number(amount)
    if (!Number.isFinite(n) || n < minTopup) {
      setPayable('')
      return
    }
    setCalcLoading(true)
    const timer = window.setTimeout(async () => {
      try {
        const res = await api.post('/api/user/amount', { amount: Math.floor(n) })
        const d = unwrap(res)
        if (alive && (typeof d === 'string' || typeof d === 'number')) setPayable(String(d))
      } catch {
        if (alive) setPayable('')
      } finally {
        if (alive) setCalcLoading(false)
      }
    }, 180)
    return () => {
      alive = false
      window.clearTimeout(timer)
    }
  }, [amount, minTopup])

  const applyPreset = (value: number) => {
    setAmount(value)
    setCustomOpen(false)
    setCustomValue('')
  }

  const commitCustom = () => {
    const n = Number(customValue)
    if (!Number.isFinite(n) || n <= 0) {
      toast.error('请输入正确的充值金额')
      return
    }
    if (n < minTopup) {
      toast.error(`最低充值金额为 ${minTopup} 元`)
      return
    }
    setAmount(Math.floor(n))
  }

  const handlePay = async () => {
    const n = Number(amount)
    if (!Number.isFinite(n) || n < minTopup) {
      toast.error(`最低充值金额为 ${minTopup} 元`)
      return
    }
    if (!method?.type) {
      toast.error('请选择支付方式')
      return
    }
    setPaying(true)
    try {
      const res = await api.post('/api/user/pay', {
        amount: Math.floor(n),
        payment_method: method.type,
      })
      const body = res?.data ?? res
      const url = body?.url
      const params = body?.data
      if (
        url &&
        params &&
        typeof params === 'object' &&
        submitPaymentForm(String(url), params as Record<string, unknown>)
      ) {
        toast.success('已打开支付页面，完成付款后余额会自动到账')
        return
      }
      toast.error(errorText(res, '支付下单失败，请稍后重试或联系客服'))
    } catch (e: any) {
      toast.error(e?.response?.data?.message || e?.message || '支付下单失败')
    } finally {
      setPaying(false)
    }
  }

  return (
    <Card id='online-topup' className='scroll-mt-4 gap-0 overflow-hidden py-0'>
      <CardHeader className='border-b p-4 !pb-4 sm:p-5 sm:!pb-5'>
        <div className='flex items-center gap-2.5'>
          <IconBadge tone='success' size='xs'>
            <CreditCard />
          </IconBadge>
          <div>
            <CardTitle className='text-base'>在线充值</CardTitle>
            <p className='text-muted-foreground mt-1 text-xs leading-relaxed'>
              选择金额和支付方式，付款成功后余额自动到账，无需再找客服手动确认。
            </p>
          </div>
        </div>
      </CardHeader>
      <CardContent className='space-y-4 p-4 sm:p-5'>
        <div>
          <div className='mb-2 text-xs font-medium text-muted-foreground'>充值金额（元）</div>
          <div className='grid grid-cols-3 gap-2 sm:grid-cols-6'>
            {presets.map((value) => (
              <button
                key={value}
                type='button'
                onClick={() => applyPreset(value)}
                className={cn(
                  'rounded-lg border px-2.5 py-2 text-sm font-medium transition-colors',
                  !customOpen && amount === value
                    ? 'border-primary bg-primary/10 text-primary'
                    : 'hover:border-primary/40 hover:bg-primary/5'
                )}
              >
                ¥{value}
              </button>
            ))}
            <button
              type='button'
              onClick={() => setCustomOpen(true)}
              className={cn(
                'rounded-lg border px-2.5 py-2 text-sm font-medium transition-colors',
                customOpen
                  ? 'border-primary bg-primary/10 text-primary'
                  : 'hover:border-primary/40 hover:bg-primary/5'
              )}
            >
              自定义
            </button>
          </div>
          {customOpen ? (
            <div className='mt-2 flex gap-2'>
              <Input
                type='number'
                min={minTopup}
                inputMode='decimal'
                value={customValue}
                onChange={(e) => setCustomValue(e.target.value)}
                placeholder={`最低 ${minTopup} 元`}
                className='h-9 max-w-[180px]'
              />
              <Button size='sm' variant='outline' className='h-9' onClick={commitCustom}>
                使用该金额
              </Button>
            </div>
          ) : null}
        </div>

        <div>
          <div className='mb-2 text-xs font-medium text-muted-foreground'>支付方式</div>
          <div className='flex flex-wrap gap-2'>
            {methods.map((m) => (
              <button
                key={m.type}
                type='button'
                onClick={() => setMethod(m)}
                className={cn(
                  'inline-flex items-center gap-1.5 rounded-lg border px-3.5 py-2 text-sm transition-colors',
                  method?.type === m.type
                    ? 'border-primary bg-primary/10 text-primary'
                    : 'hover:border-primary/40 hover:bg-primary/5'
                )}
              >
                <span
                  className='size-2 rounded-full'
                  style={{ backgroundColor: m.color || '#10b981' }}
                />
                {m.name}
                {method?.type === m.type ? <Check className='size-3.5' /> : null}
              </button>
            ))}
          </div>
        </div>

        <div className='flex flex-col gap-3 rounded-lg border bg-muted/30 p-3.5 sm:flex-row sm:items-center sm:justify-between'>
          <div className='min-w-0'>
            <div className='text-xs text-muted-foreground'>应付金额</div>
            <div className='mt-0.5 flex items-baseline gap-1.5'>
              <span className='text-2xl font-bold tracking-tight tabular-nums'>
                {calcLoading ? '…' : payable ? `¥${payable}` : '—'}
              </span>
              <span className='text-muted-foreground text-xs'>
                充值 ¥{amount} 额度
              </span>
            </div>
          </div>
          <Button className='h-10 shrink-0 px-6' disabled={paying || calcLoading || !payable} onClick={handlePay}>
            {paying ? <Loader2 className='mr-1.5 size-4 animate-spin' /> : null}
            去支付
          </Button>
        </div>
        <div className='text-muted-foreground flex items-start gap-2 text-xs leading-relaxed'>
          <ShieldCheck className='text-primary mt-0.5 size-4 shrink-0' />
          <span>
            支付由持牌/合规第三方支付通道处理，本站不保存银行卡或支付账户信息；付款后若余额未自动到账，请保留订单号并提交工单，我们会人工核对。
          </span>
        </div>
      </CardContent>
    </Card>
  )
}
