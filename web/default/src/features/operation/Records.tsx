import {
  ChevronLeft,
  ChevronRight,
  Search,
  UserRound,
  Inbox,
} from 'lucide-react'
import { type ReactNode, useState } from 'react'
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
import { cn } from '@/lib/utils'

import { type Page, type Row, useOperation } from './lib/api'
import { fieldLabel, fieldValue, type ReviewAction } from './lib/review'
import { recordStatuses, selectClass } from './lib/schema'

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

const numericFields = new Set([
  'Amount',
  'Delta',
  'Balance',
  'Remaining',
  'Target',
  'Progress',
  'Processed',
  'Failed',
  'Used',
  'Expected',
])
const wrapFields = new Set([
  'Failure',
  'Reason',
  'IPHash',
  'RequestKey',
  'Object',
  'Username',
  'DisplayName',
])

// 共用运营记录布局。窄栏中把列头放回每条记录内，保留全部字段和操作。
export function OperationTable({
  rows,
  fields,
  heading,
  cell,
  actions,
  page,
  total,
  turn,
}: {
  rows: Row[]
  fields: string[]
  heading: (key: string) => string
  cell: (key: string, row: Row) => ReactNode
  actions?: (row: Row) => ReactNode
  page: number
  total: number
  turn: (page: number) => void
}) {
  const { t } = useTranslation()
  return (
    <div className='@container/list min-w-0'>
      {rows.length ? (
        <div className='overflow-x-auto'>
          <table className='w-full text-start text-sm tabular-nums @max-2xl/list:block'>
            <thead className='bg-muted/60 text-muted-foreground border-y text-xs @max-2xl/list:sr-only'>
              <tr>
                {fields.map((k) => (
                  <th
                    scope='col'
                    key={k}
                    className={cn(
                      'px-4 py-3 text-start font-medium whitespace-nowrap',
                      numericFields.has(k) && 'text-end'
                    )}
                  >
                    {heading(k)}
                  </th>
                ))}
                {actions && (
                  <th
                    scope='col'
                    className='bg-muted sticky end-0 px-4 py-3 text-end font-medium whitespace-nowrap'
                  >
                    {t('Actions')}
                  </th>
                )}
              </tr>
            </thead>
            <tbody className='divide-y @max-2xl/list:block @max-2xl/list:border-t'>
              {rows.map((row) => (
                <tr
                  key={String(row.ID)}
                  className='hover:bg-muted/30 focus-within:bg-muted/30 transition-colors @max-2xl/list:grid @max-2xl/list:gap-2 @max-2xl/list:p-4'
                >
                  {fields.map((k) => (
                    <td
                      key={k}
                      className={cn(
                        'px-4 py-3 whitespace-nowrap @max-2xl/list:grid @max-2xl/list:grid-cols-[minmax(0,35%)_minmax(0,1fr)] @max-2xl/list:items-baseline @max-2xl/list:gap-3 @max-2xl/list:p-0 @max-2xl/list:text-end @max-2xl/list:wrap-anywhere @max-2xl/list:whitespace-normal',
                        numericFields.has(k) && 'text-end',
                        wrapFields.has(k) &&
                          '@2xl/list:max-w-64 @2xl/list:min-w-28 @2xl/list:wrap-anywhere @2xl/list:whitespace-normal'
                      )}
                    >
                      <span
                        aria-hidden
                        className='text-muted-foreground text-start text-xs @2xl/list:hidden'
                      >
                        {heading(k)}
                      </span>
                      <div className='min-w-0'>{cell(k, row)}</div>
                    </td>
                  ))}
                  {actions && (
                    <td className='bg-card px-4 py-2 @max-2xl/list:p-0 @max-2xl/list:has-[div:empty]:hidden @2xl/list:sticky @2xl/list:end-0'>
                      <div className='flex flex-wrap justify-end gap-2 @max-2xl/list:pt-1 @2xl/list:min-w-max @max-2xl/list:[&_button]:min-h-10'>
                        {actions(row)}
                      </div>
                    </td>
                  )}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <p
          role='status'
          className='text-muted-foreground flex items-center justify-center gap-2 border-t px-4 py-12 text-sm'
        >
          <Inbox aria-hidden className='size-5' />
          {t('No results')}
        </p>
      )}
      <footer className='flex flex-wrap items-center justify-between gap-2 border-t px-4 py-3 text-sm'>
        <span className='text-muted-foreground'>
          {t('Total')}{' '}
          <span className='text-foreground tabular-nums'>
            {total.toLocaleString()}
          </span>
        </span>
        <div className='flex items-center gap-2'>
          <Button
            size='icon'
            variant='outline'
            className='max-sm:size-10'
            aria-label={t('Previous page')}
            disabled={page <= 1}
            onClick={() => turn(page - 1)}
          >
            <ChevronLeft aria-hidden className='rtl:rotate-180' />
          </Button>
          <span
            aria-live='polite'
            className='min-w-12 text-center tabular-nums'
          >
            {page} / {Math.max(1, Math.ceil(total / 50))}
          </span>
          <Button
            size='icon'
            variant='outline'
            className='max-sm:size-10'
            aria-label={t('Next page')}
            disabled={page * 50 >= total}
            onClick={() => turn(page + 1)}
          >
            <ChevronRight aria-hidden className='rtl:rotate-180' />
          </Button>
        </div>
      </footer>
    </div>
  )
}

// Records uses server-side cursors for ledger history and paginated management queries.
export function Records(
  p: Actions & {
    resource: string
    activity?: string
    user?: string
    pick?: (id: string) => void
    permissions?: boolean
    initialStatus?: string
    onStatusChange?: (status: string) => void
  }
) {
  const { t } = useTranslation()
  const [page, setPage] = useState(1)
  const [q, setQ] = useState('')
  const [localStatus, setFilter] = useState('')
  const filter = p.onStatusChange ? (p.initialStatus ?? '') : localStatus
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
        <span className='bg-muted inline-flex items-center gap-1.5 rounded-md px-2 py-1 text-xs font-medium'>
          {key === 'Status' && (
            <span
              aria-hidden
              className={cn(
                'bg-muted-foreground size-1.5 shrink-0 rounded-full',
                (v === 1 ||
                  ['paid', 'done', 'published'].includes(String(v))) &&
                  'bg-success',
                ['review', 'pending', 'ready'].includes(String(v)) &&
                  'bg-warning',
                v === 'failed' && 'bg-destructive'
              )}
            />
          )}
          {userStatus && (v === 1 || v === 2)
            ? t(v === 1 ? 'Enabled' : 'Off')
            : fieldValue(key, v)}
        </span>
      )
    }
    return fieldValue(key, v)
  }
  return (
    <section className='bg-card min-w-0 overflow-hidden rounded-xl border'>
      <div className='flex flex-wrap items-center gap-2 p-4'>
        <h2 className='me-auto font-semibold max-sm:w-full'>
          {t(`Ops ${p.resource}`)}
        </h2>
        <div className='relative min-w-36 flex-1 sm:max-w-64'>
          <Search
            aria-hidden
            className='text-muted-foreground pointer-events-none absolute start-3 top-1/2 size-4 -translate-y-1/2'
          />
          <Input
            aria-label={
              p.resource === 'users' ? t('Username') : t('Search this page')
            }
            className='h-9 ps-9 max-sm:h-10'
            placeholder={
              p.resource === 'users' ? t('Username') : t('Search this page')
            }
            value={q}
            onChange={(e) => {
              setQ(e.target.value)
              setPage(1)
            }}
          />
        </div>
        {['rewards', 'events', 'progress'].includes(p.resource) && (
          <select
            aria-label={t('Status')}
            className={`${selectClass} max-w-36 max-sm:h-10 max-sm:max-w-[38%]`}
            value={filter}
            onChange={(e) => {
              if (p.onStatusChange) p.onStatusChange(e.target.value)
              else setFilter(e.target.value)
              setPage(1)
            }}
          >
            {recordStatuses.map((v) => (
              <option key={v} value={v}>
                {t(`Ops ${v || 'all'}`)}
              </option>
            ))}
          </select>
        )}
      </div>
      {query.isLoading && (
        <p
          role='status'
          className='text-muted-foreground border-t p-6 text-center text-sm'
        >
          {t('Loading...')}
        </p>
      )}
      {query.isError && (
        <p
          role='alert'
          className='text-destructive border-t p-4 text-sm wrap-anywhere'
        >
          {query.error.message}
        </p>
      )}
      {query.data && (
        <OperationTable
          rows={visible}
          fields={columns[p.resource]}
          heading={(k) => t(`Ops ${k}`, { defaultValue: k })}
          cell={(k, r) => render(k, r[k], r.Action)}
          page={page}
          turn={setPage}
          total={query.data.Total}
          actions={
            hasActions
              ? (r) => (
                  <>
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
                          variant={a === 'approve' ? 'default' : 'outline'}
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
                  </>
                )
              : undefined
          }
        />
      )}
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
      <div className='bg-card rounded-xl border px-4 sm:px-5'>
        <div className='flex flex-wrap items-center gap-x-5 gap-y-2 py-4'>
          <label className='flex flex-wrap items-center gap-2 text-sm font-medium'>
            <UserRound aria-hidden className='text-muted-foreground size-4' />
            {t('Ops UserID')}
            <Input
              className='h-9 w-44 flex-1 tabular-nums max-sm:h-10'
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
        </div>
        {valid && <Balance uid={p.uid} user={user} />}
      </div>
      {p.role >= 10 && valid && <Adjustment {...p} user={user} key={user} />}
      <div className='bg-muted inline-flex max-w-full flex-wrap gap-1 rounded-lg p-1'>
        {['records', 'batches'].map((x) => (
          <Button
            variant='ghost'
            className='aria-pressed:bg-card aria-pressed:text-foreground text-muted-foreground h-auto min-h-8 whitespace-normal max-sm:min-h-10'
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
      className='bg-card @container space-y-4 rounded-xl border p-4 sm:p-5'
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
      <div className='grid items-start gap-4 text-sm font-medium @lg:grid-cols-2 @2xl:grid-cols-3 [&_input]:h-9 max-sm:[&_input]:h-10 max-sm:[&_select]:h-10'>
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
        <Button
          className='h-9 max-sm:h-10 max-sm:w-full'
          disabled={p.busy}
          type='submit'
        >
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
    <div className='grid grid-cols-[repeat(auto-fit,minmax(min(100%,7rem),1fr))] gap-4 border-t py-4'>
      {Object.entries(q.data).map(([key, value]) => (
        <div className='min-w-0' key={key}>
          <span className='text-muted-foreground text-sm'>
            {t(`Account ${key}`)}
          </span>
          <strong className='mt-1 block text-lg font-semibold wrap-anywhere tabular-nums'>
            {value}
          </strong>
        </div>
      ))}
    </div>
  )
}
