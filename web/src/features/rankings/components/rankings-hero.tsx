import { ArrowRight, Gauge, Sparkles } from 'lucide-react'
import { useTranslation } from 'react-i18next'

export function RankingsHero() {
  const { t, i18n } = useTranslation()
  const isEn = i18n.language?.startsWith('en')

  return (
    <section className='mb-5 flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between'>
      <div className='min-w-0'>
        <div className='mb-2 inline-flex items-center gap-1.5 rounded-full bg-[#eef5ff] px-2.5 py-1 text-[11px] font-semibold text-[#2563eb]'>
          <Sparkles className='size-3' />
          {isEn ? 'Live measurements' : '真实请求 · 每 60 秒更新'}
        </div>
        <h1 className='flex items-center gap-2.5 text-[28px] font-semibold tracking-[-0.03em] text-[#101828] sm:text-[32px]'>
          <span className='flex size-10 items-center justify-center rounded-2xl bg-gradient-to-br from-[#2563eb] to-[#6d5dfc] text-white shadow-[0_10px_24px_-12px_rgba(37,99,235,0.65)]'>
            <Gauge className='size-5' />
          </span>
          {isEn ? t('Speed Rankings') : '模型速度排行榜'}
        </h1>
        <p className='mt-2 max-w-2xl text-[13px] leading-6 text-[#667085] sm:text-sm'>
          不只看速度：同一个榜里对比输出速度、输入价与缓存命中率。按真实成功请求取中位数，不是理论峰值。
        </p>
      </div>
      <div className='flex shrink-0 items-center gap-2'>
        <a
          href='/models'
          className='inline-flex h-10 items-center gap-1.5 rounded-full bg-[#101828] px-4 text-[13px] font-semibold text-white shadow-sm transition-colors hover:bg-[#1f2937]'
        >
          对比模型价格
          <ArrowRight className='size-3.5' />
        </a>
        <a
          href='/'
          className='inline-flex h-10 items-center rounded-full border border-[#e4e7ec] bg-white px-4 text-[13px] font-medium text-[#344054] transition-colors hover:bg-[#f8f9fc]'
        >
          开始对话
        </a>
      </div>
    </section>
  )
}
