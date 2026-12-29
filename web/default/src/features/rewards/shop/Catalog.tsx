import { Check, LockKeyhole } from 'lucide-react'
import { useEffect, useState } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

import { type CanvasMembership, formatPoints } from '../canvas-api'
import { type Offer, monthlyPrice, pointPrice, yuan, validity } from './api'
import type { ShopTab } from './pending'

type CatalogProps = {
  canRenew?: boolean
  tab: ShopTab
  member?: CanvasMembership
  items: Offer[]
  blockedReason: (offer: Offer) => string | undefined
  onSelect: (offer: Offer) => void
}

// 折月价、续价与实际扣款分开列示。权益留空时不推断商业白名单。
function PlanBenefits({ offer }: { offer: Offer }) {
  const { t } = useTranslation()
  return (
    <>
      <div className='text-muted-foreground space-y-1 text-sm'>
        {!offer.test_quota && (
          <p>
            {t('Monthly equivalent {{price}}', {
              price: monthlyPrice(offer),
            })}
          </p>
        )}
        {!offer.test_quota && (
          <p>
            {offer.renew_cents === null
              ? t('One-time payment')
              : t('Renewal price {{price}}', {
                  price: yuan(offer.renew_cents),
                })}
          </p>
        )}
        <p>
          {t('Reference price per point {{price}}', {
            price: pointPrice(offer),
          })}
        </p>
      </div>
      <div className='border-t pt-3 text-sm'>
        <p className='font-medium'>
          {t('{{points}} points every 31 days', {
            points: formatPoints(offer.period_points),
          })}
        </p>
        <p className='text-muted-foreground mt-1 text-xs'>
          {t('{{periods}} grants · {{points}} points total', {
            periods: offer.periods,
            points: formatPoints(offer.total_points),
          })}
        </p>
      </div>
      <ul className='space-y-1.5 text-sm'>
        {[
          t('{{tasks}} concurrent tasks', { tasks: offer.concurrency }),
          t('{{gb}} GB cloud storage', { gb: offer.storage_gb }),
          `${t('Available models')} · ${offer.models.join('、') || t('Inherit site permissions')}`,
        ].map((label) => (
          <li key={label} className='flex gap-1.5'>
            <Check
              aria-hidden
              className='text-success mt-0.5 size-4 shrink-0'
            />
            {label}
          </li>
        ))}
      </ul>
    </>
  )
}

