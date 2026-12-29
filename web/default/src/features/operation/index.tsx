import {
  useIsFetching,
  useMutation,
  useQueryClient,
} from '@tanstack/react-query'
import { Link, useLocation, useNavigate } from '@tanstack/react-router'
import {
  ArrowLeft,
  RefreshCw,
  LayoutDashboard,
  Coins,
  Gem,
  Store,
  Gift,
  ReceiptText,
  ShieldCheck,
  Settings2,
  Cable,
  CreditCard,
  UsersRound,
  Search,
  Plus,
  ChevronRight,
  ChevronLeft,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { WorkspaceLayout } from '@/components/layout/components/authenticated-layout'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useDirectorSettings } from '@/features/director/hooks/use-director-settings'
import { applySystemTitle } from '@/lib/dom-utils'
import { ROLE } from '@/lib/roles'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

import { Billing } from './Billing'
import { CanvasSettings } from './canvas'
import { canOpen, menuForTab } from './canvas/permissions'
import {
  type AdjustmentTarget,
  PointAdjustment,
} from './canvas/PointAdjustment'
import { isCanvasTab } from './canvas/schema'
import { usePermissions } from './canvas/use-permissions'
import { Channels } from './Channels'
import { Editor, Field } from './Editor'
import { Epay } from './Epay'
import { Growth } from './Growth'
import {
  type Campaign,
  type Config,
  type Row,
  useOperation,
  write,
} from './lib/api'
import {
  changeRows,
  changedKeys,
  fieldLabel,
  fieldValue,
  type OperationReview,
  type ReviewAction,
} from './lib/review'
import { categories, selectClass } from './lib/schema'
import { DirectoryOperator, useListUsernames } from './lib/use-list-usernames'
import { OperationRows } from './OperationDialog'
import { OperationReviewDialog } from './OperationReviewDialog'
import { OperationSidebar, type OperationGroup } from './OperationSidebar'
import { type Actions, Records } from './Records'
import { SiteName } from './SiteName'
import { Smtp } from './Smtp'
import { Summary } from './Summary'
import { UserLookupStatus } from './UserListField'

const billingTabs = ['orders', 'price', 'service', 'policy']
const growthTabs = ['invites', 'vouchers', 'redeemed', 'growth']
// 三个业务组沿用原 tab 和权限。每组独立过滤和排序，旧收藏链接仍直达原页面。
const groups: OperationGroup[] = [
  {
    Icon: LayoutDashboard,
    label: 'Ops overview',
    items: ['overview'],
    system: false,
  },
  {
    Icon: Coins,
    label: 'Canvas points',
    items: ['accounts', 'benefits', 'pricing'],
    system: false,
  },
  {
    Icon: Gem,
    label: 'Membership management',
    items: ['plans', 'members'],
    system: false,
  },
  {
    Icon: Store,
    label: 'Points store',
    items: ['packs', 'customers'],
    system: false,
  },
  {
    Icon: ReceiptText,
    label: 'Usage logs',
    items: ['usage'],
    system: false,
  },
  {
    Icon: UsersRound,
    label: 'Accounts and permissions',
    items: ['directory', 'access'],
    system: true,
  },
  {
    Icon: Gift,
    label: 'Reward campaigns',
    items: ['activities', 'tasks', 'rewards', 'progress', 'statistics'],
    system: false,
  },
  { Icon: UsersRound, label: 'User growth', items: growthTabs, system: false },
  {
    Icon: ReceiptText,
    label: 'Model billing',
    items: billingTabs,
    system: false,
  },
  { Icon: Settings2, label: 'Ops settings', items: ['settings'], system: true },
  { Icon: Cable, label: 'Channel settings', items: ['channels'], system: true },
  { Icon: CreditCard, label: 'Epay gateway', items: ['epay'], system: true },
  {
    Icon: ShieldCheck,
    label: 'Controls and audit',
    items: ['permissions', 'audit', 'risk', 'events', 'sweeps'],
    system: true,
  },
]

declare module '@tanstack/react-router' {
  interface HistoryState {
    operationAccount?: { operator: number; username: string }
  }
}

type OperationProps = {
  role: number
  requestedTab?: string
  initialStatus?: string
}

