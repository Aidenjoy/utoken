import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { instant } from '@/features/rewards/api'

import { money, type Rule } from './api'

// Render product terms and historical snapshots using the same units.
export function Offer({
  rule: r,
  admin = false,
}: {
  rule: Rule
  admin?: boolean
}) {
  const { t } = useTranslation()
  const valid = (days: number) =>
    days ? t('{{days}} days', { days }) : t('No expiry')
  const cycle: Record<string, string> = {
    month: t('One month'),
    quarter: t('One quarter'),
    year: t('One year'),
    days: valid(r.Days),
  }
  const grant: Record<string, string> = {
    once: t('At activation'),
    monthly: t('Monthly'),
    days: t('Every {{days}} days', { days: r.Interval }),
  }
  const scope: Record<string, string> = {
    all: t('All models'),
    image: t('Image'),
    video: t('Video'),
  }
  return (
    <div className='space-y-2 break-words'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <h3 className='text-base font-semibold'>{r.Name}</h3>
        <strong className='text-lg tabular-nums'>{money(r.Price)}</strong>
      </div>
      {r.Description && (
        <p className='text-muted-foreground whitespace-pre-wrap'>
          {r.Description}
        </p>
      )}
      {r.Kind === 'member' && (
        <div className='space-y-1'>
          <p className='text-primary font-medium'>
            {[r.Badge, r.Level, cycle[r.Cycle]].filter(Boolean).join(' · ')}
          </p>
          <p>
            {t('Model price')} {r.Rate}/10000 · {t('Concurrent jobs')} {r.Jobs}
          </p>
          {!!r.Models?.length && (
            <p>
              {t('Member models')} · {r.Models.join(', ')}
            </p>
          )}
          {!!r.Activities?.length && (
            <p>
              {t('Member activities')} · {r.Activities.join(', ')}
            </p>
          )}
          <p>{grant[r.Grant]}</p>
        </div>
      )}
      <p>
        {t('Points')} <b>{r.Points}</b> · {valid(r.PointDays)} ·{' '}
        {scope[r.Scope]}
      </p>
      {r.Bonus > 0 && (
        <p>
          {t('Bonus points')} +{r.Bonus} · {valid(r.BonusDays)} ·{' '}
          {scope[r.BonusScope || r.Scope]}
        </p>
      )}
      <div className='text-muted-foreground flex flex-wrap gap-x-3 gap-y-1 text-xs'>
        {r.First && <span>{t('First purchase only')}</span>}
        {r.Limit > 0 && (
          <span>
            {t('Per user')} {r.Limit}
          </span>
        )}
        {r.Stock > 0 && (
          <span>
            {t('Sales cap')} {r.Stock}
          </span>
        )}
        {r.Start > 0 && (
          <span>
            {t('Sale starts')} {instant(r.Start)}
          </span>
        )}
        {r.End > 0 && (
          <span>
            {t('Sale ends')} {instant(r.End)}
          </span>
        )}
        {admin && (
          <>
            <span>{r.Visible ? t('Visible') : t('Hidden')}</span>
            <span>
              {t('Sort')} {r.Sort}
            </span>
            <span>
              {t('Eligible users')} · {r.Users?.join(', ') || t('All')}
            </span>
          </>
        )}
      </div>
    </div>
  )
}

// Lists share server-side pagination with a fixed page size of 30.
export function Pager({
  page,
  total,
  go,
}: {
  page: number
  total: number
  go: (n: number) => void
}) {
  const { t } = useTranslation()
  return (
    <div className='flex flex-wrap items-center gap-3 text-sm'>
      <span>
        {t('Total')} {total}
      </span>
      {(total > 30 || page > 1) && (
        <>
          <Button
            variant='outline'
            size='sm'
            disabled={page === 1}
            onClick={() => go(page - 1)}
          >
            {t('Previous')}
          </Button>
          {page}
          <Button
            variant='outline'
            size='sm'
            disabled={page * 30 >= total}
            onClick={() => go(page + 1)}
          >
            {t('Next')}
          </Button>
        </>
      )}
    </div>
  )
}
