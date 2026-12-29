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
import { Input } from '@/components/ui/input'
import { useDebounce } from '@/hooks/use-debounce'
import { operationRequestId } from '@/lib/operation-client'
import { ROLE } from '@/lib/roles'
import { cn } from '@/lib/utils'

import { type Page, type Row, useOperation } from './lib/api'
import {
  auditAction,
  fieldLabel,
  fieldValue,
  operationUsername,
  type ReviewAction,
  userFields,
} from './lib/review'
import { recordStatuses, selectClass } from './lib/schema'
import { RecordDetails } from './RecordDetails'
import { UserPicker } from './UserPicker'

export type Actions = {
  uid: number
  role: number
  busy: boolean
  save: ReviewAction
}
const assignableRoles: number[] = [ROLE.USER, ROLE.USER_MANAGER, ROLE.ADMIN]
const columns: Record<string, string[]> = {
  users: ['Username', 'DisplayName', 'Role', 'Status', 'LastLoginAt'],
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
    'Result',
    'CreateTime',
    'RequestID',
    'Details',
  ],
  sweeps: ['CreateTime', 'Processed', 'Failed', 'Status'],
  batches: [
    'UserID',
    'ID',
    'Remaining',
    'ExpiresAt',
    'PointRecordID',
    'CreateTime',
  ],
  records: [
    'UserID',
    'ID',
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
  'RequestID',
  'Object',
  'Username',
  'DisplayName',
  ...userFields,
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
                          '@2xl/list:max-w-64 @2xl/list:min-w-28 @2xl/list:wrap-anywhere @2xl/list:whitespace-normal',
                        (k === 'Username' || userFields.has(k)) &&
                          '@2xl/list:min-w-32'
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

// 用户与审计在后端筛选再分页。仅权限管理页允许超管确认后替换用户的唯一角色。
export function Records(
  p: Actions & {
    resource: string
    activity?: string
    user?: string
    username?: string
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
  const audit = p.resource === 'audit'
  const auditSearch = useDebounce(audit ? q.trim() : '', 300)
  let searchLabel = t('Search this page')
  if (p.resource === 'users') searchLabel = t('Username')
  if (audit) {
    searchLabel = [
      t('Ops ActorID'),
      t('Ops Action'),
      t('Ops Object'),
      t('Ops RequestID'),
    ].join(' / ')
  }
  const params = new URLSearchParams({ page: String(page) })
  if (p.activity) params.set('activity', p.activity)
  if (p.user) params.set('user', p.user)
  if (p.username) params.set('username', p.username)
  if (p.resource === 'users' && q) params.set('q', q)
  if (auditSearch) params.set('q', auditSearch)
  if (filter) params.set(audit ? 'result' : 'status', filter)
  const query = useOperation<Page>(`${p.resource}?${params}`, p.uid)
  const names = query.data?.Usernames
  const rows = query.data?.Rows ?? []
  const keyword = q.trim().toLowerCase()
  // 风控原因是系统枚举，其他记录的同名字段可包含人工备注。
  const recordValue = (key: string, value: unknown) =>
    fieldValue(
      p.resource === 'risk' && key === 'Reason' ? 'RiskReason' : key,
      value,
      undefined,
      names
    )
  // 本页搜索同时匹配已展示的名称和原始业务字段，保留按流水号查找的能力。
  const visible = rows.filter(
    (r) =>
      !keyword ||
      audit ||
      p.resource === 'users' ||
      JSON.stringify(r).toLowerCase().includes(keyword) ||
      columns[p.resource].some((key) =>
        recordValue(key, r[key]).toLowerCase().includes(keyword)
      )
  )
  const reviewRow = (r: Row) => ({
    previous: { ...r, Username: operationUsername(r.UserID, names) },
  })
  const hasActions =
    !!p.pick || (p.role >= 10 && ['rewards', 'events'].includes(p.resource))
  // 主列使用业务名称，操作码在详情中按需查看，事件和风控原值保留在提示里。
  const render = (key: string, row: Row) => {
    const v = row[key]
    if (key === 'Role' && p.permissions && p.role === ROLE.SUPER_ADMIN) {
      const current = Number(v)
      if (current === ROLE.SUPER_ADMIN) return fieldValue(key, v)
      return (
        <select
          aria-label={`${t('Ops role')} · ${row.Username}`}
          className={cn(selectClass, 'w-auto')}
          disabled={p.busy}
          value={current}
          onChange={(event) =>
            p.save(
              'role',
              {
                UserID: row.ID,
                PreviousRole: current,
                Role: Number(event.target.value),
              },
              { previous: row }
            )
          }
        >
          {!assignableRoles.includes(current) && (
            <option disabled value={current}>
              {fieldValue(key, v)}
            </option>
          )}
          {assignableRoles.map((role) => (
            <option key={role} value={role}>
              {fieldValue(key, role)}
            </option>
          ))}
        </select>
      )
    }
    if (key === 'Details' || key === 'Rule') {
      return <RecordDetails row={row} audit={audit} names={names} />
    }
    if (audit && key === 'Action') {
      const code = String(v)
      return <span title={code}>{auditAction(code)}</span>
    }
    if (audit && key === 'Result' && v === 'failed') {
      return <span className='text-destructive'>{t('Ops failed')}</span>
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
    const text = recordValue(key, v)
    if (['Reason', 'Failure', 'Kind'].includes(key) && v && text !== v) {
      return <span title={String(v)}>{text}</span>
    }
    return text
  }
  return (
    <section className='bg-card min-w-0 overflow-hidden rounded-xl border'>
      <div className='flex flex-wrap items-center gap-2 p-4'>
        <h2 className='me-auto font-semibold max-sm:w-full'>
          {p.permissions ? t('Ops permissions') : t(`Ops ${p.resource}`)}
        </h2>
        <div
          className={cn(
            'relative min-w-36 flex-1',
            audit ? 'sm:max-w-sm' : 'sm:max-w-64'
          )}
        >
          <Search
            aria-hidden
            className='text-muted-foreground pointer-events-none absolute start-3 top-1/2 size-4 -translate-y-1/2'
          />
          <Input
            aria-label={searchLabel}
            type={audit ? 'search' : 'text'}
            className='h-9 ps-9 max-sm:h-10'
            placeholder={searchLabel}
            maxLength={audit ? 128 : undefined}
            value={q}
            onChange={(e) => {
              setQ(e.target.value)
              setPage(1)
            }}
          />
        </div>
        {['audit', 'rewards', 'events', 'progress'].includes(p.resource) && (
          <select
            aria-label={audit ? t('Ops Result') : t('Status')}
            className={`${selectClass} max-w-36 max-sm:h-10 max-sm:max-w-[38%]`}
            value={filter}
            onChange={(e) => {
              if (p.onStatusChange) p.onStatusChange(e.target.value)
              else setFilter(e.target.value)
              setPage(1)
            }}
          >
            {(audit ? ['', 'success', 'failed'] : recordStatuses).map((v) => (
              <option key={v} value={v}>
                {t(`Ops ${v || 'all'}`)}
              </option>
            ))}
          </select>
        )}
        {audit && (q || filter) && (
          <Button
            variant='ghost'
            size='sm'
            onClick={() => {
              setQ('')
              setFilter('')
              setPage(1)
            }}
          >
            {t('Clear filters')}
          </Button>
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
          heading={(k) => {
            if (k === 'Details') return t('Details')
            if (k === 'Kind' && p.resource === 'events') return t('Type')
            if (k === 'Attempts' && p.resource === 'events') {
              return t('Attempt count')
            }
            if (k === 'ID' && p.resource === 'records') return t('Record ID')
            if (k === 'ID' && p.resource === 'batches') return t('Batch ID')
            return fieldLabel(k)
          }}
          cell={render}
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
                    {p.role >= 10 &&
                      p.resource === 'rewards' &&
                      r.Status === 'review' &&
                      ['approve', 'cancel'].map((a) => (
                        <Button
                          size='sm'
                          variant={a === 'approve' ? 'default' : 'outline'}
                          disabled={p.busy}
                          key={a}
                          onClick={() => p.save(a, { ID: r.ID }, reviewRow(r))}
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
                              reviewRow(r)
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

// 筛选只访问只读列表。明确选中后才查询账户，避免联想输入触发余额清算。
export function Points(p: Actions & { user: string; saved: number }) {
  const { t } = useTranslation()
  const [user, setUser] = useState(() =>
    /^[1-9]\d*$/.test(p.user) && Number.isSafeInteger(Number(p.user))
      ? p.user
      : ''
  )
  const [search, setSearch] = useState('')
  const [view, show] = useState('records')
  const keyword = useDebounce(search.trim(), 300)
  const account = useOperation<Record<string, string>>(
    `account?user=${user}`,
    p.uid,
    !!user
  )
  const username = account.isError ? undefined : account.data?.Username
  return (
    <div className='space-y-4'>
      <div className='bg-card rounded-xl border px-4 sm:px-5'>
        <div className='flex flex-wrap items-center gap-x-3 gap-y-2 py-4'>
          <label
            htmlFor='point-account'
            className='flex min-h-8 items-center gap-2 text-sm font-medium max-sm:order-first'
          >
            <UserRound aria-hidden className='text-muted-foreground size-4' />
            {t('Username')}
          </label>
          <UserPicker
            id='point-account'
            uid={p.uid}
            resource='account'
            search={search}
            selected={username ? { id: Number(user), username } : null}
            onSearch={(text) => {
              setUser('')
              setSearch(text)
            }}
            onSelect={(item) => {
              setUser(String(item.id))
              setSearch(item.username)
            }}
          />
          {(user || search) && (
            <Button
              variant='ghost'
              className='max-sm:order-first max-sm:ms-auto'
              size='sm'
              onClick={() => {
                setUser('')
                setSearch('')
              }}
            >
              {t('Clear filters')}
            </Button>
          )}
          {!user && (
            <p className='text-muted-foreground text-sm'>
              {t('Select a username to view the account.')}
            </p>
          )}
          {account.isLoading && <p role='status'>{t('Loading...')}</p>}
          {account.isError && <p role='alert'>{account.error.message}</p>}
        </div>
        {username && account.data && <Balance data={account.data} />}
      </div>
      {p.role === ROLE.SUPER_ADMIN && user && username && (
        <Adjustment {...p} user={user} username={username} key={user} />
      )}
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
      <Records
        {...p}
        user={user}
        username={user ? undefined : keyword}
        key={JSON.stringify([view, user, user ? '' : keyword])}
        resource={view}
      />
    </div>
  )
}

// 同一次调账沿用请求标识，按操作类型提交金额或原扣减记录，复核后生效。
function Adjustment(
  p: Actions & { user: string; username: string; saved: number }
) {
  const { t } = useTranslation()
  const [action, choose] = useState('grant')
  const [request, key] = useState(operationRequestId)
  const [stamp, reset] = useState(p.saved)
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
        const body: Row = { request_key: request, confirm: true }
        body[action === 'refund' ? 'debit_record_id' : 'amount'] =
          data.get('amount')
        if (data.get('expires')) {
          body.expires_at =
            new Date(String(data.get('expires'))).getTime() / 1000
        }
        p.save(`/api/operation/points/${p.user}/${action}`, body, {
          previous: { Username: p.username },
        })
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

// 只展示账户汇总指标，用户名已在上方选择器中显示。
function Balance({ data }: { data: Record<string, string> }) {
  const { t } = useTranslation()
  const { Username: _username, ...balances } = data
  return (
    <div className='grid grid-cols-[repeat(auto-fit,minmax(min(100%,7rem),1fr))] gap-4 border-t py-4'>
      {Object.entries(balances).map(([key, value]) => (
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
