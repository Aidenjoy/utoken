import { useTranslation } from 'react-i18next'

import { instant, type Benefit } from './api'

// Show the configured conditions without deriving monetary value or inventing default awards.
export function Rules({ rule: r }: { rule: Benefit['Rule'] }) {
  const { t } = useTranslation()
  let expiry = t(`Ops ${r.Expiry}`)
  if (r.Expiry === 'days') expiry = t('Valid for {{n}} days', { n: r.Days })
  if (r.Expiry === 'date') expiry = instant(r.ExpireAt, r.Zone)
  return (
    <details className='text-muted-foreground text-sm'>
      <summary className='text-foreground cursor-pointer'>
        {t('Activity details')} · {expiry}
      </summary>
      <div className='bg-muted/60 mt-3 space-y-2 rounded-xl p-3 break-words'>
        {r.Instructions && (
          <p className='whitespace-pre-line'>{r.Instructions}</p>
        )}
        <p>
          {t('Ops Audience')} ·{' '}
          {r.Audience === 'users'
            ? t('Selected users')
            : t(`Ops ${r.Audience}`)}
        </p>
        <p>
          {t(`Ops ${r.Kind}`)} · {t(`Ops ${r.Period}`)} × {r.Target} · {r.Zone}
        </p>
        {r.MemberOnly && <p>{t('Members only')}</p>}
        {r.Category === 'canvas' && (
          <p>
            {t(
              'Only verified canvas results count. A workflow requires every node to succeed.'
            )}
          </p>
        )}
        {r.Kind === 'canvas_streak' &&
          r.Tiers &&
          r.Tiers.split(',').map((tier) => {
            const [day, points] = tier.split(':')
            return (
              <p key={day}>
                {t('Day {{day}} earns {{points}} points', { day, points })}
              </p>
            )
          })}
        {Number(r.Threshold) > 0 && (
          <p>
            {t('Minimum payment in CNY cents')} {r.Threshold}
          </p>
        )}
        {['return', 'member_return'].includes(r.Kind) && (
          <p>
            {t('Ops InactiveDays')} {r.InactiveDays}
          </p>
        )}
        <p>
          +{r.Amount} · {t(`Ops ${r.Mode}`)} · {expiry}
        </p>
        {r.ClaimDays > 0 && (
          <p>
            {t('Ops ClaimDays')} {r.ClaimDays}
          </p>
        )}
        <p>
          {r.Repeat ? t('Ops Repeat') : t('Ops once')} ·{' '}
          {r.Stack ? t('Ops Stack') : t('Cannot stack')}
        </p>
        {(['Daily', 'Weekly', 'Monthly', 'Total'] as const).map(
          (k) =>
            r[k] > 0 && (
              <p key={k}>
                {t(`Ops ${k}`)} {r[k]}
              </p>
            )
        )}
      </div>
    </details>
  )
}
