export interface XjSiteContent {
  notice: string
  welcomeTitle: string
  welcomeDesc: string
  seoTitle: string
  seoDesc: string
  announcement: string
  updateLog: string
  faqHtml: string
  version: string
}

const EMPTY: XjSiteContent = {
  notice: '',
  welcomeTitle: '',
  welcomeDesc: '',
  seoTitle: '',
  seoDesc: '',
  announcement: '',
  updateLog: '',
  faqHtml: '',
  version: '',
}

let cache: Promise<XjSiteContent> | null = null

export function getXjSiteContent(force = false): Promise<XjSiteContent> {
  if (cache && !force) return cache
  cache = fetch('/api/xj/site-content')
    .then(async (res) => {
      if (!res.ok) return EMPTY
      const j = (await res.json()) as { success?: boolean; data?: Partial<XjSiteContent> }
      if (!j?.success || !j.data) return EMPTY
      return {
        notice: String(j.data.notice || ''),
        welcomeTitle: String(j.data.welcomeTitle || ''),
        welcomeDesc: String(j.data.welcomeDesc || ''),
        seoTitle: String(j.data.seoTitle || ''),
        seoDesc: String(j.data.seoDesc || ''),
        announcement: String(j.data.announcement || ''),
        updateLog: String(j.data.updateLog || ''),
        faqHtml: String(j.data.faqHtml || ''),
        version: String(j.data.version || ''),
      }
    })
    .catch(() => EMPTY)
  return cache
}