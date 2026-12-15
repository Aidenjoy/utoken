import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

import { selectClass } from './Editor'
import { type Page, type Row, useOperation } from './lib/api'
import { pointScopes } from './lib/schema'

export type Actions = {
  uid: number
  role: number
  busy: boolean
  save: (action: string, data: Row) => void
}
const columns: Record<string, string[]> = {
  users: ['ID', 'Username', 'DisplayName', 'Role', 'Status', 'LastLoginAt'],
  rewards: [
    'ID',
    'ActivityID',
    'UserID',
    'Status',
    'Amount',
    'Revision',
    'PointRecordID',
    'ExpiresAt',
    'Deadline',
    'Failure',
  ],
  progress: [
    'ActivityID',
    'UserID',
    'Day',
    'Progress',
    'Target',
    'Status',
    'Revision',
  ],
  versions: [
    'ActivityID',
    'Revision',
    'Status',
    'CreateBy',
    'CreateTime',
    'Rule',
  ],
  risk: ['UserID', 'Reason', 'IPHash', 'CreateTime'],
  events: [
    'ID',
    'UserID',
    'Kind',
    'Status',
    'Attempts',
    'Failure',
    'CreateTime',
  ],
  audit: [
    'ActorID',
    'ActorRole',
    'Action',
    'Object',
    'Reason',
    'Result',
    'CreateTime',
    'Previous',
    'Current',
    'RequestID',
  ],
  sweeps: ['CreateTime', 'Processed', 'Failed', 'Status'],
  batches: [
    'ID',
    'UserID',
    'Remaining',
    'ExpiresAt',
    'PointRecordID',
    'CreateTime',
  ],
  records: [
    'ID',
    'UserID',
    'Action',
    'Delta',
    'Balance',
    'RequestKey',
    'DebitRecordID',
    'CreateBy',
    'CreateTime',
  ],
}