// 旧收藏链接进入对应的新页面。仅在本条历史中带入用户名，切换账号或角色后销毁调账确认单。
export function Operations(props: OperationProps) {
  const uid = useAuthStore((s) => s.auth.user?.id) ?? 0
  const target = useLocation({
    select: (location) => location.state.operationAccount,
  })
  let tab = props.requestedTab
  if (tab === 'points') tab = 'accounts'
  if (tab === 'users') tab = 'directory'
  const selected =
    tab === 'accounts' && target?.operator === uid ? target.username : ''
  return (
    <OperationWorkspace
      {...props}
      key={JSON.stringify([uid, props.role, tab, selected])}
      requestedTab={tab}
      uid={uid}
      selected={selected}
    />
  )
}

// 按当前账号实时权限生成可见分组，工作区内的编辑和提交状态独立于其他页面。
function OperationWorkspace({
  role,
  requestedTab,
  initialStatus,
  uid,
  selected,
}: OperationProps & {
  uid: number
  selected: string
}) {
  const { t } = useTranslation()
  const { legacyModels, isPending } = useDirectorSettings()
  const navigate = useNavigate({ from: '/operation' })
  const permissions = usePermissions(uid)
  const access = permissions.isError ? undefined : permissions.data
  const canReadUsers = canOpen(access, 'directory')
  const canReadAccounts = canOpen(access, 'accounts')
  const refreshing = useIsFetching({ queryKey: ['operation', uid] }) > 0
  const open = (tab: string) =>
    void navigate({ search: tab === 'overview' ? {} : { tab } })
  const [saved, markSaved] = useState(0)
  const client = useQueryClient()
  const refresh = () => client.invalidateQueries({ queryKey: ['operation'] })
  const config = useOperation<Config>('settings', uid)
  const [review, setReview] = useState<OperationReview>()
  const [adjusting, setAdjusting] = useState<AdjustmentTarget>()
  const mutation = useMutation({
    mutationFn: ({ action, body }: { action: string; body: Row }) =>
      write(action, body, true),
    // 失败信息固定显示在确认按钮上方，避免全局错误提示重复遮挡表单。
    onError: () => undefined,
    onSuccess: async (data, { action }) => {
      if (action === 'site') {
        client.setQueryData(['operation', uid, 'site'], data)
        applySystemTitle(data.Name)
        await client.invalidateQueries({ queryKey: ['status'], exact: true })
      } else {
        const updates = [refresh()]
        // 以确认单提交的目标账号为准，选中本人账号调账也要同步更新顶栏和明细。
        if (action.startsWith(`/api/operation/points/${uid}/`)) {
          updates.push(
            client.invalidateQueries({ queryKey: ['canvas', uid] }),
            client.invalidateQueries({ queryKey: ['rewards', uid] })
          )
        }
        await Promise.all(updates)
        setAdjusting(undefined)
        markSaved((v) => v + 1)
      }
      setReview(undefined)
      toast.success(t('Saved'))
    },
  })
  const save: ReviewAction = (action, body, context) => {
    if (mutation.isPending || review) return
    mutation.reset()
    setReview({ action, body, ...context })
  }
  const p = { role, uid, busy: mutation.isPending, save }
  const tabLabels: Record<string, string> = {
    benefits: t('Gifts and support'),
    packs: t('Point packs'),
    plans: t('Membership tiers'),
    pricing: t('Model pricing'),
    statistics: t('Campaign budgets'),
    accounts: t('User balances'),
    members: t('Members'),
    customers: t('Store customers'),
    directory: t('User management'),
    access: t('Access and dictionaries'),
    usage: t('Usage logs'),
  }
  const sortedMenus = new Map<string, number>()
  for (const key of Object.keys(tabLabels)) {
    if (!isCanvasTab(key)) continue
    const menu = menuForTab(access, key)
    if (!menu) continue
    sortedMenus.set(key, menu.sort)
    if (
      menu.route ||
      (key !== 'plans' && key !== 'packs' && !menu.id.startsWith('menu_'))
    ) {
      tabLabels[key] = menu.name
    }
  }
  const visible = groups
    .map(({ items: tabs, ...group }) => ({
      ...group,
      items: tabs
        .filter((k) => {
          if (isCanvasTab(k)) {
            return canOpen(access, k)
          }
          // 用户权限管理仍须经过目录权限校验。
          if (k === 'permissions') return role === 100 && canReadUsers
          if (!legacyModels && ['price', 'service', 'policy'].includes(k)) {
            return false
          }
          if (['settings', 'channels', 'epay', 'audit', 'policy'].includes(k)) {
            return role === 100
          }
          if (['events', 'risk', 'sweeps'].includes(k)) return role >= 10
          return true
        })
        .sort(
          (a, b) =>
            (sortedMenus.get(a) ?? Number.MAX_SAFE_INTEGER) -
            (sortedMenus.get(b) ?? Number.MAX_SAFE_INTEGER)
        ),
    }))
    .filter((g) => g.items.length > 0)
  if (
    requestedTab &&
    (isCanvasTab(requestedTab) || requestedTab === 'permissions') &&
    !visible.some((g) => g.items.includes(requestedTab))
  ) {
    return (
      <WorkspaceLayout
        sidebar={
          <OperationSidebar groups={visible} active={visible[0]} role={role} />
        }
      >
        <div className='space-y-3 p-6'>
          <p role='status'>
            {permissions.isLoading
              ? t('Loading...')
              : t('You no longer have permission to manage canvas settings.')}
          </p>
          {permissions.isError && (
            <Button onClick={() => void permissions.refetch()}>
              {t('Retry')}
            </Button>
          )}
        </div>
      </WorkspaceLayout>
    )
  }
  const active =
    visible.find((g) => requestedTab && g.items.includes(requestedTab)) ??
    visible[0]
  const tab =
    requestedTab && active.items.includes(requestedTab)
      ? requestedTab
      : 'overview'
  const canvas = isCanvasTab(tab)
  const waitingForMode =
    isPending &&
    requestedTab &&
    ['price', 'service', 'policy'].includes(requestedTab)
  return (
    <WorkspaceLayout
      sidebar={
        <OperationSidebar groups={visible} active={active} role={role} />
      }
    >
      <div
        className='operation-workspace bg-muted/45 @container h-full min-w-0 overflow-y-auto [--radius:0.625rem]'
        id='content'
        tabIndex={-1}
      >
        <div className='mx-auto w-full max-w-[1500px] px-4 pt-4 pb-8 @2xl:px-6 @2xl:pt-6 @6xl:px-8'>
          <header className='mb-5 flex flex-wrap items-center gap-x-4 gap-y-2'>
            <h1 className='min-w-0 flex-1 text-xl font-semibold tracking-tight wrap-anywhere @2xl:text-2xl'>
              {t(active.label)}
              {active.items.length === 1 &&
                canvas &&
                tabLabels[tab] !== t(active.label) && (
                  <span className='text-muted-foreground'>
                    {' '}
                    · {tabLabels[tab]}
                  </span>
                )}
            </h1>
            {!canvas && config.data && (
              <span className='text-muted-foreground flex items-center gap-2 text-xs @2xl:text-sm'>
                <span
                  aria-hidden
                  className={cn(
                    'size-2 rounded-full',
                    config.data.Settings.Data.Enabled
                      ? 'bg-success'
                      : 'bg-neutral'
                  )}
                />
                {t('Global switch')}{' '}
                {config.data.Settings.Data.Enabled ? t('On') : t('Off')}
              </span>
            )}
            <Button
              variant='outline'
              className='size-10 @lg:h-9 @lg:w-auto @lg:px-3'
              disabled={refreshing}
              aria-label={t('Refresh')}
              onClick={() => void refresh()}
            >
              <RefreshCw
                aria-hidden
                className={refreshing ? 'motion-safe:animate-spin' : ''}
              />
              <span className='hidden @lg:inline'>{t('Refresh')}</span>
            </Button>
            {active.items.length > 1 && (
              <nav
                aria-label={t(active.label)}
                className='flex w-full flex-wrap gap-x-3 border-b @xl:gap-x-6'
              >
                {active.items.map((k) => (
                  <Link
                    to='/operation'
                    search={{ tab: k }}
                    key={k}
                    activeOptions={{ exact: true }}
                    aria-current={tab === k ? 'page' : undefined}
                    className={cn(
                      'focus-visible:ring-ring -mb-px flex min-h-11 items-center border-b-2 py-2 text-sm wrap-anywhere outline-none focus-visible:ring-2',
                      tab === k
                        ? 'border-primary text-foreground font-semibold'
                        : 'text-muted-foreground hover:text-foreground border-transparent'
                    )}
                  >
                    {tabLabels[k] ?? t(`Ops ${k}`)}
                  </Link>
                ))}
              </nav>
            )}
          </header>
          <DirectoryOperator value={canReadUsers ? uid : 0}>
            {adjusting && tab === 'accounts' && role === ROLE.SUPER_ADMIN && (
              <PointAdjustment
                user={adjusting}
                reviewing={!!review}
                close={() => setAdjusting(undefined)}
                save={save}
              />
            )}
            {review && (
              <OperationReviewDialog
                review={review}
                busy={mutation.isPending}
                error={mutation.error?.message}
                onCancel={() => setReview(undefined)}
                onSubmit={(body) =>
                  mutation.mutate({ action: review.action, body })
                }
              />
            )}
            {tab === 'settings' && role === 100 && (
              <>
                <SiteName key={uid} {...p} />
                <Smtp key={uid} uid={uid} />
              </>
            )}
            {tab === 'channels' && role === 100 && (
              <Channels key={uid} uid={uid} />
            )}
            {canvas && access && (
              <CanvasSettings
                key={`${uid}:${tab}:${canOpen(access, tab, true)}`}
                role={role}
                permissions={access}
                uid={uid}
                tab={tab}
                initialUsername={selected}
                onAdjust={role === ROLE.SUPER_ADMIN ? setAdjusting : undefined}
                onDenied={() => {
                  void permissions.refetch()
                  open('overview')
                  toast.error(
                    t(
                      'You no longer have permission to manage canvas settings.'
                    )
                  )
                }}
              />
            )}
            {!canvas &&
              tab !== 'channels' &&
              (config.isLoading || waitingForMode) && (
                <p role='status'>{t('Loading...')}</p>
              )}
            {!canvas && tab !== 'channels' && config.error && (
              <p role='alert'>{config.error.message}</p>
            )}
            {!canvas &&
              tab !== 'channels' &&
              config.data &&
              !waitingForMode && (
                <>
                  {tab === 'epay' && role === 100 && <Epay uid={uid} />}
                  {billingTabs.includes(tab) && (
                    <Billing
                      uid={uid}
                      role={role}
                      tab={tab}
                      refresh={refresh}
                    />
                  )}
                  {growthTabs.includes(tab) && (
                    <Growth
                      uid={uid}
                      role={role}
                      tab={tab}
                      refresh={refresh}
                      edit={() => open('activities')}
                    />
                  )}
                  {['overview', 'statistics'].includes(tab) && (
                    <Summary
                      uid={uid}
                      stats={tab === 'statistics'}
                      role={role}
                    />
                  )}
                  {['activities', 'tasks'].includes(tab) && (
                    <Campaigns
                      {...p}
                      config={config.data}
                      task={tab === 'tasks'}
                      saved={saved}
                    />
                  )}
                  {tab === 'permissions' && (
                    <Records
                      {...p}
                      resource='users'
                      permissions
                      pick={
                        canReadAccounts
                          ? (username) =>
                              void navigate({
                                search: { tab: 'accounts' },
                                state: {
                                  operationAccount: { operator: uid, username },
                                },
                              })
                          : undefined
                      }
                    />
                  )}
                  {['settings', 'risk'].includes(tab) && (
                    <Settings
                      key={config.data.Revision}
                      {...p}
                      config={config.data}
                      risk={tab === 'risk'}
                    />
                  )}
                  {[
                    'audit',
                    'progress',
                    'rewards',
                    'risk',
                    'events',
                    'sweeps',
                  ].includes(tab) && (
                    <Records
                      {...p}
                      resource={tab}
                      initialStatus={initialStatus}
                      onStatusChange={
                        tab === 'rewards'
                          ? (status) =>
                              void navigate({
                                search: { tab, status: status || undefined },
                                replace: true,
                              })
                          : undefined
                      }
                    />
                  )}
                </>
              )}
          </DirectoryOperator>
        </div>
      </div>
    </WorkspaceLayout>
  )
}

