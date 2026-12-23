import { Check } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'

import { formatPoints } from '../canvas-api'
import { type Offer, yuan } from './api'
import type { ShopTab } from './pending'

type CatalogProps = {
  tab: ShopTab
  items: Offer[]
  onSelect: (offer: Offer) => void
}

// 折月价、续价与实际扣款分开列示。权益留空时不推断商业白名单。
function PlanBenefits({ offer }: { offer: Offer }) {
  const { t } = useTranslation()
  return (
    <>
      <div className='text-muted-foreground space-y-1 text-sm'>
        <p>
          {t('Monthly equivalent {{price}}', {
            price: yuan(offer.monthly_cents),
          })}
        </p>
        <p>
          {offer.renew_cents === null
            ? t('One-time payment')
            : t('Renewal price {{price}}', { price: yuan(offer.renew_cents) })}
        </p>
        <p>
          {t('Reference price per point {{price}}', {
            price: `¥${offer.unit_price}`,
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
          `${t('Available models')} · ${offer.models.join('、') || t('Not configured')}`,
        ].map((label) => (
          <li key={label} className='flex gap-1.5'>
            <Check
              aria-hidden
              className='mt-0.5 size-4 shrink-0 text-emerald-700 dark:text-emerald-400'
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
  const units = {
    year: t('/year'),
    quarter: t('/quarter'),
    month: t('/month'),
    once: '',
  }
  if (!props.items.length) {
    return (
      <p className='text-muted-foreground py-14 text-center text-sm'>
        {t('No offers are currently available.')}
      </p>
    )
  }
  return (
    <div
      className={
        plans
          ? 'grid gap-3 @min-[470px]:grid-cols-2 @min-[730px]:grid-cols-3 @min-[1110px]:grid-cols-5'
          : 'grid gap-4 @min-[560px]:grid-cols-2 @min-[855px]:grid-cols-3'
      }
    >
      {props.items.map((offer) => {
        let action = plans ? t('Activate now') : t('Buy now')
        if (offer.upgrade) action = t('Upgrade for the difference')
        if (!offer.purchasable) action = t('Unavailable for purchase')
        return (
          <article
            key={offer.id}
            className='bg-card text-card-foreground flex min-w-0 flex-col gap-3 rounded-xl border p-4 [overflow-wrap:anywhere] tabular-nums shadow-xs'
          >
            {plans && (
              <p className='min-h-5 text-xs font-medium text-indigo-700 dark:text-indigo-300'>
                {offer.tag}
              </p>
            )}
            <div className='flex flex-wrap items-center justify-between gap-1.5'>
              <h2 className='text-lg font-semibold'>{offer.name}</h2>
              <span className='rounded-md bg-orange-100 px-2 py-1 text-xs font-semibold text-orange-900 dark:bg-orange-400/15 dark:text-orange-200'>
                {t('Save {{amount}}', { amount: yuan(offer.saving_cents) })}
              </span>
            </div>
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
                <p className='text-muted-foreground mt-1 text-sm'>
                  {t('{{paid}} paid + {{bonus}} bonus', {
                    paid: formatPoints(offer.paid_points),
                    bonus: formatPoints(offer.bonus_points),
                  })}
                </p>
              </div>
            )}
            <div className='flex flex-wrap items-baseline gap-1.5'>
              <strong className='text-2xl font-bold tracking-tight'>
                {yuan(offer.price_cents)}
              </strong>
              <span className='text-muted-foreground text-sm'>
                {units[offer.cycle]}
              </span>
              <s className='text-muted-foreground text-sm'>
                {yuan(offer.original_cents)}
              </s>
            </div>
            {plans ? (
              <PlanBenefits offer={offer} />
            ) : (
              <p className='text-muted-foreground text-xs'>
                {t('Valid for {{years}} years from purchase', {
                  years: offer.valid_years,
                })}
              </p>
            )}
            <Button
              variant={offer.purchasable ? 'default' : 'secondary'}
              aria-disabled={!offer.purchasable}
              className='aria-disabled:text-muted-foreground mt-auto h-auto min-h-10 w-full whitespace-normal aria-disabled:cursor-not-allowed'
              onClick={() => props.onSelect(offer)}
            >
              {action}
            </Button>
          </article>
        )
      })}
    </div>
  )
}

// 相同档位的不同周期各自取目录，绝不借用其他周期或客户端默认价。
export function OfferCatalog(props: CatalogProps) {
  const { t } = useTranslation()
  if (props.tab === 'shop') {
    const packs = props.items.filter((o) => o.kind === 'pack')
    const commonYears =
      packs.length && packs.every((o) => o.valid_years === packs[0].valid_years)
        ? packs[0].valid_years
        : undefined
    return (
      <>
        <p className='text-muted-foreground text-sm'>
          {t('All models · Added to your recharge balance')}
          {commonYears &&
            ` · ${t('Valid for {{years}} years', { years: commonYears })}`}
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
  const cycles = [
    ['year', t('Annual plan')],
    ['quarter', t('Quarterly plan')],
    ['month', t('Monthly plan')],
  ] as const
  return (
    <Tabs defaultValue='year' className='gap-4'>
      <TabsList
        className='mx-auto max-w-full rounded-full border p-1 group-data-horizontal/tabs:h-11'
        aria-label={t('Billing cycle')}
      >
        {cycles.map(([value, label]) => (
          <TabsTrigger
            key={value}
            value={value}
            className='rounded-full px-3 sm:px-6'
          >
            {label}
          </TabsTrigger>
        ))}
      </TabsList>
      {cycles.map(([value]) => {
        const offers = props.items.filter(
          (o) => o.kind === 'plan' && o.cycle === value
        )
        return (
          <TabsContent key={value} value={value}>
            <OfferGrid {...props} items={offers} />
            {!!offers.length && (
              <p className='text-muted-foreground mt-4 leading-relaxed'>
                {t(
                  'Access for {{days}} days. Each grant is valid for 31 days. Monthly equivalents are for comparison only.',
                  { days: offers[0].days }
                )}{' '}
                {t(
                  'Automatic renewal is unavailable. No recurring charges will be made.'
                )}
              </p>
            )}
          </TabsContent>
        )
      })}
    </Tabs>
  )
}
