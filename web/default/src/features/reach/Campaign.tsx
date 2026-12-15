import { useState, useEffect } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { RewardStatus } from '@/features/rewards/Actions'
import { instant } from '@/features/rewards/api'
import { Rules } from '@/features/rewards/Rules'
import {
  useParticipation,
  type Participation,
} from '@/features/rewards/use-participation'
import {
  useShop,
  type Settings,
  type Product,
  type List,
} from '@/features/shop/api'
import { Offer } from '@/features/shop/Offer'
import { cn } from '@/lib/utils'

import { Destination, RichText } from './Creative'
import { occurrenceKeys, safeImage, type Block, type Entry } from './types'

type Activity = NonNullable<Entry['Benefit']>

function Countdown({ end }: { end: number }) {
  const { t } = useTranslation()
  const [now, setNow] = useState(() => Math.floor(Date.now() / 1000))
  useEffect(() => {
    if (!end) return
    const timer = window.setInterval(
      () => setNow(Math.floor(Date.now() / 1000)),
      1000
    )
    return () => window.clearInterval(timer)
  }, [end])
  const left = Math.max(0, end - now)
  if (!end) return <p>{t('No expiry')}</p>
  if (!left) return <p>{t('Ops ended')}</p>
  const time = [(left / 3600) % 24, (left / 60) % 60, left % 60]
    .map((v) => String(Math.floor(v)).padStart(2, '0'))
    .join(':')
  return (
    <p className='text-2xl font-semibold tabular-nums'>
      {t('{{days}} days', { days: Math.floor(left / 86400) })} · {time}
    </p>
  )
}

function MemberOffer({ label }: { label: string }) {
  const { t } = useTranslation()
  const settings = useShop<Settings>('settings')
  const p = settings.data?.Policy
  if (settings.isLoading) return <p>{t('Loading...')}</p>
  if (settings.error) return <p>{t('Records unavailable')}</p>
  if (
    !settings.data?.Sandbox ||
    !p?.Visible ||
    !p.Channel ||
    !p.Membership ||
    !p.Categories?.includes('member')
  ) {
    return <p>{t('Sales are currently closed.')}</p>
  }
  return <MemberCatalog label={label} />
}

function MemberCatalog({ label }: { label: string }) {
  const { t } = useTranslation()
  const q = useShop<List<Product>>('products?kind=member&page=1')
  if (q.error) return <p>{t('Records unavailable')}</p>
  if (!q.data) return <p>{t('Loading...')}</p>
  if (!q.data.Total) return <p>{t('No offers available')}</p>
  return (
    <>
      <p className='text-xs'>
        {t('Test payments only. No money will be collected.')}
      </p>
      {q.data.Rows.map((product) => (
        <Offer key={product.ID} rule={product.Rule.Data} />
      ))}
      <Destination
        label={label || t('Membership center')}
        target='/rewards?tab=membership'
      />
    </>
  )
}

function ActivitySummary({ item: b }: { item: Activity }) {
  const { t } = useTranslation()
  const r = b.Rule
  const reasons: Record<string, string> = {
    budget: t('Budget exhausted'),
    limit: t('Limit reached'),
    checked: t('Checked in today'),
    ineligible: t('Not eligible'),
    expired: t('Reward expired'),
  }
  return (
    <div className='space-y-2 text-sm'>
      <p className='font-semibold'>
        {r.Name} · {t(`Ops ${b.Runtime}`)}
      </p>
      {!!(r.Start || r.End) && (
        <p>
          {instant(r.Start, r.Zone)} – {instant(r.End, r.Zone)} · {r.Zone}
        </p>
      )}
      <p>
        {t('Ops Remaining')} {b.Remaining} / {r.Budget}
      </p>
      {b.Reason && (
        <p role='status'>{reasons[b.Reason] || t('Not eligible')}</p>
      )}
    </div>
  )
}

