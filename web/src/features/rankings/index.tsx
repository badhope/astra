import { PublicLayout } from '@/components/layout/components/public-layout'
import { PageTransition } from '@/components/page-transition'

import { SpeedRankSection } from './components'
import { PriceRankSection } from './components/price-rank-section'
import { RankingExtras } from './components/ranking-extras'

/** 榜单内容本体：嵌在「模型广场」的「榜单」视图里复用 */
export function RankingsBoard() {
  return (
    <div className='astra-v-rank-page'>
      <SpeedRankSection />
      <div className='astra-v-rank-secondary'>
        <PriceRankSection />
        <RankingExtras />
      </div>
    </div>
  )
}

export function Rankings() {
  return (
    <PublicLayout showMainContainer={false}>
      <PageTransition className='mx-auto w-full max-w-[1120px] px-4 pb-14 pt-4 sm:px-6 sm:pt-5'>
        <RankingsBoard />
      </PageTransition>
    </PublicLayout>
  )
}