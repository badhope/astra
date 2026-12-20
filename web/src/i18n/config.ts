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
import i18n from 'i18next'
import LanguageDetector from 'i18next-browser-languagedetector'
import { initReactI18next } from 'react-i18next'

import { convertDetectedLanguage } from './languages'
import zhCN from './locales/zh.json'

// 首屏只带简体中文；英/法/日/俄/越/繁体按需动态加载（英文用户会先看到中文再切英文，几十毫秒）
const LAZY_LOCALES: Record<string, () => Promise<{ default: Record<string, unknown> }>> = {
  en: () => import('./locales/en.json'),
  fr: () => import('./locales/fr.json'),
  ja: () => import('./locales/ja.json'),
  ru: () => import('./locales/ru.json'),
  vi: () => import('./locales/vi.json'),
  zhTW: () => import('./locales/zh-TW.json'),
}

export const resources = { zhCN } as const

/** 切换语言前先把对应语言包拉下来；已加载则直接返回 */
export async function ensureLanguageResources(lng: string): Promise<void> {
  const loader = LAZY_LOCALES[lng]
  if (!loader || i18n.hasResourceBundle(lng, 'translation')) return
  try {
    const mod = await loader()
    const data = (mod.default ?? mod) as Record<string, unknown>
    // 语言包文件本身是 { translation: {...} }，这里要取内层再挂到 translation 命名空间
    const payload = (data.translation as Record<string, unknown>) ?? data
    i18n.addResourceBundle(lng, 'translation', payload, true, true)
  } catch {
    // 拉取失败就回退英文，不阻塞界面
  }
}

i18n
  .use(LanguageDetector)
  .use(initReactI18next)
  .init({
    resources,
    fallbackLng: 'zhCN',
    supportedLngs: ['en', 'zhCN', 'fr', 'ru', 'ja', 'vi', 'zhTW'],
    load: 'currentOnly',
    nsSeparator: false, // Allow literal colons in keys (e.g., URLs, labels)
    debug: import.meta.env.DEV,
    interpolation: {
      escapeValue: false, // not needed for react as it escapes by default
    },
    detection: {
      order: ['localStorage', 'navigator'],
      caches: ['localStorage'],
      // Browsers report `zh-CN`/`zh-TW`/`zh`; map them onto our `zhCN`/`zhTW`
      // codes (non-Chinese codes pass through for normal supportedLngs matching).
      convertDetectedLanguage,
    },
  })

// 首次语言若是按需包，等资源到位后再显示（先前短暂显示英文）
void ensureLanguageResources(i18n.resolvedLanguage || i18n.language)

// 只有中文内置时，检测到的英文/繁体/日文等会被 fallback 拉回中文；
// 这里先按本地选择或浏览器语言把包补上，再切回目标语言。
function bootstrapDetectedLanguage() {
  let target = ''
  try {
    target = localStorage.getItem('i18nextLng')?.trim() || ''
  } catch {
    target = ''
  }
  if (!target && typeof navigator !== 'undefined') {
    const nav = (navigator.language || '').toLowerCase()
    target = nav.startsWith('zh')
      ? nav.includes('tw') || nav.includes('hk') || nav.includes('hant')
        ? 'zhTW'
        : 'zhCN'
      : nav.split('-')[0]
  }
  if (!target) return
  if (!LAZY_LOCALES[target]) {
    if (target !== i18n.language) void i18n.changeLanguage(target)
    return
  }
  // 资源到位后必须再触发一次渲染：init 阶段资源缺失时组件已用回退语言渲染过，
  // 只 addResourceBundle 不会让 React 重新取词。
  void ensureLanguageResources(target).then(() => {
    if (i18n.language === target) {
      i18n.emit('languageChanged', target)
    } else {
      void i18n.changeLanguage(target)
    }
  })
}
void Promise.resolve().then(bootstrapDetectedLanguage)

// 语言切换时同步 <html lang>，否则英文界面仍标 zh-CN（影响 SEO 与读屏）
function applyHtmlLang(lng?: string) {
  if (typeof document === 'undefined' || !lng) return
  document.documentElement.lang = lng === 'zhCN' ? 'zh-CN' : lng === 'zhTW' ? 'zh-TW' : lng
}
i18n.on('languageChanged', applyHtmlLang)
// init 是异步的，首次语言在事件订阅前就已确定，这里补一次（等初始化落定）
void Promise.resolve().then(() => applyHtmlLang(i18n.resolvedLanguage || i18n.language))

export default i18n