// Campaigns shares one rule editor between campaigns and their associated tasks.
function Campaigns(
  p: Actions & { config: Config; task: boolean; saved: number }
) {
  const { t } = useTranslation()
  const list = useOperation<Campaign[]>('activities', p.uid)
  const [editing, set] = useState<{ a?: Campaign; stamp: number }>()
  const [detail, view] = useState<{ id: string; type: string }>()
  const [search, find] = useState('')
  const [status, filter] = useState('')
  const [page, turn] = useState(0)
  const rows = (list.data ?? []).filter(
    (a) =>
      (!status || (status === 'paused' ? a.Status : a.Runtime) === status) &&
      [a.Rule.Data.Name, a.Rule.Data.Task, a.Code]
        .join(' ')
        .toLowerCase()
        .includes(search.toLowerCase())
  )
  const current = Math.min(page, Math.max(0, Math.ceil(rows.length / 12) - 1))
  const visible = rows.slice(current * 12, current * 12 + 12)
  // 仅待审提案在列表里展示名单，其余活动等打开编辑器或详情后再解析。
  const proposals = useListUsernames(
    ...visible.flatMap((a) =>
      a.Proposal?.Data ? [a.Rule.Data.Users, a.Proposal.Data.Users] : []
    )
  )
  if (editing && editing.stamp === p.saved) {
    return (
      <Editor
        config={p.config}
        item={editing.a}
        propose={p.role === 5 && !!editing.a && editing.a.Status !== 'draft'}
        busy={p.busy}
        close={() => set(undefined)}
        save={p.save}
      />
    )
  }
  if (detail) {
    return (
      <div className='space-y-3'>
        <Button variant='outline' onClick={() => view(undefined)}>
          <ArrowLeft />
          {t('Back')}
        </Button>
        <Records {...p} resource={detail.type} activity={detail.id} />
      </div>
    )
  }
  return (
    <div className='space-y-4'>
      <div className='flex flex-wrap items-center gap-2'>
        <div className='relative w-full @lg:max-w-xs @lg:flex-1'>
          <Search
            aria-hidden
            className='text-muted-foreground pointer-events-none absolute start-3 top-1/2 size-4 -translate-y-1/2'
          />
          <Input
            type='search'
            aria-label={t('Search')}
            className='h-10 ps-9 @lg:h-9'
            value={search}
            placeholder={t('Search')}
            onChange={(e) => {
              find(e.target.value)
              turn(0)
            }}
          />
        </div>
        <select
          className={`${selectClass} h-10 max-w-40 @lg:h-9`}
          aria-label={t('Status')}
          value={status}
          onChange={(e) => {
            filter(e.target.value)
            turn(0)
          }}
        >
          {[
            '',
            'draft',
            'submitted',
            'running',
            'scheduled',
            'closed',
            'paused',
            'ended',
            'archived',
          ].map((x) => (
            <option key={x} value={x}>
              {t(`Ops ${x || 'all'}`)}
            </option>
          ))}
        </select>
        <Button
          className='ms-auto h-10 @lg:h-9'
          onClick={() => set({ stamp: p.saved })}
        >
          <Plus aria-hidden />
          {t(p.task ? 'New task' : 'New campaign')}
        </Button>
      </div>
      {list.error && <p role='alert'>{list.error.message}</p>}
      {list.isLoading && <p role='status'>{t('Loading...')}</p>}
      {!list.isLoading && !list.error && !rows.length && (
        <p className='rounded-xl border border-dashed p-12 text-center'>
          {t('No results')}
        </p>
      )}
      <UserLookupStatus lookup={proposals} />
      {visible.map((a) => {
        const r = a.Rule.Data
        const buttons: string[] = []
        // 审批沿用活动当前开关。待审期间的独立启停不属于提案差异。
        const proposal = a.Proposal?.Data && {
          ...a.Proposal.Data,
          Enabled: r.Enabled,
        }
        if (proposal && p.role >= 10) buttons.push('accept', 'decline')
        if (a.Status === 'draft') buttons.push('submit')
        if (a.Status === 'published') buttons.push('pause')
        if (a.Status === 'paused') buttons.push('resume')
        if (['paused', 'published'].includes(a.Status)) {
          buttons.push(r.Enabled ? 'disable' : 'enable')
        }
        if (p.role >= 10) {
          if (['draft', 'submitted'].includes(a.Status)) buttons.push('publish')
          if (a.Status === 'submitted') buttons.push('reject')
          if (['paused', 'published'].includes(a.Status)) {
            buttons.push('end')
          }
          if (['draft', 'ended'].includes(a.Status)) buttons.push('archive')
        }
        return (
          <article
            className='bg-card space-y-3 rounded-xl border p-4 wrap-anywhere @lg:p-5'
            key={a.ID}
          >
            <div className='flex flex-wrap items-center gap-3'>
              <h2 className='font-semibold'>
                {String((p.task && r.Task) || r.Name)}
              </h2>
              <span
                className={cn(
                  'rounded-md px-2 py-1 text-xs font-medium',
                  a.Runtime === 'running'
                    ? 'bg-success/10 text-success'
                    : 'bg-muted text-muted-foreground'
                )}
              >
                {t(`Ops ${a.Runtime}`)}
              </span>
              <span className='text-muted-foreground text-xs'>
                {a.Code} · {t(`Ops ${r.Category}`)} / {t(`Ops ${r.Kind}`)} ·{' '}
                {r.Visible ? t('Visible') : t('Hidden')} · v{a.Revision}
              </span>
              <strong className='ms-auto text-sm tabular-nums'>
                {Number(r.Amount).toLocaleString()} {t('Points')} ·{' '}
                {t(`Ops ${r.Expiry}`)} {r.Expiry === 'days' && String(r.Days)}
              </strong>
            </div>
            <div className='grid grid-cols-2 gap-3 border-t pt-3 text-sm @xl:grid-cols-5'>
              {['People', 'Paid', 'Reserved', 'Remaining'].map((k) => (
                <span key={k}>
                  <span className='text-muted-foreground block text-xs'>
                    {t(`Ops ${k}`)}
                  </span>
                  <b className='font-medium tabular-nums'>
                    {Number(a[k as keyof Campaign]).toLocaleString()}
                  </b>
                </span>
              ))}
              <span>
                <span className='text-muted-foreground block text-xs'>
                  {t('Ops Target')}
                </span>{' '}
                {Number(r.Target).toLocaleString()} · {t(`Ops ${r.Period}`)}
              </span>
            </div>
            <p className='text-muted-foreground text-xs'>
              {[r.Start, r.End]
                .map((v) =>
                  v ? new Date(Number(v) * 1000).toLocaleString() : '—'
                )
                .join(' → ')}{' '}
              · {t('Updated')} {new Date(a.UpdateTime).toLocaleString()}
            </p>
            <div className='flex flex-wrap gap-2'>
              {proposal && (
                <div className='bg-muted w-full rounded-lg p-3 text-sm'>
                  <strong>{t('Pending changes')}</strong>
                  <OperationRows
                    rows={changeRows(r, proposal, proposals.names)}
                  />
                </div>
              )}
              {!proposal &&
                ['draft', 'published', 'paused'].includes(a.Status) && (
                  <Button
                    size='sm'
                    variant='outline'
                    onClick={() => set({ a, stamp: p.saved })}
                  >
                    {t('Edit')}
                  </Button>
                )}
              <Button
                size='sm'
                variant='outline'
                disabled={p.busy}
                onClick={() =>
                  p.save(
                    'copy',
                    { ID: a.ID, Revision: a.Revision },
                    { code: a.Code, previous: r }
                  )
                }
              >
                {t('Copy')}
              </Button>
              {buttons.map((b) => (
                <Button
                  size='sm'
                  key={b}
                  disabled={p.busy}
                  variant={b === 'publish' ? 'default' : 'outline'}
                  onClick={() =>
                    p.save(
                      b,
                      { ID: a.ID, Revision: a.Revision, Rule: r },
                      { code: a.Code, proposal }
                    )
                  }
                >
                  {t(`Ops ${b}`)}
                </Button>
              ))}
              <div className='flex flex-wrap gap-1 @3xl:ms-auto'>
                {['versions', 'progress', 'rewards'].map((k) => (
                  <Button
                    key={k}
                    size='sm'
                    variant='ghost'
                    onClick={() => view({ id: a.ID, type: k })}
                  >
                    {t(`Ops ${k}`)}
                  </Button>
                ))}
              </div>
            </div>
            <CampaignDetails rule={r} />
          </article>
        )
      })}
      {rows.length > 12 && (
        <div className='text-muted-foreground flex items-center justify-end gap-3 text-sm tabular-nums'>
          <Button
            variant='outline'
            size='icon'
            aria-label={t('Previous page')}
            disabled={!current}
            onClick={() => turn(current - 1)}
          >
            <ChevronLeft aria-hidden />
          </Button>
          {current + 1} / {Math.ceil(rows.length / 12)}
          <Button
            variant='outline'
            size='icon'
            aria-label={t('Next page')}
            disabled={rows.length <= (current + 1) * 12}
            onClick={() => turn(current + 1)}
          >
            <ChevronRight aria-hidden />
          </Button>
        </div>
      )}
    </div>
  )
}

