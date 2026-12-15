import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Pager } from '@/features/notifications/Pager'
import { selectClass } from '@/features/operation/Editor'

import { useCommunity } from './lib/api'
import type {
  AdminProps,
  Comment,
  Creator,
  Page,
  Stats,
  Settings,
  Ticket,
  Work,
} from './lib/types'
import { RecordCard } from './Moderate'
import { PolicyForm } from './PolicyForm'
import { Notice } from './Shared'

function Statistics() {
  const { t } = useTranslation()
  const q = useCommunity<Stats>('stats', true)
  const s = q.data
  if (!s) {
    return <Notice error={q.isError} busy={q.isLoading} retry={q.refetch} />
  }
  const numbers = [
    [t('Public works'), s.Works],
    [t('Active creators with public works in 30 days'), s.Creators],
    [t('Public templates'), s.Templates],
    [t('Valid template uses'), s.Uses],
    [t('Unique creators from template use'), s.Converted],
    [t('Contest participants'), s.Participants],
    [t('Creator reward points paid'), s.Points],
    [
      t('Approval rate'),
      s.Reviewed
        ? `${((100 * s.Approved) / s.Reviewed).toFixed(1)}% (${s.Approved}/${s.Reviewed})`
        : '—',
    ],
  ]
  return (
    <section className='space-y-3'>
      <dl className='grid grid-cols-2 gap-3 lg:grid-cols-4'>
        {numbers.map(([name, value]) => (
          <div
            className='bg-card flex min-w-0 flex-col justify-between gap-4 rounded-xl border p-4'
            key={name}
          >
            <dt className='text-muted-foreground text-xs'>{name}</dt>
            <dd className='text-xl font-semibold break-all tabular-nums'>
              {value}
            </dd>
          </div>
        ))}
      </dl>
      <p className='text-muted-foreground text-xs'>
        {t(
          'Public content is counted now. Other totals are cumulative unless marked. Approval rate counts manual approvals divided by approvals and rejections for works and comments only.'
        )}
      </p>
    </section>
  )
}

function Records({ tab, role, uid }: AdminProps) {
  const { t } = useTranslation()
  const [page, go] = useState(0)
  const [status, filter] = useState('')
  const [terms, set] = useState({ q: '', id: '' })
  const [search, apply] = useState(terms)
  const resources: Record<string, string> = {
    works: 'works',
    creators: 'creators',
    moderation: 'comments',
    reports: 'cases',
  }
  const resource = resources[tab]
  const config = useCommunity<Settings>('config', true, tab === 'works')
  const policy = config.data?.Policy
  const recommendations = !!(policy?.Enabled && policy.Recommendations)
  const query = new URLSearchParams({ page: String(page), status })
  if (search.q.trim()) query.set('q', search.q.trim())
  if (search.id) query.set(resource === 'creators' ? 'user' : 'id', search.id)
  const q = useCommunity<Page<Work | Creator | Comment | Ticket>>(
    `${resource}?${query}`,
    true
  )
  const rows = q.data?.Rows ?? []
  const options = [['pending', t('Pending review')]]
  if (tab === 'reports') {
    options.push(['resolved', t('Resolved')], ['dismissed', t('Dismissed')])
  } else {
    options.push(
      ['published', t('Published')],
      ['removed', t('Taken down')],
      ['rejected', t('Rejected')]
    )
  }
  const label = tab === 'creators' ? t('User ID') : t('Content ID')
  return (
    <section className='space-y-3'>
      {tab === 'moderation' && (
        <h3 className='font-semibold'>{t('Review comments')}</h3>
      )}
      <form
        className='flex flex-wrap items-center gap-2'
        onSubmit={(e) => {
          e.preventDefault()
          go(0)
          apply(terms)
        }}
      >
        {tab !== 'creators' && (
          <select
            className={`${selectClass} sm:w-40`}
            aria-label={t('Status')}
            value={status}
            onChange={(e) => {
              go(0)
              filter(e.target.value)
            }}
          >
            <option value=''>{t('All statuses')}</option>
            {options.map(([key, name]) => (
              <option value={key} key={key}>
                {name}
              </option>
            ))}
          </select>
        )}
        {tab !== 'reports' && (
          <>
            <Input
              className='h-9 sm:w-52'
              inputMode='numeric'
              pattern='[1-9][0-9]{0,18}'
              aria-label={label}
              placeholder={label}
              value={terms.id}
              onChange={(e) => set({ ...terms, id: e.target.value })}
            />
            {tab === 'works' && (
              <Input
                type='search'
                className='h-9 sm:w-56'
                maxLength={60}
                aria-label={t('Search works')}
                placeholder={t('Search works')}
                value={terms.q}
                onChange={(e) => set({ ...terms, q: e.target.value })}
              />
            )}
            <Button type='submit'>{t('Search')}</Button>
          </>
        )}
        <Button
          type='button'
          variant='outline'
          disabled={q.isFetching}
          onClick={() => void q.refetch()}
        >
          {t('Refresh')}
        </Button>
      </form>
      {tab === 'works' && config.isError && (
        <Notice error retry={config.refetch} />
      )}
      {tab === 'works' && policy && !recommendations && (
        <p className='text-muted-foreground text-xs'>
          {t('Recommendations and features')} · {t('Off')}
        </p>
      )}
      {!q.data && (
        <Notice error={q.isError} busy={q.isLoading} retry={q.refetch} />
      )}
      {q.data && !rows.length && <Notice />}
      {rows.map((row) => (
        <RecordCard
          key={
            'ID' in row
              ? row.ID + ('Revision' in row ? ':' + row.Revision : row.Status)
              : JSON.stringify([row.UserID, row.Restricted, row.Honor])
          }
          item={row}
          canEdit={role >= 10 && uid !== row.UserID}
          recommendations={recommendations}
        />
      ))}
      {q.data && <Pager index={page} go={go} total={q.data.Total} />}
    </section>
  )
}

export function CommunityAdmin(props: AdminProps) {
  if (props.role < 5) return null
  if (props.tab === 'community_stats') return <Statistics />
  if (props.tab === 'boards') {
    return <PolicyForm root={props.role >= 100} boards />
  }
  return (
    <div
      className='min-w-0 space-y-6 text-sm'
      key={`${props.uid}:${props.role}:${props.tab}`}
    >
      {props.tab === 'moderation' && <PolicyForm root={props.role >= 100} />}
      <Records {...props} />
    </div>
  )
}
