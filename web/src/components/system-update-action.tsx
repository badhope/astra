import { useStatus } from '@/hooks/use-status'
import { cn } from '@/lib/utils'

/**
 * Astra版本标识与发布说明。
 * 线上采用蓝绿发布，由运维统一构建升级，这里只展示当前运行版本。
 */
export function SystemUpdateAction({
  presentation = 'default',
  compact = true,
}: {
  presentation?: 'version' | 'default'
  compact?: boolean
}) {
  const { status } = useStatus()
  const version = status?.version || status?.data?.version || ''

  if (presentation === 'version') {
    if (!version) return null
    return (
      <span
        className={cn(
          'text-muted-foreground/70 hidden shrink-0 rounded-full border border-[var(--cos-line)] px-1.5 py-0.5 text-[10px] leading-none font-medium tabular-nums sm:inline-block',
          'bg-white/40 dark:bg-white/5'
        )}
        title={`当前运行版本 ${version}`}
      >
        {version}
      </span>
    )
  }

  return (
    <div
      className={cn(
        'rounded-lg border border-[var(--cos-line)] bg-[var(--cos-surface)] p-4',
        compact ? 'text-xs' : 'text-sm'
      )}
    >
      <div className='text-muted-foreground'>当前版本</div>
      <div className='mt-1 font-mono text-base font-semibold'>{version || '未知'}</div>
      <p className='text-muted-foreground mt-2 text-xs leading-relaxed'>
        Astra由运维团队统一构建与蓝绿发布，更新不会中断正在进行的 API 调用。
      </p>
    </div>
  )
}