// 系统设置只改变活动分类的准入条件，画布首登礼由独立的赠送配置管理。
function Settings(p: Actions & { risk: boolean; config: Config }) {
  const { t } = useTranslation()
  const [v, set] = useState(p.config.Settings.Data)
  const active = (v.Categories ?? []) as string[]
  const lookup = useListUsernames(p.risk && v.Blacklist)
  const sections = p.risk
    ? [{ title: t('Ops risk'), keys: ['UserRate', 'IPRate', 'Blacklist'] }]
    : [
        {
          title: t('Basic information'),
          keys: ['Enabled', 'DefaultVisible', 'Zone'],
        },
        {
          title: t('Budget limits'),
          keys: ['Budget', 'DailyBudget', 'UserDaily', 'UserTotal'],
        },
        {
          title: t('Processing rules'),
          keys: ['SweepSeconds', 'BatchSize', 'RetrySeconds', 'Attempts'],
        },
      ]
  return (
    <form
      className='bg-card mb-5 divide-y rounded-xl border px-4 @lg:px-6'
      onSubmit={(e) => {
        e.preventDefault()
        p.save(
          p.risk ? 'risk' : 'settings',
          {
            Revision: p.config.Revision,
            Settings: v,
          },
          { previous: p.config.Settings.Data }
        )
      }}
    >
      <div className='text-muted-foreground flex items-start justify-between gap-3 py-4 text-sm'>
        <p>
          {t(
            'Changes take effect on save. Existing entitlements are preserved.'
          )}
        </p>
        <span className='font-mono text-xs'>v{p.config.Revision}</span>
      </div>
      {sections.map(({ title, keys }) => (
        <section key={title} className='py-5'>
          <h2 className='mb-3 text-sm font-semibold'>{title}</h2>
          <div
            className={cn(
              'grid items-center gap-4 @lg:grid-cols-2',
              keys.length === 3 ? '@3xl:grid-cols-3' : '@4xl:grid-cols-4'
            )}
          >
            {keys.map((k) => (
              <Field
                key={k}
                name={k}
                values={v}
                lookup={lookup}
                onChange={set}
              />
            ))}
          </div>
        </section>
      ))}
      {!p.risk && (
        <fieldset className='min-w-0 pb-5'>
          <legend className='mb-3 pt-5 text-sm font-semibold'>
            {t('Enabled categories')}
          </legend>
          <div className='grid grid-cols-2 gap-3 @2xl:grid-cols-4'>
            {categories.map((k) => (
              <label
                key={k}
                className='flex min-h-9 items-center gap-2 text-sm wrap-anywhere'
              >
                <input
                  className='accent-primary size-4 shrink-0'
                  type='checkbox'
                  aria-describedby={
                    k === 'login' ? 'login-campaign-hint' : undefined
                  }
                  checked={active.includes(k)}
                  onChange={(e) =>
                    set({
                      ...v,
                      Categories: e.target.checked
                        ? [...active, k]
                        : active.filter((x) => x !== k),
                    })
                  }
                />
                {t(`Ops ${k}`)}
              </label>
            ))}
          </div>
          <p
            id='login-campaign-hint'
            className='text-muted-foreground mt-2 text-sm leading-relaxed'
          >
            {t(
              'Daily login enables the campaign category only. Eligible campaigns can reward users separately from the canvas sign-in gift.'
            )}
          </p>
        </fieldset>
      )}
      <div className='flex justify-end py-4'>
        <Button
          disabled={p.busy || !changedKeys(p.config.Settings.Data, v).length}
          type='submit'
        >
          {t('Save changes')}
        </Button>
      </div>
    </form>
  )
}

// 折叠状态下不请求指定用户名单，展开后按当前规则解析，避免预取整页历史受众。
function CampaignDetails({ rule }: { rule: Campaign['Rule']['Data'] }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const lookup = useListUsernames(open && rule.Users)
  return (
    <details onToggle={(event) => setOpen(event.currentTarget.open)}>
      <summary className='cursor-pointer text-sm'>{t('Details')}</summary>
      <UserLookupStatus lookup={lookup} />
      <dl className='mt-3 grid gap-2 @lg:grid-cols-3'>
        {Object.entries(rule).map(([k, v]) => (
          <div key={k} className='text-sm break-words'>
            <dt className='text-muted-foreground'>
              {fieldLabel(k, rule.Kind)}
            </dt>
            <dd className='wrap-anywhere'>
              {fieldValue(k, v, rule.Kind, lookup.names)}
            </dd>
          </div>
        ))}
      </dl>
    </details>
  )
}
