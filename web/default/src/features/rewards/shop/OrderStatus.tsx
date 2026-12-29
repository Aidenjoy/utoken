import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { CircleCheck, RefreshCw } from 'lucide-react'
import { QRCodeSVG } from 'qrcode.react'
import { useEffect, useRef, useState } from 'react'
import { Trans, useTranslation } from 'react-i18next'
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
import { readBusiness } from '@/lib/operation-client'

import { type CanvasPanel, formatPoints } from '../canvas-api'
import { SupportDialog } from '../PointDialogs'
import { type Offer, type Order, yuan, shopBase, shopPost } from './api'
import { cashierWindow } from './payment'
import { clearPending, type Pending, type Review, syncReview } from './pending'
import { UpgradeSummary, MethodLabel } from './PurchaseConfirm'

type OrderProps = {
  uid: number
  target?: number
  username?: string
  reference: Pending | Review
  panel?: CanvasPanel
  offers?: Offer[]
  busy: boolean
  error: string
  onRetry: () => void
  onClose: () => void
}

// 本地时钟只驱动显示及截止复查。最终状态始终以本人查单结果为准。
function useCountdown(
  order: Order | undefined,
  updatedAt: number,
  refresh: () => void
): number {
  const [now, setNow] = useState(Date.now)
  const end =
    order?.status === 'pending'
      ? updatedAt + 1000 * (order.expires_at - order.server_time)
      : 0
  const remaining = Math.max(
    0,
    Math.ceil((end - Math.max(now, updatedAt)) / 1000)
  )
  const ticking = remaining > 0
  useEffect(() => {
    if (!ticking) return
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [ticking])
  useEffect(() => {
    if (end > updatedAt && !ticking) refresh()
  }, [end, ticking, updatedAt, refresh])
  return remaining
}

function timerText(seconds: number): string {
  return [
    Math.floor(seconds / 3600),
    Math.floor((seconds % 3600) / 60),
    seconds % 60,
  ]
    .map((value) => String(value).padStart(2, '0'))
    .join(':')
}

// 仅在服务端有效期内显示付款码或返回原收银台。关闭弹窗只停止查单，不取消订单。
export function OrderStatus(props: OrderProps) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [support, setSupport] = useState(false)

  const { reference } = props
  const uid =
    props.target === undefined ? props.uid : `${props.uid}:for:${props.target}`
  const orderId = reference.orderId
  const pending = 'key' in reference ? reference : undefined
  const queryKey = ['canvas-order', uid, orderId] as const
  const query = useQuery({
    queryKey,
    enabled: !!orderId,
    queryFn: ({ signal }) =>
      readBusiness<Order>(`${shopBase(props.target)}orders/${orderId}`, {
        signal,
        timeout: 8000,
        skipErrorHandler: true,
        skipBusinessError: true,
      }),
    retry: false,
    gcTime: 0,
    refetchInterval: ({ state }) => {
      if (state.fetchStatus !== 'idle' || state.error) return false
      if (
        state.data?.status === 'pending' &&
        state.data.server_time < state.data.expires_at
      ) {
        return 3000
      }
      if (state.data?.status === 'paid' && state.dataUpdateCount < 20) {
        return 3000
      }
      return false
    },
  })
  const cancel = useMutation({
    mutationFn: () =>
      shopPost<Order>(
        `orders/${orderId}/cancel`,
        {},
        undefined,
        undefined,
        props.target
      ),
    onSuccess: async (result) => {
      // 取消接口已返回最新订单。先中止在途查单，避免晚到的待付款快照覆盖终态。
      await client.cancelQueries({ queryKey, exact: true })
      client.setQueryData(queryKey, result)
    },
    onError: async () => {
      toast.error(t('Cancellation failed. Refresh the order status.'))
      // 请求失败时关单结果未知，重新查单结束前不能恢复付款入口。
      await query.refetch()
    },
  })
  const order = query.data
  const status = order?.status
  const busy = props.busy || cancel.isPending
  const { refetch } = query
  const remaining = useCountdown(order, query.dataUpdatedAt, refetch)
  const done =
    status === 'fulfilled' ||
    status === 'cancelled' ||
    status === 'expired' ||
    status === 'failed'
  const refreshed = useRef(false)
  useEffect(() => {
    if (!order || order.order_id !== orderId) return
    if (status === 'review') {
      if (syncReview(uid, order) && pending) clearPending(uid, pending.key)
      return
    }
    if (!done || status === 'expired') return
    if (pending) clearPending(uid, pending.key)
    else syncReview(uid, order)
    if (status === 'fulfilled' && !refreshed.current) {
      refreshed.current = true
      void client.invalidateQueries({ queryKey: ['canvas', props.uid] })
      if (props.target) {
        void client.invalidateQueries({ queryKey: ['operation', props.uid] })
      }
      void client.invalidateQueries({ queryKey: ['rewards', props.uid] })
    }
  }, [
    client,
    uid,
    pending,
    order,
    orderId,
    status,
    done,
    props.target,
    props.uid,
  ])

  const method = order?.method ?? pending?.checkout.method
  const amount = order?.quote.payable_cents ?? pending?.checkout.payable_cents
  const testQuota = method === 'test' && amount === 0
  const titles = {
    pending: t('Awaiting payment'),
    paid: testQuota
      ? t('Processing...')
      : t('Payment received, processing order'),
    fulfilled: testQuota ? t('Test quota granted') : t('Payment successful'),
    review: t('Payment under review'),
    expired: t('Payment window expired'),
    failed: t('Payment failed'),
    cancelled: t('Order cancelled'),
  }
  const close = () => {
    if (busy) return
    if (status === 'expired' && order) {
      if (pending) clearPending(uid, pending.key)
      else syncReview(uid, order)
    }
    props.onClose()
  }
  // 查单失败时 React Query 会保留上次的数据。旧快照只能用于核对商品和金额。
  const payable =
    status === 'pending' && remaining > 0 && !query.isError && !cancel.isPending
  const cashier =
    payable && pending && orderId && !order?.qr_code
      ? cashierWindow(orderId)
      : undefined
  const offer = order?.quote.offer
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) close()
      }}
    >
      <DialogContent
        showCloseButton={!busy}
        className='max-h-[90dvh] overflow-y-auto sm:max-w-md'
      >
        <DialogHeader>
          <DialogTitle
            className='flex items-center gap-2 pe-6 leading-snug wrap-anywhere'
            aria-live='polite'
          >
            {status === 'fulfilled' && (
              <CircleCheck className='size-5 shrink-0 text-emerald-600' />
            )}
            {status && (status !== 'pending' || payable)
              ? titles[status]
              : t('Order status')}{' '}
            {props.username && ` · ${props.username}`}
          </DialogTitle>
          <DialogDescription className='break-all'>
            {orderId
              ? `${t('Order number')} · ${orderId}`
              : t(
                  'Order not confirmed. Retry only this request to avoid duplicate orders.'
                )}
          </DialogDescription>
        </DialogHeader>
        {orderId &&
          (query.isPending ||
            cancel.isPending ||
            (status === 'pending' && remaining === 0 && query.isFetching)) && (
            <p role='status'>{t('Checking order…')}</p>
          )}
        {orderId && query.isError && !cancel.isPending && (
          <p role='alert' className='text-destructive'>
            {testQuota
              ? t('Could not check the order. Refresh to retry.')
              : t('Could not check the order. Refresh before paying again.')}
          </p>
        )}
        {method && amount !== undefined && (
          <p className='flex flex-wrap items-baseline justify-between gap-2 [overflow-wrap:anywhere]'>
            <span>
              {offer?.name ?? pending?.checkout.id} ·{' '}
              {testQuota ? t('Test quota') : <MethodLabel method={method} />}
            </span>
            <strong className='text-xl tabular-nums'>{yuan(amount)}</strong>
          </p>
        )}
        {payable && order?.qr_code && (
          <>
            <div className='mx-auto bg-white p-3'>
              <QRCodeSVG
                value={order.qr_code}
                title={t('Scan to pay')}
                size={180}
              />
            </div>
            <p className='border-y py-3 text-center leading-relaxed wrap-anywhere whitespace-pre-line'>
              <Trans
                i18nKey='Scan with <method/> to pay. The QR code expires in <time/>.'
                components={{
                  method: <MethodLabel method={order.method} />,
                  time: (
                    <strong className='text-lg whitespace-nowrap tabular-nums'>
                      {timerText(remaining)}
                    </strong>
                  ),
                }}
              />
            </p>
            <p className='text-muted-foreground'>
              {t(
                'Closing this window does not cancel the order. If already paid, refresh the status instead.'
              )}
            </p>
          </>
        )}
        {payable && !order?.qr_code && (
          <>
            <p className='flex flex-wrap items-center justify-between gap-2 border-y py-3'>
              {t('Time left to pay')}{' '}
              <strong className='text-lg tabular-nums'>
                {timerText(remaining)}
              </strong>
            </p>
            {!props.error && (
              <p role='status' className='text-muted-foreground'>
                {cashier
                  ? t(
                      'Complete payment at the cashier. Closing this window does not cancel the order. If already paid, refresh the status instead.'
                    )
                  : t(
                      'Use the original payment tab. If you closed it without paying, wait for this order to expire before ordering again. If you already paid, refresh the status.'
                    )}
              </p>
            )}
          </>
        )}
        {(status === 'review' || status === 'expired') && (
          <p>
            {t(
              'If charged, do not pay again. Contact support with the order number.'
            )}
          </p>
        )}
        {status === 'paid' && !testQuota && (
          <p>
            {t(
              'Your payment has been received. Please check the result later. Do not pay again.'
            )}
          </p>
        )}
        {status === 'fulfilled' && offer && (
          <>
            {order.upgrade_result && (
              <UpgradeSummary
                final
                testQuota={testQuota}
                previousName={
                  props.offers?.find(
                    (item) =>
                      item.id === order.upgrade_result?.from_plan_id &&
                      item.cycle === offer.cycle
                  )?.name
                }
                detail={order.upgrade_result}
                unitRatio={order.upgrade_unit_ratio}
                offer={offer}
              />
            )}
            {!offer.upgrade && (
              <p>
                {t('{{points}} points credited', {
                  points: formatPoints(
                    offer.kind === 'pack'
                      ? offer.total_points
                      : offer.period_points
                  ),
                })}
              </p>
            )}
            {!props.target && (
              <Link
                to='/rewards'
                search={{ tab: 'points' }}
                className='text-primary underline underline-offset-4'
              >
                {t('Points details')}
              </Link>
            )}
          </>
        )}
        {props.error && !done && (
          <p role='alert' className='text-destructive'>
            {props.error}
          </p>
        )}
        {props.panel && (!done || status === 'expired') && (
          <Button
            variant='link'
            className='w-fit px-0 max-sm:min-h-11'
            onClick={() => setSupport(true)}
          >
            {t('Contact support')}
          </Button>
        )}
        {support && props.panel && (
          <SupportDialog
            support={props.panel.support}
            onClose={() => setSupport(false)}
          />
        )}
        <DialogFooter className='max-sm:*:min-h-11 sm:flex-wrap'>
          <Button variant='outline' onClick={close} disabled={busy}>
            {t('Close')}
          </Button>
          {orderId && status !== 'fulfilled' && (
            <Button
              variant={
                payable && !order?.qr_code && !cashier ? 'default' : 'outline'
              }
              disabled={busy || query.isFetching}
              onClick={() => void refetch({ cancelRefetch: false })}
            >
              <RefreshCw className={query.isFetching ? 'animate-spin' : ''} />
              {t('Refresh status')}
            </Button>
          )}
          {payable && order?.can_cancel && (
            <Button
              variant='outline'
              disabled={busy}
              onClick={() => {
                if (window.confirm(t('Cancel this order?'))) cancel.mutate()
              }}
            >
              {t('Cancel order')}
            </Button>
          )}
          {cashier && (
            <Button disabled={busy} onClick={() => cashier.focus()}>
              {t('Return to cashier')}
            </Button>
          )}
          {pending && !orderId && (
            <Button disabled={busy} onClick={props.onRetry}>
              {t('Retry original order')}
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