function OfferGrid(props: CatalogProps) {
  const { t } = useTranslation()
  const plans = props.tab === 'plans'
  const [notice, setNotice] = useState<{ message: string }>()
  // 同档或降档只解释购买限制，不出报价。快速改点另一档时从最后一次提示重新计时。
  useEffect(() => {
    if (!notice) return
    const timer = window.setTimeout(() => setNotice(undefined), 3000)
    return () => window.clearTimeout(timer)
  }, [notice])
  const units = {
    year: t('/year'),
    quarter: t('/quarter'),
    month: t('/month'),
    once: '',
  }
  if (!props.items.length) {
    return (
      <p
        role='status'
        className='bg-card text-muted-foreground rounded-xl border px-4 py-14 text-center text-sm'
      >
        {t('No offers are currently available.')}
      </p>
    )
  }
  return (
    <div
      className={
        plans
          ? 'grid grid-cols-[repeat(auto-fit,minmax(min(100%,13.25rem),1fr))] gap-3'
          : 'grid grid-cols-[repeat(auto-fit,minmax(min(100%,18rem),1fr))] gap-4'
      }
    >
      {props.items.map((offer) => {
        const reason = props.blockedReason(offer)
        const blocked = reason !== undefined
        const current =
          plans &&
          props.member?.status === 'active' &&
          offer.id === props.member.plan_id
        let action = plans ? t('Activate now') : t('Buy now')
        if (offer.upgrade) action = t('Upgrade for the difference')
        if (offer.test_quota) action = t('Grant test quota')
        if (blocked) action = t('Unavailable for purchase')
        if (current) action = t('Current plan')
        return (
          <article
            key={`${offer.id}-${offer.cycle}`}
            className={cn(
              'bg-card text-card-foreground row-span-4 grid min-w-0 grid-rows-subgrid gap-3 rounded-xl border p-4 wrap-anywhere tabular-nums',
              current && 'border-primary/60',
              !blocked &&
                'hover:border-primary/45 focus-within:border-primary transition-colors'
            )}
          >
            <div className='flex flex-wrap items-baseline justify-between gap-x-2 gap-y-1'>
              <h2 className='text-lg font-semibold'>{offer.name}</h2>
              {offer.tag && (
                <span className='text-muted-foreground text-xs font-medium'>
                  {offer.tag}
                </span>
              )}
            </div>
            <div className='space-y-3'>
              {!plans && (
                <div>
                  <p>
                    <strong className='text-3xl font-bold tracking-tight'>
                      {formatPoints(offer.total_points)}
                    </strong>{' '}
                    <span className='text-muted-foreground text-sm'>
                      {t('Points')}
                    </span>
                  </p>
                  {!offer.test_quota && (
                    <p className='text-muted-foreground mt-1 text-sm'>
                      {t('{{paid}} paid + {{bonus}} bonus', {
                        paid: formatPoints(offer.paid_points),
                        bonus: formatPoints(offer.bonus_points),
                      })}
                    </p>
                  )}
                </div>
              )}
              {offer.test_quota ? (
                <p className='font-medium'>{t('No payment required')}</p>
              ) : (
                <div className='flex flex-wrap items-baseline gap-1.5'>
                  <strong
                    className={cn(
                      'font-semibold tracking-tight',
                      plans ? 'text-3xl' : 'text-2xl'
                    )}
                  >
                    {yuan(offer.price_cents)}
                  </strong>
                  <span className='text-muted-foreground text-sm'>
                    {units[offer.cycle]}
                  </span>
                  {offer.saving_cents > 0 && (
                    <>
                      <s className='text-muted-foreground text-sm'>
                        {yuan(offer.original_cents)}
                      </s>
                      <span className='bg-warning/15 rounded-md px-2 py-1 text-xs font-medium'>
                        {t('Save {{amount}}', {
                          amount: yuan(offer.saving_cents),
                        })}
                      </span>
                    </>
                  )}
                </div>
              )}
            </div>
            <div className='space-y-3'>
              {plans ? (
                <PlanBenefits offer={offer} />
              ) : (
                <div className='text-muted-foreground space-y-1 border-t pt-3 text-sm'>
                  <p>
                    {t('Reference price per point {{price}}', {
                      price: pointPrice(offer),
                    })}
                  </p>
                  <p>{validity(offer)}</p>
                </div>
              )}
              {offer.description && (
                <p className='text-sm leading-relaxed whitespace-pre-wrap'>
                  {offer.description}
                </p>
              )}
            </div>
            <div className='flex flex-col justify-end gap-2'>
              {blocked && reason !== action && (
                <p className='text-muted-foreground text-xs leading-relaxed'>
                  {reason}
                </p>
              )}
              <Button
                type='button'
                variant={blocked ? 'secondary' : 'default'}
                aria-disabled={blocked}
                className='disabled:text-muted-foreground h-auto min-h-11 w-full whitespace-normal disabled:opacity-100'
                onClick={() => {
                  if (!blocked) props.onSelect(offer)
                  else if (
                    plans &&
                    props.member?.status === 'active' &&
                    (current || offer.rank <= (props.member.rank ?? 0))
                  ) {
                    setNotice({
                      message: t(
                        'Current plan: {{current}}. You cannot purchase {{target}}.',
                        { current: props.member.name, target: offer.name }
                      ),
                    })
                  } else {
                    toast.info(reason, {
                      duration: 3000,
                      position: 'top-center',
                    })
                  }
                }}
              >
                {blocked && <LockKeyhole aria-hidden className='size-3.5' />}
                {action}
              </Button>
            </div>
          </article>
        )
      })}
      {plans &&
        notice &&
        createPortal(
          <div
            role='status'
            className='bg-foreground text-background pointer-events-none fixed top-1/2 left-1/2 z-50 w-max max-w-[calc(100vw-2rem)] -translate-x-1/2 -translate-y-1/2 rounded-lg px-4 py-3 text-center text-sm font-medium wrap-anywhere shadow-md'
          >
            {notice.message}
          </div>,
          document.body
        )}
    </div>
  )
}

