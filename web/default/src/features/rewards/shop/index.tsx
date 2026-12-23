import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ReceiptText } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { readBusiness } from '@/lib/operation-client'
import { useAuthStore } from '@/stores/auth-store'

import { canvasTime, useCanvasPanel } from '../canvas-api'
import type { Catalog, Offer } from './api'
import { OfferCatalog } from './Catalog'
import { OrderStatus } from './OrderStatus'
import type { ShopTab } from './pending'
import { PurchaseConfirm } from './PurchaseConfirm'
import { useCheckout } from './use-checkout'

// 切换身份时销毁本页报价和支付状态，避免旧账户的表单或单号复用。
export function CanvasShop(props: { tab: ShopTab }) {
  const uid = useAuthStore((s) => s.auth.user?.id)
  return uid ? (
    <main key={uid} className='h-full w-full min-w-0 overflow-y-auto'>
      <AccountShop uid={uid} tab={props.tab} />
    </main>
  ) : null
}

function AccountShop({ uid, tab }: { uid: number; tab: ShopTab }) {
  const { t } = useTranslation()
  const panel = useCanvasPanel()
  const member = panel.data?.membership
  const checkout = useCheckout(uid)
  const pending = checkout.pending
  const [hint, setHint] = useState<{ text: string }>()
  const shop = useQuery({
    queryKey: ['canvas', uid, 'shop'],
    retry: false,
    refetchOnWindowFocus: true,
    queryFn: ({ signal }) =>
      readBusiness<Catalog>('/api/canvas/shop', {
        signal,
        timeout: 8000,
        skipErrorHandler: true,
        skipBusinessError: true,
      }),
  })

  useEffect(() => {
    if (!hint) return
    const timer = window.setTimeout(() => setHint(undefined), 3000)
    return () => window.clearTimeout(timer)
  }, [hint])

  function select(offer: Offer) {
    if (!offer.purchasable) {
      setHint({ text: offer.reason || t('Unavailable for purchase') })
      return
    }
    if (shop.data) {
      checkout.select({
        id: offer.id,
        kind: offer.kind,
        cycle: offer.cycle,
        revision: shop.data.revision,
      })
    }
  }

  const cycles = {
    year: t('Annual plan'),
    quarter: t('Quarterly plan'),
    month: t('Monthly plan'),
    none: '',
  }
  const failed = panel.isError || shop.isError
  return (
    <div className='@container mx-auto w-full max-w-[100rem] space-y-5 px-4 py-6 sm:px-6 xl:p-8'>
      <header className='flex flex-wrap items-center justify-between gap-3'>
        <h1 className='text-2xl font-bold tracking-tight'>
          {tab === 'shop' ? t('Points store') : t('Join membership')}
        </h1>
        <div className='flex min-w-0 flex-wrap items-center gap-3 text-sm'>
          {pending && (
            <Button variant='outline' onClick={() => checkout.reopen(pending)}>
              <ReceiptText />
              {t('Order status')}
            </Button>
          )}
          {checkout.reviews.map((review) => (
            <Button
              key={review.orderId}
              variant='outline'
              className='h-auto min-h-11 max-w-full whitespace-normal sm:min-h-8'
              onClick={() => checkout.reopen(review)}
            >
              <ReceiptText aria-hidden />
              {t('Payment under review')} · {review.orderId}
            </Button>
          ))}
          <Link
            className='text-muted-foreground hover:text-foreground hover:underline'
            to='/rewards'
            search={{ tab: 'points' }}
          >
            {t('Points details')}
          </Link>
        </div>
      </header>
      {tab === 'plans' && member?.status === 'active' && (
        <div className='flex flex-wrap items-center gap-x-4 gap-y-1 border-b pb-4 text-sm [overflow-wrap:anywhere]'>
          <strong>
            {member.name} · {cycles[member.cycle]}
          </strong>
          <span>
            {t('Valid until {{date}}', { date: canvasTime(member.expires_at) })}
          </span>
          <span className='text-muted-foreground'>
            {member.auto_renew
              ? t(
                  'Automatic renewal is active. The payment provider does not support online cancellation.'
                )
              : t('Auto-renewal off')}
          </span>
        </div>
      )}
      {checkout.error && !checkout.selection && !checkout.order && (
        <p className='text-destructive' role='alert'>
          {checkout.error}
        </p>
      )}
      {failed && (
        <div className='flex flex-wrap items-center gap-3 text-sm' role='alert'>
          {t('Unable to load the current offers.')}
          <Button
            variant='outline'
            onClick={() => {
              void panel.refetch()
              void shop.refetch()
            }}
          >
            {t('Retry')}
          </Button>
        </div>
      )}
      {!failed && (!shop.data || !member) && (
        <p role='status'>{t('Loading...')}</p>
      )}
      {!failed && member && shop.data && (
        <OfferCatalog tab={tab} items={shop.data.items} onSelect={select} />
      )}
      {hint && (
        <div
          role='status'
          className='bg-foreground text-background pointer-events-none fixed top-1/2 left-1/2 z-50 w-max max-w-[90vw] -translate-x-1/2 -translate-y-1/2 rounded-lg px-5 py-3 text-center text-sm [overflow-wrap:anywhere] shadow-md'
        >
          {hint.text}
        </div>
      )}
      {checkout.selection && (
        <PurchaseConfirm
          uid={uid}
          member={member}
          selection={checkout.selection}
          busy={checkout.busy}
          error={checkout.error}
          onSubmit={checkout.confirm}
          onClose={checkout.closeQuote}
        />
      )}
      {checkout.order && (
        <OrderStatus
          uid={uid}
          panel={panel.data}
          offers={shop.data?.items}
          reference={checkout.order}
          busy={checkout.busy}
          error={checkout.error}
          onRetry={checkout.retry}
          onClose={checkout.closeOrder}
        />
      )}
    </div>
  )
}
