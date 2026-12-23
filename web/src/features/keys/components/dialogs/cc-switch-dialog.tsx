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
import { useQuery } from '@tanstack/react-query'
import { useState, useEffect, useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { getUserModels } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'

type AppType = 'claude' | 'codex' | 'gemini' | 'workbuddy' | 'zcode'

type AppConfig = {
  label: string
  defaultName: string
  hint: string
  endpointMode: 'root' | 'v1' | 'chat'
  apiFormat: 'anthropic' | 'openai_responses' | 'gemini_native' | 'openai_chat'
  modelFields: Array<{ key: string; labelKey: string; required: boolean }>
}

const APP_CONFIGS: Record<AppType, AppConfig> = {
  claude: {
    label: 'Claude Code',
    defaultName: 'Astra · Claude',
    hint: 'Anthropic Messages 协议，地址不带 /v1；Sonnet / Opus / Haiku 别名按需填写完整模型名',
    endpointMode: 'root',
    apiFormat: 'anthropic',
    modelFields: [
      { key: 'model', labelKey: 'Primary Model', required: true },
      { key: 'haikuModel', labelKey: 'Haiku Model', required: false },
      { key: 'sonnetModel', labelKey: 'Sonnet Model', required: false },
      { key: 'opusModel', labelKey: 'Opus Model', required: false },
    ],
  },
  codex: {
    label: 'Codex',
    defaultName: 'Astra · Codex',
    hint: 'OpenAI Responses 协议，地址带 /v1；请选择支持 Responses 的模型（如 gpt-6.3-astra-A6）',
    endpointMode: 'v1',
    apiFormat: 'openai_responses',
    modelFields: [{ key: 'model', labelKey: 'Primary Model', required: true }],
  },
  gemini: {
    label: 'Gemini CLI',
    defaultName: 'Astra · Gemini',
    hint: 'Gemini 原生协议，地址不带 /v1',
    endpointMode: 'root',
    apiFormat: 'gemini_native',
    modelFields: [{ key: 'model', labelKey: 'Primary Model', required: true }],
  },
  workbuddy: {
    label: 'WorkBuddy',
    defaultName: 'Astra · WorkBuddy',
    hint: 'OpenAI Chat 协议，导入时会自动填完整 /v1/chat/completions；需要 CC Switch 4.0.38 及以上',
    endpointMode: 'chat',
    apiFormat: 'openai_chat',
    modelFields: [{ key: 'model', labelKey: 'Primary Model', required: true }],
  },
  zcode: {
    label: 'ZCode',
    defaultName: 'Astra · ZCode',
    hint: 'OpenAI Chat 协议，地址带 /v1；需要 CC Switch 4.0.44 及以上',
    endpointMode: 'v1',
    apiFormat: 'openai_chat',
    modelFields: [{ key: 'model', labelKey: 'Primary Model', required: true }],
  },
}

function getServerAddress(): string {
  try {
    const raw = localStorage.getItem('status')
    if (raw) {
      const status = JSON.parse(raw)
      if (status.server_address) return status.server_address
    }
  } catch {
    /* empty */
  }
  return window.location.origin
}

function buildCCSwitchURL(
  app: string,
  name: string,
  models: Record<string, string>,
  apiKey: string
): string {
  const serverAddress = getServerAddress().replace(/\/+$/, '')
  const config = APP_CONFIGS[app as AppType]
  const endpoint =
    config.endpointMode === 'chat'
      ? `${serverAddress}/v1/chat/completions`
      : config.endpointMode === 'v1'
        ? `${serverAddress}/v1`
        : serverAddress
  const params = new URLSearchParams()
  params.set('resource', 'provider')
  params.set('app', app)
  params.set('name', name)
  params.set('endpoint', endpoint)
  params.set('apiFormat', config.apiFormat)
  params.set('apiKey', apiKey)
  for (const [k, v] of Object.entries(models)) {
    if (v) params.set(k, v)
  }
  params.set('homepage', serverAddress)
  params.set('enabled', 'true')
  return `ccswitch://v1/import?${params.toString()}`
}

interface Props {
  open: boolean
  onOpenChange: (open: boolean) => void
  tokenKey: string
}

export function CCSwitchDialog(props: Props) {
  const { t } = useTranslation()
  const [app, setApp] = useState<AppType>('claude')
  const [name, setName] = useState<string>(APP_CONFIGS.claude.defaultName)
  const [models, setModels] = useState<Record<string, string>>({})

  const { data: modelsData } = useQuery({
    queryKey: ['user-models-ccswitch'],
    queryFn: async () => requireServerSuccess(await getUserModels()),
    enabled: props.open,
    staleTime: 5 * 60 * 1000,
  })

  const modelOptions = useMemo(() => {
    const items = modelsData?.data ?? []
    return items.map((m) => ({ value: m, label: m }))
  }, [modelsData?.data])

  useEffect(() => {
    if (props.open) {
      // eslint-disable-next-line react-hooks/set-state-in-effect
      setModels({})

      setApp('claude')

      setName(APP_CONFIGS.claude.defaultName)
    }
  }, [props.open])

  const currentConfig = APP_CONFIGS[app]

  const handleAppChange = (val: string) => {
    const appVal = val as AppType
    setApp(appVal)
    setName(APP_CONFIGS[appVal].defaultName)
    setModels({})
  }

  const handleSubmit = () => {
    if (!models.model) {
      toast.warning(t('Please select a primary model'))
      return
    }
    const key = props.tokenKey.startsWith('sk-')
      ? props.tokenKey
      : `sk-${props.tokenKey}`
    const url = buildCCSwitchURL(app, name, models, key)
    // 直接在当前窗口唤起 ccswitch://，不要用 window.open：部分浏览器会拦截弹窗。
    window.location.href = url
    props.onOpenChange(false)
  }

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Import to CC Switch')}
      contentClassName='sm:max-w-md'
      contentHeight='auto'
      bodyClassName='space-y-4'
      footer={
        <>
          <Button variant='outline' onClick={() => props.onOpenChange(false)}>
            {t('Cancel')}
          </Button>
          <Button onClick={handleSubmit}>{t('Open CC Switch')}</Button>
        </>
      }
    >
      <div className='space-y-4'>
        <div className='space-y-2'>
          <Label>{t('Application')}</Label>
          <RadioGroup
            value={app}
            onValueChange={handleAppChange}
            className='flex flex-wrap gap-x-4 gap-y-2'
          >
            {(
              Object.entries(APP_CONFIGS) as [
                AppType,
                (typeof APP_CONFIGS)[AppType],
              ][]
            ).map(([key, cfg]) => (
              <div key={key} className='flex items-center gap-2'>
                <RadioGroupItem value={key} id={`app-${key}`} />
                <Label htmlFor={`app-${key}`} className='cursor-pointer'>
                  {cfg.label}
                </Label>
              </div>
            ))}
          </RadioGroup>
        </div>

        <div className='space-y-2'>
          <Label htmlFor='cc-switch-name'>{t('Name')}</Label>
          <Input
            id='cc-switch-name'
            value={name}
            onChange={(event) => setName(event.target.value)}
            placeholder={currentConfig.defaultName}
          />
        </div>

        {currentConfig.modelFields.map((field) => (
          <div key={field.key} className='space-y-2'>
            <Label htmlFor={`cc-switch-${field.key}`} required={field.required}>
              {t(field.labelKey)}
            </Label>
            <Combobox
              id={`cc-switch-${field.key}`}
              aria-label={t(field.labelKey)}
              options={modelOptions}
              value={models[field.key] || ''}
              onValueChange={(v) =>
                setModels((prev) => ({ ...prev, [field.key]: v ?? '' }))
              }
              placeholder={t('Select or enter model name')}
              emptyText={t('No models found')}
            />
          </div>
        ))}

        <p className='rounded-xl border border-border/70 bg-muted/30 px-3 py-2 text-[11.5px] leading-5 text-muted-foreground'>
          {currentConfig.hint}。
          <a
            href='/apps'
            target='_blank'
            rel='noopener noreferrer'
            className='ml-1 font-medium text-foreground underline underline-offset-2'
          >
            查看外部应用完整教程
          </a>
        </p>
      </div>
    </Dialog>
  )
}
