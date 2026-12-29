import { Brain, ChevronDown } from 'lucide-react'

/**
 * ZCode 参照：packages/ui/src/components/ai-elements/reasoning.tsx
 * 折叠式思考过程卡片，流式生成时显示状态，展开后按原样保留换行。
 */
export function ReasoningBlock({ text, streaming }: { text: string; streaming?: boolean }) {
  return (
    <details className='group border-border bg-background mb-3 rounded-lg border px-3 py-2 text-ui-caption text-foreground-subtle'>
      <summary className='text-foreground-subtle hover:text-foreground flex cursor-pointer list-none items-center gap-1.5 font-medium select-none [&::-webkit-details-marker]:hidden'>
        <Brain className='size-3.5 shrink-0' />
        <span>{streaming ? '正在思考…' : `思考过程 · ${text.length} 字`}</span>
        <ChevronDown className='text-foreground-subtlest ml-auto size-3.5 shrink-0 transition-transform group-open:rotate-180' />
      </summary>
      <div className='text-foreground-subtle mt-2 max-h-72 overflow-y-auto leading-relaxed break-words whitespace-pre-wrap'>
        {text}
      </div>
    </details>
  )
}
