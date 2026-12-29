export interface AstraSiteContent {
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

const EMPTY: AstraSiteContent = {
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

let cache: Promise<AstraSiteContent> | null = null

export function getAstraSiteContent(force = false): Promise<AstraSiteContent> {
  if (cache && !force) return cache
  cache = fetch('/api/astra/site-content')
    .then(async (res) => {
      if (!res.ok) return EMPTY
      const j = (await res.json()) as { success?: boolean; data?: Partial<AstraSiteContent> }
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