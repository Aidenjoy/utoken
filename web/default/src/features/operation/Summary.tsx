import { Link } from '@tanstack/react-router'
import {
  ArrowUpRight,
  BadgeAlert,
  ChevronRight,
  CircleAlert,
  CircleCheck,
  Clock3,
  Coins,
  Gift,
  LogIn,
  Search,
  ShieldAlert,
  Users,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'

import { type Campaign, useOperation } from './lib/api'

const metrics = [
  ['Users', Users],
  ['Active', LogIn],
  ['Participants', Gift],
  ['Today', Coins],
] as const
const attention = [
  [
    'Reviews',
    Clock3,
    'rewards',
    'review',
    'text-amber-700 dark:text-amber-400',
  ],
  ['Failed', CircleAlert, 'rewards', 'failed', 'text-destructive'],
  ['Risks', ShieldAlert, 'risk', undefined, 'text-info'],
] as const

// 已释放部分不再占用预算。零预算不计算比例，也不把它画成已用满。
function BudgetMeter({
  paid,
  reserved,
  budget,
}: {
  paid: number
  reserved: number
  budget: number
}) {
  const { t } = useTranslation()
  const used = budget > 0 ? (paid + reserved) / budget : 0
  return (
    <div className='flex items-center gap-3'>
      <div
        aria-hidden
        className='bg-muted flex h-2 min-w-0 flex-1 overflow-hidden rounded-full'
      >
        <span
          className='bg-chart-2 shrink-0'
          style={{ width: budget > 0 ? `${(paid / budget) * 100}%` : 0 }}
        />
        <span
          className='bg-warning shrink-0'
          style={{ width: budget > 0 ? `${(reserved / budget) * 100}%` : 0 }}
        />
      </div>
      <span className='text-right text-sm font-medium tabular-nums'>
        <span className='sr-only'>{t('Budget used')} </span>
        {budget > 0
          ? used.toLocaleString(undefined, {
              style: 'percent',
              maximumFractionDigits: 1,
            })
          : '—'}
      </span>
    </div>
  )
}

// 概览按用户活跃、活动预算和待处理奖励组织。所有指标均来自当前账号可见的运营数据。
export function Summary({
  uid,
  stats,
  role,
}: {
  uid: number
  stats: boolean
  role: number
}) {
  const { t } = useTranslation()
  const overview = useOperation<Record<string, number>>('overview', uid)
  const list = useOperation<Campaign[]>('activities', uid)
  const [search, setSearch] = useState('')
  const [status, setStatus] = useState('')
  const q = overview.data
  if (overview.error || list.error) {
    return (
      <p
        role='alert'
        className='text-destructive flex items-center gap-2 text-sm'
      >
        <BadgeAlert aria-hidden className='size-4' />
        {overview.error?.message ?? list.error?.message}
      </p>
    )
  }
  if (!q || !list.data) {
    return (
      <div role='status' className='space-y-4 motion-safe:animate-pulse'>
        <span className='sr-only'>{t('Loading...')}</span>
        <div className='bg-muted h-28 rounded-xl' />
        <div className='bg-muted h-60 rounded-xl' />
      </div>
    )
  }
  const filtered = list.data.filter(
    (a) =>
      (!status || (status === 'paused' ? a.Status : a.Runtime) === status) &&
      [a.Rule.Data.Name, a.Code]
        .join(' ')
        .toLowerCase()
        .includes(search.trim().toLowerCase())
  )
  const rows = stats ? filtered : filtered.slice(0, 5)
  return (
    <div className='space-y-5 tabular-nums'>
      {!stats && (
        <>
          <dl className='bg-card grid grid-cols-2 overflow-hidden rounded-xl border @2xl:grid-cols-4'>
            {metrics.map(([key, Icon]) => (
              <div
                key={key}
                className='min-w-0 space-y-2 p-4 even:border-s nth-[n+3]:border-t @2xl:border-s @2xl:p-5 @2xl:first:border-0 @2xl:nth-[n+3]:border-t-0'
              >
                <dt className='text-muted-foreground flex items-center gap-2 text-sm'>
                  <Icon className='size-4 shrink-0' aria-hidden />
                  {t(`Metric ${key}`)}
                </dt>
                <dd className='text-2xl font-semibold tracking-tight wrap-anywhere @4xl:text-3xl'>
                  {q[key].toLocaleString()}
                </dd>
              </div>
            ))}
          </dl>
          <div className='grid gap-5 @3xl:grid-cols-[minmax(0,1.65fr)_minmax(16rem,1fr)]'>
            <section className='bg-card min-w-0 rounded-xl border p-4 @lg:p-5'>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <h2 className='font-semibold'>{t('Metric Budget')}</h2>
                <span className='text-sm font-medium'>
                  {q.Budget.toLocaleString()} {t('Points')}
                </span>
              </div>
              <div className='mt-3 mb-3'>
                <BudgetMeter
                  budget={q.Budget}
                  paid={q.Paid}
                  reserved={q.Reserved}
                />
              </div>
              <dl className='grid grid-cols-3 gap-2'>
                {[
                  [t('Ops Paid'), q.Paid, 'bg-chart-2'],
                  [t('Ops Reserved'), q.Reserved, 'bg-warning'],
                  [
                    t('Ops Remaining'),
                    q.Budget - q.Paid - q.Reserved,
                    'bg-neutral',
                  ],
                ].map(([label, n, color]) => (
                  <div key={label} className='min-w-0'>
                    <dt className='text-muted-foreground flex items-center gap-1.5 text-xs wrap-anywhere'>
                      <span
                        aria-hidden
                        className={cn('size-2 shrink-0 rounded-sm', color)}
                      />
                      {label}
                    </dt>
                    <dd className='mt-1 text-base font-semibold wrap-anywhere'>
                      {n.toLocaleString()}
                    </dd>
                  </div>
                ))}
              </dl>
              <dl
                aria-label={t('Points activity')}
                className='mt-4 grid grid-cols-3 gap-2 border-t pt-4'
              >
                {['Granted', 'Consumed', 'Expired'].map((k) => (
                  <div key={k} className='min-w-0'>
                    <dt className='text-muted-foreground text-xs wrap-anywhere'>
                      {t(`Metric ${k}`)}
                    </dt>
                    <dd className='mt-1 text-base font-medium wrap-anywhere'>
                      {q[k].toLocaleString()}
                    </dd>
                  </div>
                ))}
              </dl>
            </section>
            <section className='bg-card flex min-w-0 flex-col rounded-xl border p-4 @lg:p-5'>
              <h2 className='mb-2 font-semibold'>{t('Needs attention')}</h2>
              <ul className='flex flex-1 flex-col divide-y'>
                {attention.map(([key, Icon, tab, filter, color]) => {
                  const access = tab !== 'risk' || role >= 10
                  const contents = (
                    <>
                      {q[key] > 0 ? (
                        <Icon
                          aria-hidden
                          className={cn('size-4 shrink-0', color)}
                        />
                      ) : (
                        <CircleCheck
                          aria-hidden
                          className='text-success size-4 shrink-0'
                        />
                      )}
                      <span className='flex-1'>{t(`Metric ${key}`)}</span>
                      <strong className='text-base font-semibold'>
                        {q[key].toLocaleString()}
                      </strong>
                      {access && (
                        <ChevronRight
                          aria-hidden
                          className='text-muted-foreground size-4'
                        />
                      )}
                    </>
                  )
                  return (
                    <li key={key} className='flex flex-1'>
                      {access ? (
                        <Link
                          to='/operation'
                          search={{ tab, status: filter }}
                          className='hover:bg-muted focus-visible:ring-ring -mx-2 flex min-h-12 flex-1 items-center gap-3 rounded-md px-2 py-2 text-sm outline-none focus-visible:ring-2'
                        >
                          {contents}
                        </Link>
                      ) : (
                        <div className='flex min-h-12 flex-1 items-center gap-3 pe-7 text-sm'>
                          {contents}
                        </div>
                      )}
                    </li>
                  )
                })}
              </ul>
            </section>
          </div>
        </>
      )}
      <section className='bg-card overflow-hidden rounded-xl border'>
        <div className='flex flex-wrap items-center justify-between gap-3 p-4 @lg:p-5'>
          <h2 className='font-semibold'>{t('Budget usage')}</h2>
          {stats ? (
            <div className='relative w-full @xl:w-64'>
              <Search
                aria-hidden
                className='text-muted-foreground absolute start-3 top-1/2 size-4 -translate-y-1/2'
              />
              <Input
                type='search'
                aria-label={t('Campaign filter')}
                placeholder={t('Campaign filter')}
                value={search}
                className='h-10 ps-9 @lg:h-9'
                onChange={(e) => setSearch(e.target.value)}
              />
            </div>
          ) : (
            <Link
              to='/operation'
              search={{ tab: 'statistics' }}
              className='text-muted-foreground hover:text-foreground flex items-center gap-1 text-sm'
            >
              {t('View all')}
              <ArrowUpRight aria-hidden className='size-4' />
            </Link>
          )}
        </div>
        <div
          role='group'
          aria-label={t('Campaign status')}
          className='flex flex-wrap items-center gap-1 px-4 pb-3 @lg:px-5'
        >
          {(
            [
              ['', 'Activities'],
              ['running', 'Running'],
              ['paused', 'Paused'],
            ] as const
          ).map(([value, key]) => (
            <button
              type='button'
              key={key}
              aria-pressed={status === value}
              onClick={() => setStatus(value)}
              className='text-muted-foreground hover:bg-muted aria-pressed:bg-accent aria-pressed:text-foreground focus-visible:ring-ring flex min-h-10 cursor-pointer items-center gap-2 rounded-md px-2.5 text-sm outline-none focus-visible:ring-2 @lg:min-h-8'
            >
              {t(`Metric ${key}`)}{' '}
              <b className='font-semibold'>{q[key].toLocaleString()}</b>
            </button>
          ))}
        </div>
        {rows.length === 0 ? (
          <div className='text-muted-foreground flex flex-wrap items-center justify-center gap-3 border-t px-4 py-10 text-sm'>
            {list.data.length ? t('No results') : t('No campaigns yet')}
            {!list.data.length && (
              <Link
                to='/operation'
                search={{ tab: 'activities' }}
                className='text-foreground inline-flex items-center gap-1 underline underline-offset-4'
              >
                {t('Ops activities')}
                <ArrowUpRight aria-hidden className='size-4' />
              </Link>
            )}
          </div>
        ) : (
          <div className='divide-y border-t text-sm'>
            <div
              aria-hidden
              className='bg-muted/60 text-muted-foreground hidden grid-cols-[1.5fr_1.25fr_repeat(4,minmax(0,0.8fr))] gap-4 px-5 py-3 text-end text-xs @4xl:grid'
            >
              <span className='text-start'>{t('Ops Name')}</span>
              <span className='text-start'>{t('Usage rate')}</span>
              {['Paid', 'Reserved', 'Remaining', 'Released'].map((k) => (
                <span key={k}>{t(`Ops ${k}`)}</span>
              ))}
            </div>
            {rows.map((a) => (
              <article
                key={a.ID}
                className='hover:bg-muted/30 grid min-w-0 grid-cols-2 items-center gap-x-3 gap-y-2 px-4 py-3 @lg:px-5 @xl:grid-cols-4 @4xl:grid-cols-[1.5fr_1.25fr_repeat(4,minmax(0,0.8fr))] @4xl:gap-4'
              >
                <div className='col-span-full min-w-0 @xl:col-span-2 @4xl:col-span-1'>
                  <h3 className='font-medium wrap-anywhere'>
                    {String(a.Rule.Data.Name)}
                  </h3>
                  <div className='text-muted-foreground mt-1 flex flex-wrap items-center gap-x-2 text-xs'>
                    <span className='inline-flex items-center gap-1'>
                      <span
                        aria-hidden
                        className={cn(
                          'size-1.5 rounded-full',
                          a.Runtime === 'running' ? 'bg-success' : 'bg-neutral'
                        )}
                      />
                      {t(`Ops ${a.Runtime}`)}
                    </span>
                    <span>
                      {t('Ops People')} {a.People.toLocaleString()}
                    </span>
                  </div>
                </div>
                <div className='col-span-full @xl:col-span-2 @4xl:col-span-1'>
                  <BudgetMeter
                    paid={a.Paid}
                    reserved={a.Reserved}
                    budget={Number(a.Rule.Data.Budget)}
                  />
                </div>
                {(['Paid', 'Reserved', 'Remaining', 'Released'] as const).map(
                  (k) => (
                    <div
                      key={k}
                      className='min-w-0 wrap-anywhere @4xl:text-end'
                    >
                      <span className='text-muted-foreground block text-xs @4xl:sr-only'>
                        {t(`Ops ${k}`)}
                      </span>
                      {a[k].toLocaleString()}
                    </div>
                  )
                )}
              </article>
            ))}
          </div>
        )}
      </section>
    </div>
  )
}