// Records uses server-side cursors for ledger history and paginated management queries.
export function Records(
  p: Actions & {
    resource: string
    activity?: string
    user?: string
    pick?: (id: string) => void
    permissions?: boolean
  }
) {
  const { t } = useTranslation()
  const [page, setPage] = useState(1)
  const [q, setQ] = useState('')
  const [filter, setFilter] = useState('')
  const params = new URLSearchParams({ page: String(page) })
  if (p.activity) params.set('activity', p.activity)
  if (p.user) params.set('user', p.user)
  if (p.resource === 'users' && q) params.set('q', q)
  if (filter) params.set('status', filter)
  const query = useOperation<Page>(`${p.resource}?${params}`, p.uid)
  const rows = query.data?.Rows ?? []
  const visible = rows.filter(
    (r) =>
      p.resource === 'users' ||
      JSON.stringify(r).toLowerCase().includes(q.toLowerCase())
  )
  const render = (key: string, v: unknown) => {
    if (
      ['LastLoginAt', 'ExpiresAt', 'Deadline'].includes(key) &&
      Number(v) > 0
    ) {
      return new Date(Number(v) * 1000).toLocaleString()
    }
    if (['Previous', 'Current', 'Rule'].includes(key)) {
      return (
        <details>
          <summary className='cursor-pointer'>{t('Details')}</summary>
          <pre className='max-w-md break-all whitespace-pre-wrap'>
            {typeof v === 'string' ? v : JSON.stringify(v, null, 2)}
          </pre>
        </details>
      )
    }
    if (key === 'Status' || key === 'Action') {
      return (
        <span className='bg-muted rounded-md px-2 py-1'>
          {t(`Ops ${v}`, { defaultValue: String(v) })}
        </span>
      )
    }
    return String(v ?? '—')
  }
  return (
    <section className='bg-card space-y-3 rounded-xl border p-4'>
      <div className='flex flex-wrap items-center gap-3'>
        <strong>
          {t(`Ops ${p.resource}`)} · {query.data?.Total ?? 0}
        </strong>
        <Input
          className='max-w-52'
          placeholder={
            p.resource === 'users' ? t('Username') : t('Search this page')
          }
          value={q}
          onChange={(e) => {
            setQ(e.target.value)
            setPage(1)
          }}
        />
        {['rewards', 'events', 'progress'].includes(p.resource) && (
          <select
            aria-label={t('Status')}
            className={`${selectClass} max-w-36`}
            value={filter}
            onChange={(e) => {
              setFilter(e.target.value)
              setPage(1)
            }}
          >
            {[
              '',
              'ready',
              'review',
              'claim',
              'paid',
              'expired',
              'failed',
              'cancelled',
              'limited',
              'progress',
              'pending',
              'done',
            ].map((v) => (
              <option key={v} value={v}>
                {t(`Ops ${v || 'all'}`)}
              </option>
            ))}
          </select>
        )}
      </div>
      {query.isLoading && t('Loading...')}
      {query.isError && <p role='alert'>{query.error.message}</p>}
      <div className='overflow-x-auto'>
        <table className='w-full text-left text-sm whitespace-nowrap'>
          <thead className='bg-muted/60'>
            <tr>
              <th className='p-3'>{t('Actions')}</th>
              {columns[p.resource].map((k) => (
                <th className='p-3' key={k}>
                  {t(`Ops ${k}`, { defaultValue: k })}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {visible.map((r) => (
              <tr key={String(r.ID)} className='border-b'>
                <td className='p-2'>
                  <div className='flex gap-1'>
                    {p.pick && (
                      <Button
                        size='sm'
                        variant='outline'
                        onClick={() => p.pick?.(String(r.ID))}
                      >
                        {t('Points')}
                      </Button>
                    )}
                    {p.permissions &&
                      Number(r.Role) !== 100 &&
                      [1, 5, 10]
                        .filter((role) => role !== r.Role)
                        .map((role) => (
                          <Button
                            size='sm'
                            variant='outline'
                            key={role}
                            disabled={p.busy}
                            onClick={() =>
                              p.save('role', { UserID: r.ID, Role: role })
                            }
                          >
                            {t(`Ops role${role}`)}
                          </Button>
                        ))}
                    {p.role >= 10 &&
                      p.resource === 'rewards' &&
                      (r.Status === 'review' ||
                        (!!r.Creator &&
                          ['ready', 'failed', 'claim'].includes(
                            String(r.Status)
                          ))) &&
                      (r.Status === 'review'
                        ? ['approve', 'cancel']
                        : ['cancel']
                      ).map((a) => (
                        <Button
                          size='sm'
                          disabled={p.busy}
                          key={a}
                          onClick={() => p.save(a, { ID: r.ID })}
                        >
                          {t(`Ops ${a}`)}
                        </Button>
                      ))}
                    {p.role >= 10 &&
                      ['events', 'rewards'].includes(p.resource) &&
                      r.Status === 'failed' && (
                        <Button
                          size='sm'
                          disabled={p.busy}
                          onClick={() =>
                            p.save(
                              p.resource === 'events' ? 'event' : 'retry',
                              { ID: r.ID }
                            )
                          }
                        >
                          {t('Retry')}
                        </Button>
                      )}
                  </div>
                </td>
                {columns[p.resource].map((k) => (
                  <td className='px-3 py-3' key={k}>
                    {render(k, r[k])}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {!query.isLoading && !visible.length && (
        <p className='text-muted-foreground p-6 text-center'>
          {t('No results')}
        </p>
      )}
      <div className='flex justify-end gap-3'>
        <Button
          size='sm'
          variant='outline'
          disabled={page <= 1}
          onClick={() => setPage(page - 1)}
        >
          {t('Previous')}
        </Button>
        {page}
        <Button
          size='sm'
          variant='outline'
          disabled={page * 50 >= (query.data?.Total ?? 0)}
          onClick={() => setPage(page + 1)}
        >
          {t('Next')}
        </Button>
      </div>
    </section>
  )
}

// Points shows the effective balance after lazy expiry and uses an explicit request key per adjustment.
export function Points(p: Actions & { user: string }) {
  const { t } = useTranslation()
  const [user, set] = useState(p.user)
  const [action, choose] = useState('grant')
  const [request, key] = useState<string>(crypto.randomUUID())
  const [view, show] = useState('records')
  return (
    <div className='space-y-4'>
      <label className='block max-w-xs'>
        {t('Ops UserID')}
        <Input
          type='number'
          min={1}
          value={user}
          onChange={(e) => set(e.target.value)}
        />
      </label>
      {Number(user) > 0 && <Balance uid={p.uid} user={user} />}
      {p.role >= 10 && Number(user) > 0 && (
        <form
          key={user + action}
          className='flex flex-wrap items-end gap-3 rounded-xl border p-4'
          onSubmit={(e) => {
            e.preventDefault()
            const data = new FormData(e.currentTarget)
            const body: Row = {
              request_key: request,
              confirm: true,
              reason: data.get('reason'),
            }
            body[action === 'refund' ? 'debit_record_id' : 'amount'] =
              data.get('amount')
            if (action === 'grant') body.scope = data.get('scope')
            if (data.get('expires')) {
              body.expires_at =
                new Date(String(data.get('expires'))).getTime() / 1000
            }
            p.save(`/api/operation/points/${user}/${action}`, body)
          }}
        >
          <label>
            {t('Actions')}
            <select
              className={selectClass}
              value={action}
              onChange={(e) => choose(e.target.value)}
            >
              {['grant', 'debit', 'refund'].map((x) => (
                <option key={x} value={x}>
                  {t(`Ops ${x}`)}
                </option>
              ))}
            </select>
          </label>
          <label>
            {t(action === 'refund' ? 'Ops DebitRecordID' : 'Ops Amount')}
            <Input name='amount' pattern='[1-9][0-9]*' required />
          </label>
          {action === 'grant' && (
            <label>
              {t('Point usage')}
              <select name='scope' className={selectClass}>
                {pointScopes.map((scope) => (
                  <option key={scope} value={scope}>
                    {t(`Point scope ${scope}`)}
                  </option>
                ))}
              </select>
            </label>
          )}
          {action === 'grant' && (
            <label>
              {t('Ops ExpiresAt')}
              <Input name='expires' type='datetime-local' />
            </label>
          )}
          <label>
            {t('Reason')}
            <Input name='reason' required />
          </label>
          <Button disabled={p.busy} type='submit'>
            {t('Confirm adjustment')}
          </Button>
          <Button
            type='button'
            variant='outline'
            onClick={() => key(crypto.randomUUID())}
          >
            {t('New request')}
          </Button>
          <small>{request}</small>
        </form>
      )}
      <div className='flex gap-2'>
        {['records', 'batches'].map((x) => (
          <Button
            variant={x === view ? 'default' : 'outline'}
            key={x}
            onClick={() => show(x)}
          >
            {t(`Ops ${x}`)}
          </Button>
        ))}
      </div>
      <Records {...p} user={user} key={view + user} resource={view} />
    </div>
  )
}

// Balance reads only the selected account.
function Balance({ uid, user }: { uid: number; user: string }) {
  const { t } = useTranslation()
  const q = useOperation<Record<string, string>>(`account?user=${user}`, uid)
  if (!q.data) return <p>{q.error?.message ?? t('Loading...')}</p>
  return (
    <div className='grid grid-cols-2 gap-3 md:grid-cols-5'>
      {Object.entries(q.data).map(([key, value]) => (
        <div className='bg-card rounded-xl border p-4' key={key}>
          <span className='text-muted-foreground text-sm'>
            {t(`Account ${key}`)}
          </span>
          <strong className='block text-xl'>{value}</strong>
        </div>
      ))}
    </div>
  )
}