// 相同档位的不同周期各自取目录，绝不借用其他周期或客户端默认价。
export function OfferCatalog(props: CatalogProps) {
  const { t } = useTranslation()
  const [chosen, choose] = useState<Offer['cycle']>()
  const listed = props.items.filter((o) => !o.off_sale)
  if (props.tab === 'shop') {
    const packs = listed.filter((o) => o.kind === 'pack')
    const commonValidity =
      packs.length > 0 && packs.every((o) => validity(o) === validity(packs[0]))
    return (
      <>
        <p className='text-muted-foreground text-sm'>
          {packs[0]?.test_quota
            ? t('General top-up points')
            : t('All models · Added to your recharge balance')}
          {commonValidity && ` · ${validity(packs[0])}`}
        </p>
        <OfferGrid {...props} items={packs} />
        <p className='text-muted-foreground text-sm'>
          {t(
            'Each purchase expires separately. Your membership expiry does not affect these points.'
          )}
        </p>
      </>
    )
  }
  const plans = listed
    .filter((o) => o.kind === 'plan')
    .sort((a, b) => a.rank - b.rank)
  const cycles = (
    [
      ['year', t('Annual plan')],
      ['quarter', t('Quarterly plan')],
      ['month', t('Monthly plan')],
    ] as const
  ).filter(([value]) => plans.some((o) => o.cycle === value))
  // 目录刷新后非会员回到首个在售周期。有效会员不允许跨周期，即使原周期全部下架。
  const active = props.member?.status === 'active'
  const available = cycles.find(([value]) => value === chosen) ?? cycles[0]
  const cycle = active ? props.member?.cycle : available?.[0]
  const offers = plans.filter((o) => o.cycle === cycle)
  return (
    <>
      {!!cycles.length && (
        <div className='flex flex-wrap items-center gap-x-4 gap-y-2'>
          <div
            role='group'
            aria-label={t('Billing cycle')}
            className='bg-card inline-flex max-w-full flex-wrap items-stretch gap-1 rounded-xl border p-1'
          >
            {cycles.map(([value, label]) => {
              const locked = active && value !== cycle
              return (
                <button
                  key={value}
                  type='button'
                  aria-pressed={value === cycle}
                  disabled={locked}
                  className='text-muted-foreground enabled:hover:bg-muted aria-pressed:bg-primary aria-pressed:text-primary-foreground aria-pressed:enabled:hover:bg-primary focus-visible:ring-ring flex min-h-10 min-w-0 flex-auto cursor-pointer items-center justify-center gap-1.5 rounded-lg px-3 py-2 text-sm font-medium wrap-anywhere transition-colors outline-none focus-visible:ring-2 disabled:cursor-not-allowed sm:px-5'
                  onClick={() => {
                    if (!locked) choose(value)
                  }}
                >
                  {locked && (
                    <LockKeyhole aria-hidden className='size-3.5 shrink-0' />
                  )}
                  {label}
                </button>
              )
            })}
          </div>
          {active && (
            <p className='text-muted-foreground text-sm'>
              {t(
                'Upgrades are only available within your current billing cycle.'
              )}
            </p>
          )}
        </div>
      )}
      <OfferGrid {...props} items={offers} />
      {!!offers.length && (
        <p className='text-muted-foreground text-sm leading-relaxed'>
          {offers[0].test_quota
            ? t('Membership points expire 31 days after each grant.')
            : t(
                'Access for {{days}} days. Each grant is valid for 31 days. Monthly equivalents are for comparison only.',
                { days: offers[0].days }
              )}{' '}
          {!offers[0].test_quota &&
            !props.canRenew &&
            t(
              'Automatic renewal is unavailable. No recurring charges will be made.'
            )}
        </p>
      )}
    </>
  )
}
