import { cjk } from '@streamdown/cjk'
import { code } from '@streamdown/code'
import { createMathPlugin } from '@streamdown/math'
import { mermaid } from '@streamdown/mermaid'
import 'katex/dist/katex.min.css'

import { useMemo } from 'react'
import { Streamdown } from 'streamdown'

import { cn } from '@/lib/utils'

interface MarkdownProps {
  /** Kept for callers that resolve relative links; Streamdown hardens external links itself. */
  baseUrl?: string
  breaks?: boolean
  children: string
  className?: string
}

/**
 * ZCode 参照：packages/ui/src/components/ai-elements/message.tsx
 * 使用 Streamdown + @streamdown/code/math/cjk 替换原先 marked + DOMPurify 全量 DOM 替换。
 * 代码块自带 Shiki 高亮、复制、下载、行号与表格复制控件。
 */
const ZH_TRANSLATIONS = {
  copyCode: '复制代码',
  downloadFile: '下载文件',
  copyTable: '复制表格',
  copyTableAsMarkdown: '复制为 Markdown',
  copyTableAsCsv: '复制为 CSV',
  copyTableAsTsv: '复制为 TSV',
  downloadTable: '下载表格',
  downloadTableAsCsv: '下载为 CSV',
  downloadTableAsMarkdown: '下载为 Markdown',
  copied: '已复制',
  close: '关闭',
  openExternalLink: '打开外部链接？',
  externalLinkWarning: '你即将离开本站访问外部网站。',
  copyLink: '复制链接',
  openLink: '打开链接',
  downloadDiagram: '下载图表',
  downloadDiagramAsSvg: '下载为 SVG',
  downloadDiagramAsPng: '下载为 PNG',
  mermaidAriaLabel: 'Mermaid 图表',
  errorMermaid: 'Mermaid 图表渲染失败',
  zoomIn: '放大',
  zoomOut: '缩小',
  resetView: '重置缩放',
  viewFullscreen: '全屏查看',
  exitFullscreen: '退出全屏',
}

const STREAMDOWN_PLUGINS = {
  cjk,
  code,
  math: createMathPlugin({ singleDollarTextMath: true }),
  mermaid,
}

/** Streamdown 没有 breaks 开关；需要软换行时把单换行转成 CommonMark 硬换行（跳过代码围栏）。 */
function applySoftBreaks(source: string): string {
  const lines = source.split('\n')
  let inFence = false
  const out: string[] = []
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]
    if (/^\s*(```|~~~)/.test(line)) inFence = !inFence
    const next = lines[i + 1]
    const isBlank = line.trim() === ''
    const nextBlank = next === undefined || next.trim() === ''
    if (
      !inFence &&
      !isBlank &&
      !nextBlank &&
      !/^\s*(```|~~~)/.test(next ?? '') &&
      !/^\s*(#{1,6}\s|>|[-*+]\s|\d+[.)]\s|\|)/.test(line)
    ) {
      out.push(`${line}  `)
    } else {
      out.push(line)
    }
  }
  return out.join('\n')
}

/**
 * ZCode message.tsx 会兼容模型常见的 LaTeX 定界符；Streamdown math 只识别 $ / $$。
 * 把代码围栏外的 \(...\) 与 \[...\] 规整成 $...$ / $$...$$，避免公式原样漏出。
 */
function normalizeMathDelimiters(source: string): string {
  const parts = source.split(/(```[\s\S]*?(?:```|$)|~~~[\s\S]*?(?:~~~|$))/g)
  return parts
    .map((part, index) => {
      if (index % 2 === 1) return part
      return part
        .replace(/\\\[([\s\S]+?)\\\]/g, (_m, body: string) => `$$${body}$$`)
        .replace(/\\\(([\s\S]+?)\\\)/g, (_m, body: string) => `$${body}$`)
    })
    .join('')
}

export function Markdown(props: MarkdownProps) {
  const content = useMemo(() => {
    const normalized = normalizeMathDelimiters(props.children)
    return props.breaks ? applySoftBreaks(normalized) : normalized
  }, [props.breaks, props.children])

  return (
    <Streamdown
      className={cn('astra-streamdown max-w-none', props.className)}
      plugins={STREAMDOWN_PLUGINS}
      controls={{ code: { copy: true, download: true }, table: { copy: true } }}
      translations={ZH_TRANSLATIONS}
      lineNumbers
    >
      {content}
    </Streamdown>
  )
}
