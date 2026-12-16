import { useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { CalendarCheck, Clapperboard, Gift } from 'lucide-react'
import { useEffect } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

import { RewardStatus } from './Actions'
import { useRewards, instant, type Benefit } from './api'
import { Rules } from './Rules'
import { useParticipation, type Participation } from './use-participation'

const creative = new Set([
  'creative_streak',
  'image',
  'video',
  'first_image',
  'first_video',
  'model',
  'creation',
])
const reasons: Record<string, string> = {
  budget: 'Budget exhausted',
  limit: 'Limit reached',
  checked: 'Checked in today',
  exclusive: 'Another check-in takes priority and cannot be combined with this one.',
  ineligible: 'Not eligible',
  expired: 'Reward expired',
}

// The calendar uses server business dates without converting them to the device timezone.
function Calendar({ item }: { item: Benefit }) {
  const { t } = useTranslation()
  const today = Date.parse(item.Today)
  return (
    <div className='space-y-2'>
      <p className='text-xs'>
        {t(
          item.Rule.Kind === 'canvas_streak'
            ? 'Consecutive active days'
            : 'Consecutive days'
        )}{' '}
        · {item.Streak} · {item.Rule.Zone}
      </p>
      <div className='grid grid-cols-7 gap-1'>
        {Array.from({ length: 7 }, (_, i) => {
          const day = new Date(today - (6 - i) * 86400000)
            .toISOString()
            .slice(0, 10)
          const done = item.Calendar?.includes(day)
          return (
            <div
              key={day}
              title={day}
              className={
                done
                  ? 'rounded-lg bg-indigo-600 py-2 text-center text-xs text-white'
                  : 'bg-muted rounded-lg py-2 text-center text-xs'
              }
            >
              {day.slice(5)}
              <div className='mt-1 text-sm'>{done ? '✓' : '·'}</div>
            </div>
          )
        })}
      </div>
    </div>
  )
}

// Render one configured task. All participation and settlement decisions stay on the server.
function ActivityCard({
  item: b,
  mutation,
}: {
  item: Benefit
  mutation: Participation
}) {
  const { t } = useTranslation()
  const r = b.Rule
  const check = ['checkin', 'streak'].includes(r.Kind)
  const studio = creative.has(r.Kind)
  const Icon = check ? CalendarCheck : Gift
  const can = b.Runtime === 'running' && !b.Reason
  return (
    <article className='bg-card flex min-w-0 flex-col gap-4 overflow-hidden rounded-2xl border p-5 shadow-sm'>
      {/^https:\/\/|^\/(?!\/)/i.test(r.Cover) && (
        <img
          src={r.Cover}
          alt=''
          referrerPolicy='no-referrer'
          loading='lazy'
          className='h-32 w-full rounded-xl object-cover'
        />
      )}
      <div className='flex items-start justify-between gap-2'>
        <div className='min-w-0'>
          <div className='text-muted-foreground mb-2 flex items-center gap-2 text-xs'>
            {studio ? <Clapperboard size={16} /> : <Icon size={16} />}
            {t(`Ops ${r.Kind}`)} · {t(`Ops ${b.Runtime}`)}
          </div>
          <h2 className='text-lg font-semibold break-words'>{r.Name}</h2>
        </div>
        <strong className='max-w-1/2 rounded-xl bg-amber-500/10 px-3 py-2 text-xl break-all text-amber-800 dark:text-amber-300'>
          +{r.Amount}
        </strong>
      </div>
      <div className='text-muted-foreground space-y-1 text-sm break-words'>
        {r.Description && <p>{r.Description}</p>}
        <p>
          {r.Task} {r.TaskDescription}
        </p>
        {r.Model && (
          <p>
            {t('Model')} · {r.Model}
          </p>
        )}
        {!!(r.Start || r.End) && (
          <p>
            {instant(r.Start, r.Zone)} – {instant(r.End, r.Zone)} ({r.Zone})
          </p>
        )}
      </div>
      {(check || r.Kind === 'canvas_streak') && <Calendar item={b} />}
      <div>
        <div className='mb-1 flex justify-between text-xs'>
          <span>
            {t('Task progress')} · {t(`Ops ${r.Period}`)}
          </span>
          <span>
            {b.Progress} / {r.Target}
          </span>
        </div>
        <progress
          aria-label={t('Task progress')}
          value={b.Progress}
          max={r.Target}
          className='h-1.5 w-full accent-indigo-500'
        />
      </div>
      {r.PointScope && r.PointScope !== 'all' && (
        <p className='text-xs'>{t(`Point scope ${r.PointScope}`)}</p>
      )}
      <Rules rule={r} />
      {b.Last && <RewardStatus reward={b.Last} mutation={mutation} />}
      <div className='mt-auto flex flex-wrap items-center justify-between gap-2 text-sm'>
        {b.Reason && <span>{t(reasons[b.Reason])}</span>}
        {can && check && (
          <Button
            disabled={mutation.isPending}
            onClick={() => mutation.mutate({ action: 'checkin', id: b.ID })}
          >
            {t('Check in')}
          </Button>
        )}
        {can && ['targeted', 'benefit'].includes(r.Kind) && (
          <Button
            disabled={mutation.isPending}
            onClick={() => mutation.mutate({ action: 'join', id: b.ID })}
          >
            {t('Participate')}
          </Button>
        )}
        {can && r.Category === 'canvas' && (
          <Link
            className='bg-primary text-primary-foreground rounded-lg px-4 py-2'
            to='/canvas'
          >
            {t('Open canvas')} →
          </Link>
        )}
        {can && studio && (
          <Link
            className='bg-primary text-primary-foreground rounded-lg px-4 py-2'
            to='/director/$category'
            params={{ category: 'drama' }}
          >
            {t('Open director')} →
          </Link>
        )}
      </div>
    </article>
  )
}

// Refresh pending settlements faster and refetch the real balance after a state transition.
export function Activities() {
  const { t } = useTranslation()
  const query = useRewards<Benefit[]>('benefits', 15000)
  const mutation = useParticipation()
  const client = useQueryClient()
  const pending = query.data?.some((b) => b.Last?.Status === 'ready')
  useEffect(() => {
    if (!pending) return
    const timer = setInterval(
      () => void client.invalidateQueries({ queryKey: ['rewards'] }),
      2000
    )
    return () => clearInterval(timer)
  }, [pending, client])
  if (query.isError) return <p role='alert'>{t('Activities unavailable')}</p>
  if (!query.data) return <p>{t('Loading...')}</p>
  if (!query.data.length) {
    return (
      <p className='text-muted-foreground rounded-xl border border-dashed p-10 text-center'>
        {t('No activities available')}
      </p>
    )
  }
  const groups = new Map<string, Benefit[]>()
  for (const b of query.data) {
    const r = b.Rule
    let group = r.Position
    if (!group) {
      group = 'Special offers'
      if (['checkin', 'streak', 'login'].includes(r.Kind)) {
        group = 'Daily rewards'
      }
      if (creative.has(r.Kind)) group = 'Creative tasks'
      if (r.Category === 'canvas') group = 'Canvas tasks'
      if (['welcome', 'first_image', 'first_video'].includes(r.Kind)) {
        group = 'Newcomer rewards'
      }
    }
    groups.set(group, [...(groups.get(group) ?? []), b])
  }
  return (
    <>
      {Array.from(groups, ([name, items]) => (
        <section key={name}>
          <h2 className='mb-3 font-semibold'>
            {items[0].Rule.Position || t(name)}
          </h2>
          <div className='grid gap-4 md:grid-cols-2'>
            {items.map((item) => (
              <ActivityCard key={item.ID} item={item} mutation={mutation} />
            ))}
          </div>
        </section>
      ))}
    </>
  )
}
