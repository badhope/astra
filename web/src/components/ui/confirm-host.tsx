import { useEffect, useState } from 'react'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'

export type ConfirmActionOptions = {
  title: string
  description?: string
  confirmLabel?: string
  cancelLabel?: string
  /** 默认危险操作样式；传 false 用作普通确认。 */
  destructive?: boolean
}

type Pending = ConfirmActionOptions & { resolve: (ok: boolean) => void }

let listener: ((pending: Pending | null) => void) | null = null

/** 应用内确认框（替代 window.confirm），由 ConfirmHost 统一渲染。 */
export function confirmAction(options: ConfirmActionOptions): Promise<boolean> {
  return new Promise((resolve) => {
    if (!listener) {
      const ok = typeof window !== 'undefined' ? window.confirm(options.description || options.title) : false
      resolve(ok)
      return
    }
    listener({ ...options, resolve })
  })
}

export function ConfirmHost() {
  const [pending, setPending] = useState<Pending | null>(null)

  useEffect(() => {
    listener = setPending
    return () => {
      listener = null
    }
  }, [])

  const close = (ok: boolean) => {
    pending?.resolve(ok)
    setPending(null)
  }

  const destructive = pending?.destructive !== false

  return (
    <Dialog
      open={!!pending}
      onOpenChange={(open) => {
        if (!open) close(false)
      }}
    >
      <DialogContent className='sm:max-w-[400px]'>
        <DialogHeader>
          <DialogTitle className='text-ui-lg font-semibold'>{pending?.title}</DialogTitle>
          {pending?.description ? (
            <DialogDescription className='text-ui-caption text-foreground-subtle whitespace-pre-wrap'>
              {pending.description}
            </DialogDescription>
          ) : null}
        </DialogHeader>
        <DialogFooter className='mt-2'>
          <Button type='button' variant='outline' onClick={() => close(false)}>
            {pending?.cancelLabel || '取消'}
          </Button>
          <Button
            type='button'
            className={destructive ? 'bg-destructive hover:bg-destructive/90 text-white' : ''}
            onClick={() => close(true)}
          >
            {pending?.confirmLabel || '确认'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
