import { BellRing, Check, Loader2, Send, Smartphone, X } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { agentJson } from '@/features/astra-chat/agent-json'

type PushConfig = {
  enabled: boolean
  public_key: string
  subscriptions: number
}

type PushListData = {
  items: Array<{ id: number; host: string; failure_count: number; last_error: string; last_success_at: number; created_at: number }>
  count: number
}

function urlBase64ToArrayBuffer(base64: string): ArrayBuffer {
  const padding = '='.repeat((4 - (base64.length % 4)) % 4)
  const normalized = (base64 + padding).replaceAll('-', '+').replaceAll('_', '/')
  const raw = window.atob(normalized)
  const bytes = new Uint8Array(raw.length)
  for (let i = 0; i < raw.length; i++) bytes[i] = raw.charCodeAt(i)
  return bytes.buffer
}

function arrayBufferToBase64Url(buf: ArrayBuffer | null): string {
  if (!buf) return ''
  const bytes = new Uint8Array(buf)
  let binary = ''
  for (let i = 0; i < bytes.length; i++) binary += String.fromCharCode(bytes[i])
  return window.btoa(binary).replaceAll('+', '-').replaceAll('/', '_').replace(/=+$/, '')
}

function pushSupported() {
  return typeof window !== 'undefined' && 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window
}

async function buildSubscribeBody(sub: PushSubscription) {
  return {
    endpoint: sub.endpoint,
    keys: {
      p256dh: arrayBufferToBase64Url(sub.getKey('p256dh')),
      auth: arrayBufferToBase64Url(sub.getKey('auth')),
    },
  }
}

