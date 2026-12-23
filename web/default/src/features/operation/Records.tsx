import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { operationRequestId } from '@/lib/operation-client'

import { type Page, type Row, useOperation } from './lib/api'
import { fieldLabel, fieldValue, type ReviewAction } from './lib/review'
import { selectClass } from './lib/schema'

export type Actions = {
  uid: number
  role: number
  busy: boolean
  save: ReviewAction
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
  const hasActions =
    !!p.pick ||
    !!p.permissions ||
    (p.role >= 10 && ['rewards', 'events'].includes(p.resource))
  const render = (key: string, v: unknown, action: unknown) => {
    if (['Previous', 'Current', 'Rule'].includes(key)) {
      let value = v
      // 调账前余额是完整的十进制 int64，直接保留原文可避免大整数被舍入。
      if (typeof v === 'string' && !/^-?\d+$/.test(v.trim())) {
        try {
          value = JSON.parse(v)
        } catch {
          if (/^\s*[[{]/.test(v)) return t('Records unavailable')
        }
      }
      if (value == null) return '—'
      return (
        <Dialog>
          <DialogTrigger render={<Button size='sm' variant='outline' />}>
            {t('Details')}
          </DialogTrigger>
          <DialogContent className='sm:max-w-lg'>
            <DialogHeader>
              <DialogTitle className='pe-6'>
                {action ? `${fieldValue('Action', action)} · ` : ''}
                {fieldLabel(key)}
              </DialogTitle>
            </DialogHeader>
            <div className='max-h-[65dvh] min-w-0 overflow-auto overscroll-contain pe-1 wrap-anywhere'>
              <AuditValue
                name={action === 'role' ? 'Role' : key}
                value={value}
              />
            </div>
          </DialogContent>
        </Dialog>
      )
    }
    if (key === 'Status' || key === 'Action') {
      const userStatus = p.resource === 'users' && key === 'Status'
      return (
        <span className='bg-muted rounded-md px-2 py-1'>
          {userStatus && (v === 1 || v === 2)
            ? t(v === 1 ? 'Enabled' : 'Disabled')
            : fieldValue(key, v)}
        </span>
      )
    }
    return fieldValue(key, v)
  }
  return (
    <section className='bg-card space-y-3 rounded-xl border p-4'>
      <div className='flex flex-wrap items-center gap-3'>
        <strong>
          {t(`Ops ${p.resource}`)} · {query.data?.Total ?? 0}
        </strong>
        <Input
          aria-label={
            p.resource === 'users' ? t('Username') : t('Search this page')
          }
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
              {hasActions && <th className='p-3'>{t('Actions')}</th>}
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
                {hasActions && (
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
                                p.save(
                                  'role',
                                  { UserID: r.ID, Role: role },
                                  { previous: r }
                                )
                              }
                            >
                              {t(`Ops role${role}`)}
                            </Button>
                          ))}
                      {p.role >= 10 &&
                        p.resource === 'rewards' &&
                        r.Status === 'review' &&
                        ['approve', 'cancel'].map((a) => (
                          <Button
                            size='sm'
                            disabled={p.busy}
                            key={a}
                            onClick={() =>
                              p.save(a, { ID: r.ID }, { previous: r })
                            }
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
                                { ID: r.ID },
                                { previous: r }
                              )
                            }
                          >
                            {t('Retry')}
                          </Button>
                        )}
                    </div>
                  </td>
                )}
                {columns[p.resource].map((k) => (
                  <td className='px-3 py-3' key={k}>
                    {render(k, r[k], r.Action)}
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

// 历史快照按业务字段展开。凭证字段即使出现在旧版本里，也不输出内容。
function AuditValue({
  name,
  value,
  parentKind,
}: {
  name: string
  value: unknown
  parentKind?: unknown
}) {
  const { t } = useTranslation()
  if (
    /password|secret|credential|private.?key|api.?key|^key$|^token$|access.?token/i.test(
      name
    )
  ) {
    return t('Redacted')
  }
  if (
    value == null ||
    typeof value !== 'object' ||
    (Array.isArray(value) && value.every((v) => typeof v !== 'object'))
  ) {
    return fieldValue(name, value, parentKind)
  }
  const entries = Object.entries(value)
  if (!entries.length) return '—'
  const kind = 'Kind' in value ? value.Kind : undefined
  return (
    <dl className='divide-y'>
      {entries.map(([key, v]) => (
        <div
          key={key}
          className='flex flex-wrap justify-between gap-x-3 gap-y-1 py-2'
        >
          <dt className='text-muted-foreground'>
            {Array.isArray(value)
              ? `#${Number(key) + 1}`
              : fieldLabel(key, kind)}
          </dt>
          <dd className={v && typeof v === 'object' ? 'w-full ps-2' : ''}>
            <AuditValue name={key} value={v} parentKind={kind} />
          </dd>
        </div>
      ))}
    </dl>
  )
}

// 请求标识与一次调账绑定。取消、失败后重试沿用原标识，成功后须显式新建。
export function Points(p: Actions & { user: string; saved: number }) {
  const { t } = useTranslation()
  const [user, set] = useState(p.user)
  const [view, show] = useState('records')
  const valid = /^[1-9]\d*$/.test(user) && Number.isSafeInteger(Number(user))
  return (
    <div className='space-y-4'>
      <label className='grid max-w-xs gap-1.5 text-sm font-medium'>
        {t('Ops UserID')}
        <Input
          inputMode='numeric'
          value={user}
          onChange={(e) => set(e.target.value.trim())}
          aria-invalid={!!user && !valid}
        />
      </label>
      {!valid && (
        <p className='text-muted-foreground text-sm'>
          {t('Enter a valid user ID to view the account.')}
        </p>
      )}
      {valid && <Balance uid={p.uid} user={user} />}
      {p.role >= 10 && valid && <Adjustment {...p} user={user} key={user} />}
      <div className='flex gap-2'>
        {['records', 'batches'].map((x) => (
          <Button
            variant={x === view ? 'default' : 'outline'}
            key={x}
            aria-pressed={x === view}
            onClick={() => show(x)}
          >
            {t(`Ops ${x}`)}
          </Button>
        ))}
      </div>
      {(!user || valid) && (
        <Records {...p} user={user} key={view + user} resource={view} />
      )}
    </div>
  )
}

function Adjustment(p: Actions & { user: string; saved: number }) {
  const { t } = useTranslation()
  const [action, choose] = useState('grant')
  const [request, key] = useState(operationRequestId)
  const [stamp, reset] = useState(p.saved)
  const [error, setError] = useState('')
  if (stamp !== p.saved) {
    return (
      <div
        role='status'
        className='bg-card flex flex-wrap items-center justify-between gap-3 rounded-xl border p-4 text-sm'
      >
        {t(
          'This request has been processed. Start a new adjustment to continue.'
        )}
        <Button
          variant='outline'
          onClick={() => {
            key(operationRequestId())
            reset(p.saved)
          }}
        >
          {t('New adjustment')}
        </Button>
      </div>
    )
  }
  return (
    <form
      className='bg-card space-y-4 rounded-xl border p-4 sm:p-5'
      onSubmit={(e) => {
        e.preventDefault()
        const data = new FormData(e.currentTarget)
        const reason = String(data.get('reason') ?? '').trim()
        if (!reason || new TextEncoder().encode(reason).length > 500) {
          setError(
            t('Check the highlighted fields. Use a reason of up to 500 bytes.')
          )
          return
        }
        const body: Row = { request_key: request, confirm: true, reason }
        body[action === 'refund' ? 'debit_record_id' : 'amount'] =
          data.get('amount')
        if (data.get('expires')) {
          body.expires_at =
            new Date(String(data.get('expires'))).getTime() / 1000
        }
        p.save(`/api/operation/points/${p.user}/${action}`, body)
      }}
    >
      <h2 className='font-semibold'>{t('Point adjustment')}</h2>
      <div className='grid items-start gap-4 text-sm font-medium sm:grid-cols-2 lg:grid-cols-3'>
        <label className='grid min-w-0 gap-1.5'>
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
        <label className='grid min-w-0 gap-1.5'>
          {t(action === 'refund' ? 'Ops DebitRecordID' : 'Point amount')}
          <Input
            key={action}
            name='amount'
            inputMode='numeric'
            pattern='[1-9][0-9]*'
            maxLength={19}
            required
          />
        </label>
        {action === 'grant' && (
          <label className='grid min-w-0 gap-1.5'>
            {t('Ops ExpiresAt')}
            <Input name='expires' type='datetime-local' />
            <span className='text-muted-foreground text-xs font-normal'>
              {t('Leave blank for permanent validity')}
            </span>
          </label>
        )}
        <label className='col-span-full grid min-w-0 gap-1.5'>
          {t('Reason')}
          <Input
            name='reason'
            placeholder={t('Explain why this change is needed')}
            required
            maxLength={500}
            onChange={() => setError('')}
            aria-invalid={!!error}
          />
          {error && (
            <span role='alert' className='text-destructive text-xs'>
              {error}
            </span>
          )}
        </label>
      </div>
      <div className='flex justify-end'>
        <Button disabled={p.busy} type='submit'>
          {t('Review adjustment')}
        </Button>
      </div>
    </form>
  )
}

// Balance reads only the selected account.
function Balance({ uid, user }: { uid: number; user: string }) {
  const { t } = useTranslation()
  const q = useOperation<Record<string, string>>(`account?user=${user}`, uid)
  if (!q.data) return <p>{q.error?.message ?? t('Loading...')}</p>
  return (
    <div className='grid grid-cols-2 gap-3 sm:grid-cols-3 xl:grid-cols-6'>
      {Object.entries(q.data).map(([key, value]) => (
        <div className='bg-card rounded-xl border p-4' key={key}>
          <span className='text-muted-foreground text-sm'>
            {t(`Account ${key}`)}
          </span>
          <strong className='block text-xl wrap-anywhere tabular-nums'>
            {value}
          </strong>
        </div>
      ))}
    </div>
  )
}
