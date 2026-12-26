import { Check, Copy } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { copyToClipboard } from '@/lib/copy-to-clipboard'

type ManualCopyDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  title?: string
  description?: string
  value: string
  onCopied?: () => void
}

export function ManualCopyDialog({
  open,
  onOpenChange,
  title = '手动复制',
  description = '浏览器阻止了自动复制。内容已选中，请按 Ctrl/⌘ + C 复制。',
  value,
  onCopied,
}: ManualCopyDialogProps) {
  const ref = useRef<HTMLTextAreaElement | null>(null)
  const [copied, setCopied] = useState(false)

  useEffect(() => {
    if (!open) return
    setCopied(false)
    const timer = window.setTimeout(() => {
      ref.current?.focus()
      ref.current?.select()
    }, 80)
    return () => window.clearTimeout(timer)
  }, [open, value])

  const handleCopy = async () => {
    const ok = await copyToClipboard(value)
    if (ok) {
      setCopied(true)
      onCopied?.()
      window.setTimeout(() => setCopied(false), 1600)
      return
    }
    ref.current?.focus()
    ref.current?.select()
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className='gap-0 overflow-hidden rounded-3xl p-0 sm:max-w-lg'>
        <DialogHeader className='border-b border-border px-5 py-4'>
          <DialogTitle className='text-base font-semibold'>{title}</DialogTitle>
          <DialogDescription className='text-xs leading-relaxed'>{description}</DialogDescription>
        </DialogHeader>
        <div className='px-5 py-4'>
          <textarea
            ref={ref}
            readOnly
            value={value}
            rows={Math.min(10, Math.max(4, value.split('\n').length + 1))}
            className='w-full resize-none rounded-2xl border border-border bg-muted/40 px-3 py-2.5 font-mono text-xs leading-relaxed text-foreground outline-none focus:border-primary/50'
            onFocus={(e) => e.currentTarget.select()}
          />
        </div>
        <DialogFooter className='border-t border-border bg-muted/20 px-5 py-3.5'>
          <Button type='button' variant='outline' className='rounded-xl' onClick={() => onOpenChange(false)}>
            关闭
          </Button>
          <Button type='button' className='rounded-xl' onClick={() => void handleCopy()}>
            {copied ? <Check className='h-4 w-4' /> : <Copy className='h-4 w-4' />}
            {copied ? '已复制' : '再复制一次'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
