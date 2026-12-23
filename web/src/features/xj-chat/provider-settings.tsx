import { Check, Eye, EyeOff, KeyRound, Link2, Loader2, RefreshCw, Trash2, X } from 'lucide-react'
import { useEffect, useState } from 'react'

import { clearProviderConfig, saveProviderConfig, selectProviderModel, type ProviderConfig } from './provider'

export function ProviderSettingsModal({
  open,
  config,
  onClose,
  onSaved,
  onToast,
}: {
  open: boolean
  config: ProviderConfig | null
  onClose: () => void
  onSaved: (cfg: ProviderConfig) => void
  onToast: (msg: string) => void
}) {
  const [baseUrl, setBaseUrl] = useState('')
  const [apiKey, setApiKey] = useState('')
  const [showKey, setShowKey] = useState(false)
  const [busy, setBusy] = useState(false)
  const [picking, setPicking] = useState('')
  const [error, setError] = useState('')
  const [query, setQuery] = useState('')

  useEffect(() => {
    if (!open) return
    setBaseUrl(config?.base_url || '')
    setApiKey('')
    setError('')
    setQuery('')
    setShowKey(false)
  }, [open, config?.base_url])

  if (!open) return null

  const models = config?.models || []
  const filtered = query.trim() ? models.filter((m) => m.toLowerCase().includes(query.trim().toLowerCase())) : models

  const handleSave = async () => {
    if (busy) return
    if (!baseUrl.trim()) {
      setError('请填写接口地址（Base URL）')
      return
    }
    if (!apiKey.trim() && !config?.has_key) {
      setError('请填写中转站提供的 API Key')
      return
    }
    setBusy(true)
    setError('')
    const r = await saveProviderConfig(baseUrl.trim(), apiKey.trim(), config?.model || '')
    setBusy(false)
    if (!r.ok || !r.data) {
      setError(r.message || '保存或识别模型失败')
      return
    }
    onSaved(r.data)
    setApiKey('')
    onToast(`已连接，识别到 ${r.data.models.length} 个模型`)
  }

  const handlePick = async (name: string) => {
    if (picking) return
    setPicking(name)
    setError('')
    const r = await selectProviderModel(name)
    setPicking('')
    if (!r.ok || !r.data) {
      setError(r.message || '切换模型失败')
      return
    }
    onSaved(r.data)
    onToast(`已切换为 ${name}`)
  }

  const handleClear = async () => {
    if (busy) return
    setBusy(true)
    const r = await clearProviderConfig()
    setBusy(false)
    if (r.ok) {
      onSaved(r.data || { base_url: '', model: '', models: [], has_key: false, key_hint: '' })
      setApiKey('')
      onToast('已清除模型接入')
    }
  }

  return (
    <div className='fixed inset-0 z-[90] flex items-end justify-center bg-black/35 p-0 sm:items-center sm:p-4' role='dialog' aria-modal='true' aria-label='模型接入'>
      <div className='flex max-h-[92vh] w-full max-w-xl flex-col overflow-hidden rounded-t-2xl bg-card shadow-2xl sm:rounded-2xl'>
        <div className='flex items-center justify-between border-b border-border/70 px-5 py-4'>
          <div className='flex items-center gap-2.5'>
            <span className='flex h-8 w-8 items-center justify-center rounded-xl bg-foreground text-background'><KeyRound className='h-4 w-4' /></span>
            <div>
              <div className='text-[15px] font-semibold text-foreground'>模型接入</div>
              <div className='text-[11.5px] text-muted-foreground'>使用你自己的中转地址与 API Key</div>
            </div>
          </div>
          <button type='button' aria-label='关闭' onClick={onClose} className='rounded-lg p-2 text-muted-foreground hover:bg-muted hover:text-foreground'><X className='h-4 w-4' /></button>
        </div>

        <div className='flex-1 space-y-4 overflow-y-auto px-5 py-4'>
          <p className='rounded-xl bg-muted/50 px-3 py-2.5 text-[12px] leading-relaxed text-muted-foreground'>
            聊天和 Agent 只会调用你填写的接口与密钥，费用由对应中转站按实际用量结算，不占用Astra站内余额；密钥加密保存在你的账号下。
          </p>

          <label className='block'>
            <span className='mb-1.5 flex items-center gap-1.5 text-[12px] font-medium text-foreground'><Link2 className='h-3.5 w-3.5' />接口地址（Base URL）</span>
            <input
              value={baseUrl}
              onChange={(e) => setBaseUrl(e.target.value)}
              placeholder='https://你的中转站/v1'
              autoComplete='off'
              spellCheck={false}
              className='w-full rounded-xl border border-border bg-background px-3 py-2.5 text-[13px] text-foreground outline-none transition-colors focus:border-foreground/50'
            />
            <span className='mt-1 block text-[11px] text-muted-foreground'>兼容 OpenAI 协议的中转地址，通常以 /v1 结尾；只填域名会自动补全 /v1。</span>
          </label>

          <label className='block'>
            <span className='mb-1.5 flex items-center gap-1.5 text-[12px] font-medium text-foreground'><KeyRound className='h-3.5 w-3.5' />API Key</span>
            <div className='relative'>
              <input
                type={showKey ? 'text' : 'password'}
                value={apiKey}
                onChange={(e) => setApiKey(e.target.value)}
                placeholder={config?.has_key ? `已保存 ${config.key_hint}，留空表示不修改` : 'sk-...'}
                autoComplete='off'
                spellCheck={false}
                className='w-full rounded-xl border border-border bg-background py-2.5 pl-3 pr-10 text-[13px] text-foreground outline-none transition-colors focus:border-foreground/50'
              />
              <button type='button' aria-label={showKey ? '隐藏密钥' : '显示密钥'} onClick={() => setShowKey((v) => !v)} className='absolute right-2 top-1/2 -translate-y-1/2 rounded-md p-1.5 text-muted-foreground hover:bg-muted hover:text-foreground'>
                {showKey ? <EyeOff className='h-4 w-4' /> : <Eye className='h-4 w-4' />}
              </button>
            </div>
          </label>

          {error && <div className='rounded-xl border border-red-200 bg-red-50 px-3 py-2 text-[12px] leading-relaxed text-red-600'>{error}</div>}

          <div className='flex flex-wrap items-center gap-2'>
            <button
              type='button'
              onClick={() => void handleSave()}
              disabled={busy}
              className='inline-flex items-center gap-1.5 rounded-xl bg-foreground px-4 py-2 text-[12.5px] font-medium text-background hover:opacity-90 disabled:opacity-40'
            >
              {busy ? <Loader2 className='h-3.5 w-3.5 animate-spin' /> : config?.has_key ? <RefreshCw className='h-3.5 w-3.5' /> : <KeyRound className='h-3.5 w-3.5' />}
              {config?.has_key ? '重新连接并识别模型' : '保存并识别模型'}
            </button>
            {config?.has_key && (
              <button type='button' onClick={() => void handleClear()} disabled={busy} className='inline-flex items-center gap-1 rounded-xl px-2.5 py-2 text-[12px] text-muted-foreground hover:bg-muted hover:text-red-600'>
                <Trash2 className='h-3.5 w-3.5' />清除配置
              </button>
            )}
          </div>

          {config?.has_key && models.length > 0 && (
            <div>
              <div className='mb-2 flex items-center justify-between gap-2'>
                <span className='text-[12px] font-medium text-foreground'>可用模型 <span className='font-normal text-muted-foreground'>· {models.length} 个，点击选择默认模型</span></span>
                {models.length > 8 && (
                  <input
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                    placeholder='搜索模型'
                    className='w-32 rounded-lg border border-border bg-background px-2 py-1 text-[11.5px] text-foreground outline-none focus:border-foreground/50'
                  />
                )}
              </div>
              <div className='grid max-h-56 grid-cols-1 gap-1.5 overflow-y-auto pr-1 sm:grid-cols-2'>
                {filtered.map((name) => {
                  const active = config.model === name
                  return (
                    <button
                      key={name}
                      type='button'
                      onClick={() => void handlePick(name)}
                      className={`flex min-w-0 items-center gap-1.5 rounded-xl border px-2.5 py-2 text-left text-[12px] transition-colors ${active ? 'border-foreground bg-foreground text-background' : 'border-border bg-background text-foreground hover:bg-muted/60'}`}
                    >
                      <span className='min-w-0 flex-1 break-all'>{name}</span>
                      {picking === name ? <Loader2 className='h-3.5 w-3.5 shrink-0 animate-spin' /> : active ? <Check className='h-3.5 w-3.5 shrink-0' /> : null}
                    </button>
                  )
                })}
                {filtered.length === 0 && <div className='col-span-full py-3 text-center text-[12px] text-muted-foreground'>没有匹配的模型</div>}
              </div>
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
