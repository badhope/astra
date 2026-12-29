/* Astra服务端外壳 Service Worker：只缓存静态资源，价格/额度 JSON 走网络优先，接口与对话一律直连网络。 */
const CACHE = 'astra-shell-v38'

self.addEventListener('install', (event) => {
  event.waitUntil(
    caches
      .open(CACHE)
      .then((cache) => cache.addAll(['/', '/manifest.webmanifest', '/icons/icon-192.png']))
      .catch(() => undefined)
      .then(() => self.skipWaiting())
  )
})

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) => Promise.all(keys.filter((k) => k !== CACHE).map((k) => caches.delete(k))))
      .then(() => self.clients.claim())
  )
})

self.addEventListener('fetch', (event) => {
  const req = event.request
  if (req.method !== 'GET') return
  const url = new URL(req.url)
  if (url.origin !== self.location.origin) return
  if (
    url.pathname.startsWith('/api/') ||
    url.pathname.startsWith('/pg/') ||
    url.pathname.startsWith('/v1/') ||
    url.pathname.startsWith('/v1beta/') ||
    url.pathname.startsWith('/share/') ||
    url.pathname.startsWith('/admin')
  ) {
    return
  }

  // 运行数据 JSON（价格额度、速度榜、缓存实测等）：一律网络优先并绕过 HTTP 缓存，离线才回退旧副本。
  const isRuntimeJson =
    url.pathname.startsWith('/brand/') ||
    (url.pathname.startsWith('/static/') && url.pathname.toLowerCase().endsWith('.json'))
  if (isRuntimeJson) {
    event.respondWith(
      fetch(req, { cache: 'no-store' })
        .then((res) => {
          if (res && res.ok) {
            const copy = res.clone()
            caches.open(CACHE).then((c) => c.put(req, copy)).catch(() => {})
          }
          return res
        })
        .catch(() => caches.match(req).then((hit) => hit || Response.error()))
    )
    return
  }

  // 带 hash 的静态资源与品牌图标：缓存优先。
  if (url.pathname.startsWith('/static/') || url.pathname.startsWith('/icons/')) {
    event.respondWith(
      caches.match(req).then((hit) => {
        if (hit) return hit
        return fetch(req).then((res) => {
          if (res && res.ok) {
            const copy = res.clone()
            caches.open(CACHE).then((c) => c.put(req, copy)).catch(() => {})
          }
          return res
        })
      })
    )
    return
  }

  if (req.mode === 'navigate') {
    event.respondWith(
      fetch(req).catch(() =>
        caches.match(req).then((hit) => hit || caches.match('/')).then((hit) => hit || new Response('离线中，请联网后再试', { status: 503, headers: { 'Content-Type': 'text/plain; charset=utf-8' } }))
      )
    )
  }
})

// Web Push：接收服务端 aes128gcm 加密载荷并弹出系统通知。
self.addEventListener('push', (event) => {
  let data = {}
  try {
    data = event.data ? event.data.json() : {}
  } catch {
    data = { title: 'Astra 通知', body: event.data ? event.data.text() : '' }
  }
  const title = data.title || 'Astra 通知'
  const options = {
    body: data.body || '',
    icon: '/icons/icon-192.png',
    badge: '/icons/icon-192.png',
    tag: data.tag || undefined,
    renotify: false,
    data: { url: data.url || '/notifications' },
  }
  event.waitUntil(self.registration.showNotification(title, options))
})

self.addEventListener('notificationclick', (event) => {
  event.notification.close()
  const raw = (event.notification.data && event.notification.data.url) || '/notifications'
  let target = '/notifications'
  try {
    const u = new URL(raw, self.location.origin)
    if (u.origin === self.location.origin) target = u.pathname + u.search + u.hash
  } catch {
    target = '/notifications'
  }
  event.waitUntil(
    self.clients.matchAll({ type: 'window', includeUncontrolled: true }).then((list) => {
      for (const client of list) {
        if ('focus' in client) {
          try {
            if ('navigate' in client) client.navigate(new URL(target, self.location.origin).href)
          } catch {
            undefined
          }
          return client.focus()
        }
      }
      if (self.clients.openWindow) return self.clients.openWindow(target)
      return undefined
    })
  )
})
