import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

import { selectClass } from './Editor'
import { type Campaign, useOperation } from './lib/api'

type Metrics = {
  Views: number
  Viewers: number
  Clicks: number
  Clickers: number
  Participants: number
  Completions: number
  Recipients: number
  Points: string
  Budget: string
  Creators: number
  Recharges: number
  Memberships: number
}
type ReportRow = Metrics & {
  ContentID: string
  Revision: number
  Title: string
  Page: string
  Position: string
  SegmentID: string
  ActivityID: string
}
type Report = { Total: Metrics; Rows: ReportRow[] }
type Filters = {
  from: string
  to: string
  activity: string
  segment: string
  page: string
  position: string
}

function Figures({ row }: { row: Metrics }) {
  return (
    <>
      <td>{row.Views}</td>
      <td>{row.Viewers}</td>
      <td>{row.Clicks}</td>
      <td>{row.Clickers}</td>
      <td>
        {row.Views ? `${((100 * row.Clicks) / row.Views).toFixed(2)}%` : '—'}
      </td>
      <td>{row.Participants}</td>
      <td>{row.Completions}</td>
      <td>{row.Recipients}</td>
      <td>{row.Points}</td>
      <td>{row.Budget}</td>
      <td>{row.Creators}</td>
      <td>{row.Recharges}</td>
      <td>{row.Memberships}</td>
    </>
  )
}

const columns = [
  'Views',
  'Viewers',
  'Clicks',
  'Clickers',
  'Click-through rate',
  'Participants',
  'Completed users',
  'Reward recipients',
  'Points granted',
  'Budget used',
  'Creators',
  'Recharged users',
  'Membership purchases',
]

// Query a bounded click cohort. Unique users are recomputed by the server for the total.
export function ReachAnalytics({ uid }: { uid: number }) {
  const { t } = useTranslation()
  const [filters, setFilters] = useState<Filters>(() => {
    const day = new Date(Date.now() + 28800000).toISOString().slice(0, 10)
    return {
      from: day,
      to: day,
      activity: '',
      segment: '',
      page: '',
      position: '',
    }
  })
  const [applied, apply] = useState(filters)
  const activities = useOperation<Campaign[]>('activities', uid)
  const segments = useOperation<{ Rows: { ID: string; Name: string }[] }>(
    '/api/operation/segments',
    uid
  )
  const report = useOperation<Report>(
    `/api/operation/content/analytics?${new URLSearchParams(applied)}`,
    uid
  )
  const options = {
    activity: activities.data?.map((a) => [a.ID, a.Code]) ?? [],
    segment: segments.data?.Rows.map((s) => [s.ID, s.Name]) ?? [],
    page: [
      'home',
      'canvas',
      'director',
      'tryon',
      'hero',
      'design',
      'rewards',
      'member',
      'campaign',
    ].map((p) => [p, t(`Reach page ${p}`)]),
    position: ['top', 'bottom', 'campaign'].map((p) => [p, t(`Reach ${p}`)]),
  }
  return (
    <section className='bg-card min-w-0 space-y-4 rounded-xl border p-4 text-sm'>
      <h2 className='text-lg font-semibold'>{t('Ops analytics')}</h2>
      <p className='text-muted-foreground'>
        {t(
          'Beijing time, up to 31 days. Conversions follow the last valid click within its saved window. Test and refunded payments are excluded.'
        )}
      </p>
      <form
        className='flex flex-wrap items-end gap-3'
        onSubmit={(e) => {
          e.preventDefault()
          if (applied === filters) void report.refetch()
          else apply(filters)
        }}
      >
        {(['from', 'to'] as const).map((k) => (
          <label key={k}>
            {t(`Report ${k}`)}
            <Input
              type='date'
              required
              value={filters[k]}
              onChange={(e) => setFilters({ ...filters, [k]: e.target.value })}
            />
          </label>
        ))}
        {(['activity', 'segment', 'page', 'position'] as const).map((k) => (
          <label key={k}>
            {t(`Report ${k}`)}
            <select
              className={selectClass}
              value={filters[k]}
              onChange={(e) => setFilters({ ...filters, [k]: e.target.value })}
            >
              <option value=''>{t('All')}</option>
              {options[k].map(([id, name]) => (
                <option key={id} value={id}>
                  {name}
                </option>
              ))}
            </select>
          </label>
        ))}
        <Button type='submit' disabled={report.isFetching}>
          {t('Run report')}
        </Button>
      </form>
      {(report.error || segments.error || activities.error) && (
        <p role='alert'>{t('Report unavailable. Try a shorter date range.')}</p>
      )}
      {report.isFetching && <p role='status'>{t('Loading...')}</p>}
      {report.data && !report.error && (
        <div className='overflow-x-auto'>
          <table className='w-full text-right whitespace-nowrap tabular-nums [&_td]:p-3 [&_th]:p-3'>
            <thead>
              <tr className='border-b'>
                <th className='text-left'>{t('Delivery creative')}</th>
                {columns.map((k) => (
                  <th key={k}>{t(`Metric ${k}`)}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              <tr className='bg-muted font-medium'>
                <th className='text-left'>{t('Deduplicated total')}</th>
                <Figures row={report.data.Total} />
              </tr>
              {report.data.Rows.map((row) => (
                <tr
                  className='border-b'
                  key={`${row.ContentID}-${row.Revision}-${row.Page}`}
                >
                  <th className='text-left'>
                    {row.Title} · v{row.Revision}
                    <p className='text-muted-foreground text-xs'>
                      {t(`Reach page ${row.Page}`)} ·{' '}
                      {t(`Reach ${row.Position}`)}
                    </p>
                  </th>
                  <Figures row={row} />
                </tr>
              ))}
            </tbody>
          </table>
          {!report.data.Rows.length && (
            <p className='text-muted-foreground py-5'>
              {t('No valid impressions for these filters.')}
            </p>
          )}
        </div>
      )}
    </section>
  )
}
