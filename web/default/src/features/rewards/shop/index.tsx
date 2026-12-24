import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ReceiptText } from 'lucide-react'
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
    <main
      key={uid}
      className='bg-muted/40 h-full w-full min-w-0 overflow-y-auto [--radius:0.625rem]'
    >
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

  // 渲染和选购共用限制。老版会员缺少等级时，仍须获得服务端的升档许可。
  function blockedReason(offer: Offer): string | undefined {
    if (!member || offer.off_sale) return t('Unavailable for purchase')
    if (member.status === 'active' && offer.kind === 'plan') {
      if (offer.cycle !== member.cycle) {
        return t(
          'Upgrades are only available within your current billing cycle.'
        )
      }
      if (offer.id === member.plan_id) return t('Current plan')
      if (
        member.rank != null &&
        offer.rank != null &&
        offer.rank <= member.rank
      ) {
        return t('Only higher membership tiers are available for upgrade.')
      }
      if (!offer.upgrade) return offer.reason || t('Unavailable for purchase')
    }
    if (!offer.purchasable) return offer.reason || t('Unavailable for purchase')
    return undefined
  }

  // 仅允许从当前登录用户最新的在售目录进入报价。
  function select(offer: Offer) {
    if (
      !shop.data?.items.includes(offer) ||
      blockedReason(offer) !== undefined
    ) {
      return
    }
    checkout.select({
      id: offer.id,
      kind: offer.kind,
      cycle: offer.cycle,
      revision: shop.data.revision,
    })
  }

  const cycles = {
    year: t('Annual plan'),
    quarter: t('Quarterly plan'),
    month: t('Monthly plan'),
    none: '',
  }
  const failed = panel.isError || shop.isError
  return (
    <div className='@container mx-auto w-full max-w-[95rem] space-y-5 px-4 py-5 sm:p-6 xl:p-8'>
      <header className='flex flex-wrap items-center justify-between gap-3'>
        <h1 className='text-xl font-semibold tracking-tight sm:text-2xl'>
          {tab === 'shop' ? t('Points store') : t('Join membership')}
        </h1>
        <div className='flex min-w-0 flex-wrap items-center gap-3 text-sm'>
          {pending && (
            <Button variant='outline' onClick={() => checkout.reopen(pending)}>
              <ReceiptText aria-hidden />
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
            className='text-muted-foreground hover:text-foreground focus-visible:ring-ring inline-flex min-h-10 items-center rounded-sm outline-none hover:underline focus-visible:ring-2'
            to='/rewards'
            search={{ tab: 'points' }}
          >
            {t('Points details')}
          </Link>
        </div>
      </header>
      {tab === 'plans' && member?.status === 'active' && (
        <div className='bg-card flex flex-wrap items-center gap-x-4 gap-y-1 rounded-xl border px-4 py-3 text-sm wrap-anywhere'>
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
        <OfferCatalog
          member={member}
          tab={tab}
          items={shop.data.items}
          blockedReason={blockedReason}
          onSelect={select}
        />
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