export function PushToggle() {
  const supported = useMemo(() => pushSupported(), [])
  const [loading, setLoading] = useState(true)
  const [busy, setBusy] = useState<'' | 'enable' | 'disable' | 'test'>('')
  const [config, setConfig] = useState<PushConfig | null>(null)
  const [subscribed, setSubscribed] = useState(false)
  const [count, setCount] = useState(0)
  const [permission, setPermission] = useState<NotificationPermission>(supported ? Notification.permission : 'denied')

  const refreshList = useCallback(async () => {
    const r = await agentJson<PushListData>('/api/astra/agent/push/subscriptions')
    if (r.ok && r.data) setCount(Number(r.data.count || 0))
  }, [])

  const load = useCallback(async () => {
    if (!supported) {
      setLoading(false)
      return
    }
    setLoading(true)
    try {
      const r = await agentJson<PushConfig>('/api/astra/agent/push/config')
      const cfg = r.ok && r.data ? r.data : { enabled: false, public_key: '', subscriptions: 0 }
      setConfig(cfg)
      setCount(Number(cfg.subscriptions || 0))
      setPermission(Notification.permission)
      try {
        const reg = await navigator.serviceWorker.ready
        const existing = await reg.pushManager.getSubscription()
        setSubscribed(Boolean(existing))
        // 同一浏览器切换账号时自动把订阅归属迁移到当前账号，避免继续收到上一个账号的通知。
        if (existing && cfg.enabled && Notification.permission === 'granted') {
          const sync = await agentJson<{ subscriptions: number }>('/api/astra/agent/push/subscriptions', {
            method: 'POST',
            body: JSON.stringify(await buildSubscribeBody(existing)),
          })
          if (sync.ok && sync.data) setCount(Number(sync.data.subscriptions || 0))
        }
      } catch {
        setSubscribed(false)
      }
      await refreshList()
    } finally {
      setLoading(false)
    }
  }, [refreshList, supported])

  useEffect(() => {
    void load()
  }, [load])

  const enable = async () => {
    if (busy || !supported) return
    if (!config?.enabled || !config.public_key) {
      toast.error('推送服务尚未就绪，请稍后再试或联系管理员')
      return
    }
    setBusy('enable')
    try {
      let perm = Notification.permission
      if (perm === 'default') perm = await Notification.requestPermission()
      setPermission(perm)
      if (perm !== 'granted') {
        toast.error(perm === 'denied' ? '浏览器已拒绝通知权限，请在站点设置中允许通知后重试' : '需要允许通知权限才能开启浏览器推送')
        return
      }
      const reg = await navigator.serviceWorker.ready
      let sub = await reg.pushManager.getSubscription()
      if (!sub) {
        sub = await reg.pushManager.subscribe({
          userVisibleOnly: true,
          applicationServerKey: urlBase64ToArrayBuffer(config.public_key),
        })
      }
      const r = await agentJson<{ subscriptions: number }>('/api/astra/agent/push/subscriptions', {
        method: 'POST',
        body: JSON.stringify(await buildSubscribeBody(sub)),
      })
      if (!r.ok || !r.data) {
        toast.error(r.message || '保存浏览器推送失败')
        return
      }
      setSubscribed(true)
      setCount(Number(r.data.subscriptions || 0))
      toast.success('浏览器推送已开启，任务完成和审批等待会实时提醒')
    } catch (e) {
      toast.error(`开启失败：${  e instanceof Error ? e.message : '浏览器不支持或权限被拒绝'}`)
    } finally {
      setBusy('')
    }
  }

  const disable = async () => {
    if (busy) return
    setBusy('disable')
    try {
      const reg = await navigator.serviceWorker.ready
      const sub = await reg.pushManager.getSubscription()
      if (sub) {
        await agentJson('/api/astra/agent/push/subscriptions', {
          method: 'DELETE',
          body: JSON.stringify({ endpoint: sub.endpoint }),
        })
        await sub.unsubscribe()
      }
      setSubscribed(false)
      await refreshList()
      toast.success('已关闭当前浏览器的推送通知')
    } catch (e) {
      toast.error(`关闭失败：${  e instanceof Error ? e.message : '未知错误'}`)
    } finally {
      setBusy('')
    }
  }

  const sendTest = async () => {
    if (busy) return
    setBusy('test')
    try {
      const r = await agentJson<{ sent: number; failed: number }>('/api/astra/agent/push/test', {
        method: 'POST',
        body: JSON.stringify({}),
      })
      if (r.ok && r.data) {
        if (r.data.failed > 0) toast(`已发送 ${r.data.sent} 台，${r.data.failed} 台失败，失效订阅会自动清理`)
        else toast.success('测试通知已发送，请查看系统通知栏')
      } else {
        toast.error(r.message || '发送测试通知失败')
      }
      await refreshList()
    } finally {
      setBusy('')
    }
  }

  if (!supported) {
    return (
      <div className='mt-4 flex items-start gap-3 rounded-2xl border border-border/60 bg-card/60 px-4 py-3 text-xs leading-5 text-muted-foreground'>
        <Smartphone className='mt-0.5 size-4 shrink-0' />
        <span>
          当前浏览器不支持 Web Push。建议使用最新版 Chrome、Edge、Firefox 或 Safari，并将 Astra 添加到主屏幕后开启系统通知。
        </span>
      </div>
    )
  }

  const statusLabel = loading
    ? '检测中'
    : !config?.enabled
      ? '服务未就绪'
      : subscribed
        ? permission === 'granted'
          ? '已开启'
          : '权限受限'
        : permission === 'denied'
          ? '浏览器已禁止'
          : '未开启'

  return (
    <section className='mt-4 rounded-2xl border border-border/60 bg-card/70 p-4 shadow-sm'>
      <div className='flex flex-wrap items-start justify-between gap-3'>
        <div className='flex min-w-0 items-start gap-3'>
          <span className='mt-0.5 inline-flex size-9 shrink-0 items-center justify-center rounded-xl bg-[var(--astra-v-ink)]/8 text-[var(--astra-v-ink)]'>
            {subscribed ? <BellRing className='size-[17px]' /> : <Smartphone className='size-[17px]' />}
          </span>
          <div className='min-w-0'>
            <div className='flex flex-wrap items-center gap-2'>
              <h2 className='text-sm font-semibold'>浏览器推送通知</h2>
              <span
                className={cn(
                  'inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[10px] font-medium',
                  subscribed && permission === 'granted'
                    ? 'bg-emerald-500/10 text-emerald-700'
                    : 'bg-muted text-muted-foreground'
                )}
              >
                {subscribed && permission === 'granted' ? <Check className='size-3' /> : null}
                {statusLabel}
              </span>
              {count > 0 ? <span className='text-[11px] text-muted-foreground'>已绑定 {count} 台设备</span> : null}
            </div>
            <p className='mt-1 max-w-xl text-xs leading-5 text-muted-foreground'>
              开启后，即使你没有停留在 Astra 页面，任务完成、等待审批、工单回复和系统告警也会通过系统通知栏提醒。手机可在浏览器菜单选择“添加到主屏幕”，获得接近原生应用的推送体验。
            </p>
          </div>
        </div>
        <div className='flex flex-wrap items-center gap-2'>
          {subscribed ? (
            <>
              <Button size='sm' variant='outline' className='h-8' onClick={() => void sendTest()} disabled={busy !== '' || !config?.enabled}>
                {busy === 'test' ? <Loader2 className='size-4 animate-spin' /> : <Send className='size-3.5' />}
                发送测试
              </Button>
              <Button size='sm' variant='ghost' className='h-8 text-muted-foreground' onClick={() => void disable()} disabled={busy !== ''}>
                {busy === 'disable' ? <Loader2 className='size-4 animate-spin' /> : <X className='size-3.5' />}
                关闭当前设备
              </Button>
            </>
          ) : (
            <Button size='sm' className='h-8' onClick={() => void enable()} disabled={loading || busy !== '' || !config?.enabled || permission === 'denied'}>
              {busy === 'enable' ? <Loader2 className='size-4 animate-spin' /> : <BellRing className='size-3.5' />}
              开启浏览器推送
            </Button>
          )}
        </div>
      </div>
      {!loading && config && !config.enabled ? (
        <p className='mt-2 text-[11px] text-amber-700'>服务端推送密钥尚未就绪，管理员可在服务器日志中查看原因。</p>
      ) : null}
      {permission === 'denied' ? (
        <p className='mt-2 text-[11px] text-amber-700'>浏览器已禁止本站通知，请在地址栏站点设置中把“通知”改为允许后刷新页面。</p>
      ) : null}
    </section>
  )
}