function ActivityBlock({
  block,
  item: b,
  mutation,
}: {
  block: Block
  item: Activity
  mutation: Participation
}) {
  const { t } = useTranslation()
  const r = b.Rule
  const running = b.Runtime === 'running'
  const can = running && !b.Reason
  const kind = block.Kind
  if (kind === 'intro') return <p>{r.Description}</p>
  if (kind === 'rules') return <Rules rule={r} />
  if (kind === 'countdown') return <Countdown end={r.End} />
  if (kind === 'reward') {
    return (
      <div className='space-y-2'>
        <strong className='text-2xl text-amber-700 dark:text-amber-300'>
          +{r.Amount} {t('Points')}
        </strong>
        <Rules rule={r} />
      </div>
    )
  }
  if (kind === 'tasks') {
    return (
      <>
        <p>
          {r.Task} {r.TaskDescription}
        </p>
        <p>
          {t('Task progress')} · {b.Progress} / {r.Target}
        </p>
        <progress
          aria-label={t('Task progress')}
          max={r.Target}
          value={b.Progress}
          className='accent-primary w-full'
        />
      </>
    )
  }
  if (kind === 'checkin') {
    if (!['checkin', 'streak'].includes(r.Kind)) {
      return <p>{t('Check-in is unavailable for this activity.')}</p>
    }
    return (
      <>
        <p>
          {t('Consecutive days')} · {b.Streak}
        </p>
        {can && (
          <Button
            disabled={mutation.isPending}
            onClick={() => mutation.mutate({ action: 'checkin', id: b.ID })}
          >
            {block.Button || t('Check in')}
          </Button>
        )}
      </>
    )
  }
  if (kind === 'claim') {
    // A prior reservation can still be claimed after the day's check-in or
    // budget cap. Eligibility for new participations is a separate decision.
    if (b.Last && running && !['ineligible', 'expired'].includes(b.Reason)) {
      return (
        <RewardStatus
          reward={b.Last}
          mutation={mutation}
          label={block.Button}
        />
      )
    }
    if (can && ['targeted', 'benefit'].includes(r.Kind)) {
      return (
        <Button
          disabled={mutation.isPending}
          onClick={() => mutation.mutate({ action: 'join', id: b.ID })}
        >
          {block.Button || t('Participate')}
        </Button>
      )
    }
    return <p>{t('No reward available to claim')}</p>
  }
  if (kind === 'member') return <MemberOffer label={block.Button} />
  if (kind === 'model') {
    return (
      <>
        {r.Model && (
          <p>
            {t('Model')} · {r.Model}
          </p>
        )}
        {can && (
          <Destination
            target={
              block.Target ||
              (r.Category === 'canvas' ? '/canvas' : '/director/drama')
            }
            label={block.Button || t('Try this model')}
          />
        )}
      </>
    )
  }
  if ((kind === 'redeem' || kind === 'invite') && can) {
    return (
      <Destination
        target='/rewards'
        label={block.Button || t(`Reach block ${kind}`)}
      />
    )
  }
  return null
}

// The preview shares rendering but never creates eligibility or a view ticket.
export function Campaign({ item, mobile }: { item: Entry; mobile?: boolean }) {
  const { t } = useTranslation()
  const mutation = useParticipation()
  const preview = mobile !== undefined
  const b = item.Benefit
  const s = item.Spec
  const key = occurrenceKeys()
  return (
    <article
      className={cn(
        'mx-auto space-y-4 px-3 py-5 text-sm break-words',
        s.Layout === 'compact' ? 'max-w-2xl' : 'max-w-5xl'
      )}
    >
      <header
        className='bg-card space-y-3 rounded-2xl border border-t-4 p-5 shadow-sm'
        style={{ borderTopColor: s.Theme }}
      >
        <h1 className='text-2xl font-bold'>{s.Title}</h1>
        {s.Subtitle && <p className='text-muted-foreground'>{s.Subtitle}</p>}
        <RichText text={s.Body} />
        {b && <ActivitySummary item={b} />}
        {!b && (
          <p className='text-muted-foreground'>
            {preview
              ? t('Live details are shown to eligible users only.')
              : t('Activity unavailable or not eligible')}
          </p>
        )}
      </header>
      {preview && !s.Blocks?.length && (
        <p className='rounded-xl border border-dashed p-4 text-center'>
          {t('Page components')} · 0/30
        </p>
      )}
      {s.Blocks?.map((block) => {
        const content = ['hero', 'link', 'faq'].includes(block.Kind)
        return (
          <section
            key={key(block.Kind)}
            className='bg-card space-y-3 rounded-2xl border p-5 shadow-sm'
          >
            {safeImage(block.Image) && (
              <img
                src={block.Image}
                alt=''
                loading='lazy'
                className='w-full rounded-xl object-cover'
              />
            )}
            <h2 className='text-lg font-semibold'>
              {block.Title || t(`Reach block ${block.Kind}`)}
            </h2>
            <RichText text={block.Body} />
            {content && (
              <Destination
                target={block.Target}
                label={block.Button}
                preview={preview}
              />
            )}
            {!content && b && (
              <div className='space-y-3' data-reach-action>
                <ActivityBlock block={block} item={b} mutation={mutation} />
              </div>
            )}
            {!content && preview && block.Button && (
              <span className='bg-muted inline-block rounded-md px-3 py-2'>
                {block.Button}
              </span>
            )}
          </section>
        )
      })}
    </article>
  )
}
