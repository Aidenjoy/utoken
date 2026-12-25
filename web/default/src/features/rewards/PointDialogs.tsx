import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, Mail, RotateCcw } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import {
  type CanvasPanel,
  type Category,
  defaultOrder,
  formatPoints,
  usePointLabels,
} from './canvas-api'

// 仅展示管理员提供的联系方式，图片服务不可用时仍保留邮箱。
export function SupportDialog({
  support,
  onClose,
}: {
  support: CanvasPanel['support']
  onClose: () => void
}) {
  const { t } = useTranslation()
  const [failed, setFailed] = useState(false)
  let guidance = t('No support contact available')
  if (support.email) guidance = t('Email our support team')
  if (support.qr_url && !failed) guidance = t('Scan to contact support')
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <DialogContent className='sm:max-w-sm'>
        <DialogHeader className='items-center'>
          <DialogTitle>{t('Contact support')}</DialogTitle>
          <DialogDescription>{guidance}</DialogDescription>
        </DialogHeader>
        {support.qr_url &&
          (failed ? (
            <p role='alert' className='text-center text-sm'>
              {t('Could not load QR code')}
            </p>
          ) : (
            <img
              src={support.qr_url}
              referrerPolicy='no-referrer'
              alt={t('Support QR code')}
              onError={() => setFailed(true)}
              className='mx-auto size-52 max-w-full rounded-lg border bg-white object-contain p-2'
            />
          ))}
        {support.email && (
          <a
            className='text-primary mx-auto flex max-w-full items-center gap-2 text-sm break-all hover:underline'
            href={`mailto:${encodeURIComponent(support.email).replace('%40', '@')}`}
          >
            <Mail className='size-4 shrink-0' />
            {support.email}
          </a>
        )}
      </DialogContent>
    </Dialog>
  )
}

// 每次打开从账户快照开始编辑，保存成功才刷新后续任务的消费顺序。
export function OrderDialog({
  panel,
  onClose,
}: {
  panel: CanvasPanel
  onClose: () => void
}) {
  const { t } = useTranslation()
  const names = usePointLabels()
  const client = useQueryClient()
  const uid = useAuthStore((s) => s.auth.user?.id)
  // 旧账户只保存三项，也允许用户在首次收到人工积分前设置它的扣费位置。
  const [order, setOrder] = useState<Category[]>(() =>
    panel.order.includes('admin') ? panel.order : [...panel.order, 'admin']
  )
  const [editing, edit] = useState(false)
  const notes = {
    free: t(
      'Daily points expire at midnight. Registration points expire separately.'
    ),
    member: t('Membership points expire 31 days after each grant.'),
    recharge: t('Each top-up has its own expiry date.'),
    admin: t(
      'Points use the free rate and expire on the date set by the admin, if any.'
    ),
  }
  const save = useMutation({
    mutationFn: async () => {
      const { data } = await api.put(
        '/api/canvas/points/order',
        { order },
        {
          headers: { 'X-Operation': '1' },
          timeout: 8000,
          skipErrorHandler: true,
          skipBusinessError: true,
        }
      )
      if (!data.success) throw new Error(data.message)
    },
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: ['canvas', uid] })
      toast.success(t('Saved'))
      onClose()
    },
  })
  function move(index: number, offset: number) {
    const next = [...order]
    next.splice(index + offset, 0, ...next.splice(index, 1))
    setOrder(next)
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !save.isPending) onClose()
      }}
    >
      <DialogContent className='max-h-[90dvh] overflow-y-auto sm:max-w-lg'>
        <DialogHeader>
          <div className='flex flex-wrap items-center justify-between gap-1 pe-7'>
            <DialogTitle>{t('Point usage order')}</DialogTitle>
            <Button
              variant='ghost'
              size='sm'
              disabled={save.isPending}
              onClick={() => {
                setOrder([...defaultOrder])
                edit(true)
              }}
            >
              <RotateCcw />
              {t('Restore default order')}
            </Button>
          </div>
          <DialogDescription>
            {t(
              'Choose which points to spend first. Each category uses its earliest expiring points first. Changes only affect new tasks.'
            )}
          </DialogDescription>
        </DialogHeader>
        <ol className='divide-y' aria-live='polite'>
          {order.map((category, i) => (
            <li key={category} className='flex items-center gap-3 py-4'>
              <span className='text-muted-foreground text-sm tabular-nums'>
                {i + 1}
              </span>
              <div className='min-w-0 flex-1 space-y-1'>
                <div className='flex flex-wrap justify-between gap-1 text-sm font-medium'>
                  <span>{names[category]}</span>
                  <strong className='break-all tabular-nums'>
                    {formatPoints(panel.balance[category])}
                  </strong>
                </div>
                <p className='text-muted-foreground text-xs leading-relaxed'>
                  {notes[category]}
                </p>
              </div>
              {editing && (
                <div className='flex gap-1'>
                  <Button
                    size='icon'
                    variant='outline'
                    aria-label={`${t('Move up')} ${names[category]}`}
                    disabled={!i || save.isPending}
                    onClick={() => move(i, -1)}
                  >
                    <ArrowUp />
                  </Button>
                  <Button
                    size='icon'
                    variant='outline'
                    aria-label={`${t('Move down')} ${names[category]}`}
                    disabled={i === order.length - 1 || save.isPending}
                    onClick={() => move(i, 1)}
                  >
                    <ArrowDown />
                  </Button>
                </div>
              )}
            </li>
          ))}
        </ol>
        {save.isError && (
          <p role='alert' className='text-destructive text-sm'>
            {t('Could not save order. Try again.')}
          </p>
        )}
        <DialogFooter>
          <Button variant='outline' disabled={save.isPending} onClick={onClose}>
            {t('Cancel')}
          </Button>
          {editing ? (
            <Button disabled={save.isPending} onClick={() => save.mutate()}>
              {t('Save')}
            </Button>
          ) : (
            <Button onClick={() => edit(true)}>{t('Adjust order')}</Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
