import { useEffect, useMemo, useState } from 'react'

import { QUOTA_TYPE_VALUES } from '../constants'
import { isDynamicPricingModel } from '../lib/dynamic-price'
import { groupLabel } from '../lib/group-meta'
import {
  formatCny,
  getDisplayGroup,
  getGroupTokenCost,
  getPaidGroups,
} from '../lib/token-cost'
import type { PricingModel } from '../types'

export interface GroupCostCalculatorProps {
  model: PricingModel
  groupRatio: Record<string, number>
  usdExchangeRate?: number
  selectedGroup?: string
}

function parseNumber(value: string): number {
  const parsed = Number(value.replaceAll(',', ''))
  return Number.isFinite(parsed) && parsed > 0 ? parsed : 0
}

function formatTokens(millions: number): string {
  if (millions >= 100) {
    const yi = millions / 100
    return `${Number(yi.toFixed(2))} 亿`
  }
  return `${Number(millions.toFixed(2))}M`
}

export function GroupCostCalculator(props: GroupCostCalculatorProps) {
  const rate = props.usdExchangeRate ?? 7.3
  const groups = useMemo(
    () => getPaidGroups(props.model, props.groupRatio),
    [props.model, props.groupRatio]
  )
  const defaultGroup = useMemo(
    () => getDisplayGroup(props.model, props.groupRatio, props.selectedGroup),
    [props.model, props.groupRatio, props.selectedGroup]
  )

  const observedHit = props.model.cache_hit_rate
  const observedPct =
    observedHit != null ? Math.round(Math.min(1, Math.max(0, observedHit)) * 100) : 0

  const [group, setGroup] = useState(defaultGroup || '')
  const [inputM, setInputM] = useState('90')
  const [outputM, setOutputM] = useState('10')
  const [cacheHit, setCacheHit] = useState(String(observedPct))
  const [cacheWriteM, setCacheWriteM] = useState('0')
  const [requests, setRequests] = useState('1000')

  useEffect(() => {
    setGroup(defaultGroup || '')
    setInputM('90')
    setOutputM('10')
    setCacheHit(String(observedPct))
    setCacheWriteM('0')
  }, [defaultGroup, props.model.model_name, observedPct])

  const cost = useMemo(
    () =>
      group
        ? getGroupTokenCost(props.model, group, props.groupRatio, rate)
        : null,
    [props.model, group, props.groupRatio, rate]
  )

  const isFree =
    props.model.model_ratio === 0 && (props.model.model_price ?? 0) === 0
  const isDynamic = isDynamicPricingModel(props.model)
  const isPerRequest =
    props.model.quota_type === QUOTA_TYPE_VALUES.REQUEST ||
    (props.model.model_price ?? 0) > 0
  const canTokenCalculate =
    !isFree && !isDynamic && !isPerRequest && !props.model.billing_usage_schema

  const input = parseNumber(inputM)
  const output = parseNumber(outputM)
  const hitRate = Math.min(100, Math.max(0, parseNumber(cacheHit))) / 100
  const cacheWrite = parseNumber(cacheWriteM)
  const requestCount = parseNumber(requests)

  const effectiveInputPerM =
    cost && cost.cachePerM != null
      ? cost.inputPerM * (1 - hitRate) + cost.cachePerM * hitRate
      : cost?.inputPerM ?? 0
  const inputCost = input * effectiveInputPerM
  const outputCost = output * (cost?.outputPerM ?? 0)
  const cacheWriteCost =
    cost?.cacheWritePerM != null ? cacheWrite * cost.cacheWritePerM : 0
  const total = inputCost + outputCost + cacheWriteCost
  const contextLength = props.model.context_length

  const perRequestPrice =
    (props.model.model_price ?? 0) *
    (props.groupRatio?.[group] ?? 1) *
    rate
  const perRequestTotal = perRequestPrice * requestCount

  if (isFree) {
    return (
      <div className='rounded-xl border border-emerald-500/20 bg-emerald-500/5 p-3 text-xs text-emerald-700 dark:text-emerald-400'>
        免费模型不按 token 扣费，这里不需要算账；每个模型每天限次，规则见模型广场「免费模型」筛选说明。
      </div>
    )
  }

  if (!groups.length) {
    return (
      <div className='text-muted-foreground rounded-xl border border-dashed p-3 text-xs'>
        这个模型当前没有可用的付费分组，暂时无法估算。
      </div>
    )
  }

  if (isDynamic) {
    return (
      <div className='rounded-xl border border-amber-500/20 bg-amber-500/5 p-3 text-xs leading-5 text-amber-800 dark:text-amber-300'>
        这是阶梯/动态计价模型，不能用一个 token 单价直接算总价。请在上面的「Pricing by Group」里按档位查看；长上下文、缓存写入等条件会改变单价。
      </div>
    )
  }

  if (isPerRequest) {
    return (
      <div className='space-y-3 rounded-xl border bg-muted/20 p-3'>
        <div className='flex flex-wrap items-baseline justify-between gap-2'>
          <h3 className='text-foreground text-sm font-semibold'>按次算一笔</h3>
          <span className='text-muted-foreground text-[11px]'>
            按分组倍率计算，不含图片/音频等附加项
          </span>
        </div>
        <div className='grid gap-2 sm:grid-cols-2'>
          <label className='text-muted-foreground flex flex-col gap-1 text-xs'>
            分组
            <select
              className='bg-background rounded-md border px-2 py-1.5 font-mono text-xs'
              value={group}
              onChange={(event) => setGroup(event.target.value)}
            >
              {groups.map((item) => (
                <option key={item} value={item}>
                  {groupLabel(item)}
                </option>
              ))}
            </select>
          </label>
          <label className='text-muted-foreground flex flex-col gap-1 text-xs'>
            请求次数
            <input
              className='bg-background rounded-md border px-2 py-1.5 font-mono text-xs'
              min='0'
              step='100'
              type='number'
              value={requests}
              onChange={(event) => setRequests(event.target.value)}
            />
          </label>
        </div>
        <div className='flex flex-wrap items-baseline justify-between gap-2 border-t pt-2'>
          <span className='text-muted-foreground text-xs'>
            {formatCny(perRequestPrice)} / 次 × {requestCount.toLocaleString('zh-CN')} 次
          </span>
          <span className='text-foreground font-mono text-lg font-semibold'>
            {formatCny(perRequestTotal)}
          </span>
        </div>
      </div>
    )
  }

  if (!canTokenCalculate || !cost) {
    return (
      <div className='text-muted-foreground rounded-xl border border-dashed p-3 text-xs'>
        这个模型暂不支持用 token 单价估算，请以详情页分组表或实际账单为准。
      </div>
    )
  }

  return (
    <div className='space-y-3 rounded-xl border bg-muted/20 p-3'>
      <div className='flex flex-wrap items-baseline justify-between gap-2'>
        <div>
          <h3 className='text-foreground text-sm font-semibold'>算一笔真实账单</h3>
          <p className='text-muted-foreground text-[11px]'>
            {observedHit != null
              ? `${observedHit < 0.85 ? '! 缓存命中偏低（低于 85%）：' : ''}按本模型近30天实测缓存 ${observedPct}%（样本 ${Math.max(1, Math.round((props.model.cache_sample_input || 0) / 10000))} 万输入）、输入 90M / 输出 10M 估算；可改。`
              : '该模型近30天没有足够缓存样本，默认按 0% 缓存保守估算；输入 90M / 输出 10M，可改。'}
            1 亿 token 是累计用量，不是一次请求的上下文。
          </p>
        </div>
        <span className='text-muted-foreground font-mono text-[11px]'>
          {groupLabel(group)}
        </span>
      </div>

      <div className='flex flex-wrap gap-1.5'>
        {[
          { label: '典型聊天', input: '90', output: '10', cache: String(observedPct) },
          { label: '代码 / Agent', input: '80', output: '20', cache: String(observedPct) },
          { label: '批量任务', input: '50', output: '50', cache: '0' },
          { label: '纯输入', input: '100', output: '0', cache: String(observedPct) },
        ].map((preset) => (
          <button
            key={preset.label}
            type='button'
            onClick={() => {
              setInputM(preset.input)
              setOutputM(preset.output)
              setCacheHit(preset.cache)
              setCacheWriteM('0')
            }}
            className='border-border bg-background hover:border-primary/40 rounded-full border px-2.5 py-1 text-[11px] transition-colors'
          >
            {preset.label}
          </button>
        ))}
      </div>

      <div className='grid gap-2 sm:grid-cols-2'>
        <label className='text-muted-foreground flex flex-col gap-1 text-xs'>
          分组
          <select
            className='bg-background rounded-md border px-2 py-1.5 font-mono text-xs'
            value={group}
            onChange={(event) => setGroup(event.target.value)}
          >
            {groups.map((item) => (
              <option key={item} value={item}>
                {groupLabel(item)}
              </option>
            ))}
          </select>
        </label>
        <label className='text-muted-foreground flex flex-col gap-1 text-xs'>
          输入（百万 token）
          <input
            className='bg-background rounded-md border px-2 py-1.5 font-mono text-xs'
            min='0'
            step='1'
            type='number'
            value={inputM}
            onChange={(event) => setInputM(event.target.value)}
          />
        </label>
        <label className='text-muted-foreground flex flex-col gap-1 text-xs'>
          输出（百万 token）
          <input
            className='bg-background rounded-md border px-2 py-1.5 font-mono text-xs'
            min='0'
            step='1'
            type='number'
            value={outputM}
            onChange={(event) => setOutputM(event.target.value)}
          />
        </label>
        {cost.cachePerM != null ? (
          <label className='text-muted-foreground flex flex-col gap-1 text-xs'>
            缓存命中率：{parseNumber(cacheHit).toFixed(0)}%
            {observedHit != null ? `（实测 ${observedPct}%）` : '（无样本）'}
            <input
              className='accent-primary'
              min='0'
              max='100'
              step='5'
              type='range'
              value={cacheHit}
              onChange={(event) => setCacheHit(event.target.value)}
            />
          </label>
        ) : (
          <div className='text-muted-foreground/70 flex items-end pb-1 text-[11px] leading-4'>
            该模型未提供缓存价，按输入价计。
          </div>
        )}
        {cost.cacheWritePerM != null ? (
          <label className='text-muted-foreground flex flex-col gap-1 text-xs'>
            缓存写入（百万 token，可选）
            <input
              className='bg-background rounded-md border px-2 py-1.5 font-mono text-xs'
              min='0'
              step='1'
              type='number'
              value={cacheWriteM}
              onChange={(event) => setCacheWriteM(event.target.value)}
            />
          </label>
        ) : null}
      </div>

      <div className='grid gap-2 border-t pt-2 text-xs sm:grid-cols-3'>
        <div>
          <div className='text-muted-foreground'>输入费</div>
          <div className='font-mono font-semibold'>{formatCny(inputCost)}</div>
        </div>
        <div>
          <div className='text-muted-foreground'>输出费</div>
          <div className='font-mono font-semibold'>{formatCny(outputCost)}</div>
        </div>
        <div>
          <div className='text-muted-foreground'>缓存写入</div>
          <div className='font-mono font-semibold'>{formatCny(cacheWriteCost)}</div>
        </div>
      </div>

      <div className='flex flex-wrap items-baseline justify-between gap-2 border-t pt-2'>
        <span className='text-muted-foreground text-xs'>
          合计 {formatTokens(input + output)} token（输入 {formatTokens(input)} / 输出 {formatTokens(output)}）
        </span>
        <span className='text-foreground font-mono text-lg font-semibold'>
          {formatCny(total)}
        </span>
      </div>

      <p className='text-muted-foreground/70 text-[10px] leading-4'>
        价格来自本站当前分组价，不是官方价。计算口径：输入 {formatCny(effectiveInputPerM)}/M
        {cost.cachePerM != null ? `（命中缓存 ${formatCny(cost.cachePerM)}/M）` : ''}
        ，输出 {formatCny(cost.outputPerM)}/M。
        不含长上下文阶梯价、工具调用、图片/音频 token；实际以请求日志为准。
        {contextLength
          ? ` 单次请求上下文上限 ${formatTokens(contextLength / 1_000_000)}；上面算的是累计用量，可以拆成多次请求，不受这个上限限制。`
          : ''}
      </p>
    </div>
  )
}