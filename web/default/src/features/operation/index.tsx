import { useMutation, useQueryClient } from '@tanstack/react-query'
import {
  Activity,
  ArrowLeft,
  RefreshCw,
  ChartNoAxesCombined,
  Gem,
  Wallet,
  Gift,
  ReceiptText,
  ShieldCheck,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useDirectorSettings } from '@/features/director/hooks/use-director-settings'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

import { Billing } from './Billing'
import { CanvasSettings } from './canvas'
import { canvasTabs, isCanvasTab } from './canvas/schema'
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
import { OperationRows } from './OperationDialog'
import { OperationReviewDialog } from './OperationReviewDialog'
import { type Actions, Points, Records } from './Records'

const billingTabs = ['orders', 'price', 'service', 'policy']
const growthTabs = ['invites', 'vouchers', 'redeemed', 'growth']
const groups = [
  [ChartNoAxesCombined, 'Points overview', ['overview', 'statistics']],
  [Gem, 'Canvas membership and points', canvasTabs],
  [Wallet, 'Point accounts', ['users', 'points', 'sweeps']],
  [
    Gift,
    'Reward campaigns',
    ['activities', 'tasks', 'rewards', 'progress', ...growthTabs],
  ],
  [ReceiptText, 'Model billing', billingTabs],
  [
    ShieldCheck,
    'Controls and audit',
    ['settings', 'channels', 'epay', 'permissions', 'audit', 'risk', 'events'],
  ],
] as const

// 渠道接管后，模型计费组只保留历史订单，其他业务仍沿用原角色权限。
export function Operations({ role }: { role: number }) {
  const { t } = useTranslation()
  const { legacyModels } = useDirectorSettings()
  const uid = useAuthStore((s) => s.auth.user?.id) ?? 0
  const [tab, open] = useState('overview')
  const [denied, setDenied] = useState(false)
  const canConfigureCanvas = !denied && (role === 10 || role === 100)
  const canvas = isCanvasTab(tab)
  const [saved, markSaved] = useState(0)
  const [selected, pick] = useState('')
  const client = useQueryClient()
  const refresh = () => client.invalidateQueries({ queryKey: ['operation'] })
  const config = useOperation<Config>('settings', uid)
  const [review, setReview] = useState<OperationReview>()
  const mutation = useMutation({
    mutationFn: ({ action, body }: { action: string; body: Row }) =>
      write(action, body, true),
    // 失败信息固定显示在确认按钮上方，避免全局错误提示重复遮挡表单。
    onError: () => undefined,
    onSuccess: async () => {
      await refresh()
      setReview(undefined)
      markSaved((v) => v + 1)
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
    channels: t('Channel settings'),
    epay: t('Epay gateway'),
  }
  const visible = groups
    .map(([Icon, label, tabs]) => ({
      Icon,
      label,
      items: tabs.filter((k) => {
        if (isCanvasTab(k)) return canConfigureCanvas
        if (!legacyModels && ['price', 'service', 'policy'].includes(k)) {
          return false
        }
        if (
          [
            'settings',
            'channels',
            'epay',
            'permissions',
            'audit',
            'policy',
          ].includes(k)
        ) {
          return role === 100
        }
        if (['events', 'risk', 'sweeps'].includes(k)) return role >= 10
        return true
      }),
    }))
    .filter((g) => g.items.length > 0)
  const active = visible.find((g) => g.items.some((k) => k === tab))
  return (
    <main className='bg-muted/20 h-full min-w-0 overflow-auto'>
      <div className='mx-auto max-w-[1500px] space-y-5 p-4 md:p-7'>
        <header className='flex flex-wrap items-center gap-3'>
          <Activity className='text-primary size-6' />
          <h1 className='text-xl font-bold'>{t('Operations')}</h1>
          <span className='bg-card rounded-full border px-3 py-1 text-xs'>
            {t(`Ops role${role}`)}
          </span>
          {!canvas && config.data && (
            <span className='text-muted-foreground text-sm'>
              {t('Global switch')} ·{' '}
              {config.data.Settings.Data.Enabled ? t('On') : t('Off')}
            </span>
          )}
          <Button
            className='ml-auto'
            variant='outline'
            onClick={() => void refresh()}
          >
            <RefreshCw />
            {t('Refresh')}
          </Button>
        </header>

        <nav aria-label={t('Operations')} className='space-y-3'>
          <div className='grid grid-cols-3 gap-1 border-b pb-2 sm:flex sm:flex-wrap sm:gap-2 sm:pb-0'>
            {visible.map(({ Icon, label, items }) => (
              <button
                key={label}
                type='button'
                aria-pressed={active?.label === label}
                className={cn(
                  'focus-visible:ring-ring flex min-h-11 min-w-0 cursor-pointer flex-col items-center justify-center gap-1 rounded-lg px-1 py-2 text-xs font-medium wrap-anywhere outline-none focus-visible:ring-2 sm:-mb-px sm:flex-row sm:gap-2 sm:rounded-none sm:px-3 sm:text-sm',
                  active?.label === label
                    ? 'bg-primary text-primary-foreground sm:text-foreground sm:bg-transparent sm:shadow-[inset_0_-2px_currentColor]'
                    : 'text-muted-foreground hover:text-foreground hover:bg-muted'
                )}
                onClick={() => open(items[0])}
              >
                <Icon aria-hidden className='size-4 shrink-0' />
                {t(label)}
              </button>
            ))}
          </div>
          <div className='flex flex-wrap gap-1.5'>
            {active?.items.map((k) => (
              <Button
                size='sm'
                variant={tab === k ? 'default' : 'ghost'}
                key={k}
                className='h-auto min-h-8 max-w-full px-3 whitespace-normal'
                aria-pressed={tab === k}
                onClick={() => open(k)}
              >
                {tabLabels[k] ?? t(`Ops ${k}`)}
              </Button>
            ))}
          </div>
        </nav>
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
        {tab === 'channels' && role === 100 && <Channels key={uid} uid={uid} />}
        {canvas && canConfigureCanvas && (
          <CanvasSettings
            key={`${uid}:${tab}`}
            uid={uid}
            tab={tab}
            onDenied={() => {
              setDenied(true)
              open('overview')
              toast.error(
                t('You no longer have permission to manage canvas settings.')
              )
            }}
          />
        )}
        {!canvas && tab !== 'channels' && config.isLoading && t('Loading...')}
        {!canvas && tab !== 'channels' && config.error && (
          <p role='alert'>{config.error.message}</p>
        )}
        {!canvas && tab !== 'channels' && config.data && active && (
          <div key={tab}>
            {tab === 'epay' && role === 100 && <Epay uid={uid} />}
            {billingTabs.includes(tab) && (
              <Billing uid={uid} role={role} tab={tab} refresh={refresh} />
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
              <Summary uid={uid} stats={tab === 'statistics'} />
            )}
            {['activities', 'tasks'].includes(tab) && (
              <Campaigns
                {...p}
                config={config.data}
                task={tab === 'tasks'}
                saved={saved}
              />
            )}
            {tab === 'points' && (
              <Points {...p} saved={saved} user={selected} />
            )}
            {['users', 'permissions'].includes(tab) && (
              <Records
                {...p}
                resource='users'
                permissions={tab === 'permissions'}
                pick={(id) => {
                  pick(id)
                  open('points')
                }}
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
            ].includes(tab) && <Records {...p} resource={tab} />}
          </div>
        )}
      </div>
    </main>
  )
}

// Summary displays live metrics and campaign commitments, never model costs.
function Summary({ uid, stats }: { uid: number; stats: boolean }) {
  const { t } = useTranslation()
  const q = useOperation<Record<string, number>>('overview', uid)
  const rows = useOperation<Campaign[]>('activities', uid)
  if (q.error || rows.error) {
    return <p role='alert'>{q.error?.message ?? rows.error?.message}</p>
  }
  if (!q.data || !rows.data) return <p>{t('Loading...')}</p>
  return (
    <div className='space-y-5'>
      {!stats && (
        <div className='grid grid-cols-2 gap-3 md:grid-cols-4 xl:grid-cols-5'>
          {Object.entries(q.data).map(([k, v]) => (
            <div key={k} className='bg-card rounded-xl border p-4'>
              <p className='text-muted-foreground text-xs'>
                {t(`Metric ${k}`)}
              </p>
              <strong className='mt-2 block text-2xl tabular-nums'>
                {v.toLocaleString()}
              </strong>
            </div>
          ))}
        </div>
      )}
      <section className='bg-card space-y-4 rounded-xl border p-5'>
        <h2 className='font-semibold'>{t('Budget usage')}</h2>
        {!rows.data.length && (
          <p className='text-muted-foreground'>{t('No results')}</p>
        )}
        {rows.data.map((a) => (
          <div key={a.ID} className='grid gap-2 text-sm md:grid-cols-3'>
            <span>
              {String(a.Rule.Data.Name)} · {t('Metric Participants')} {a.People}
            </span>
            <progress
              className='accent-primary w-full'
              value={a.Reserved + a.Paid}
              max={Number(a.Rule.Data.Budget)}
            />
            <span>
              {t('Metric Paid')} {a.Paid} · {t('Metric Reserved')} {a.Reserved}{' '}
              · {t('Ops Remaining')} {a.Remaining} · {t('Ops Released')}{' '}
              {a.Released}
            </span>
          </div>
        ))}
      </section>
    </div>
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
      (!status || a.Runtime === status) &&
      [a.Rule.Data.Name, a.Rule.Data.Task, a.Code]
        .join(' ')
        .toLowerCase()
        .includes(search.toLowerCase())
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
      <div className='flex flex-wrap gap-2'>
        <Input
          className='max-w-xs'
          value={search}
          placeholder={t('Search')}
          onChange={(e) => {
            find(e.target.value)
            turn(0)
          }}
        />
        <select
          className={`${selectClass} max-w-40`}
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
        <Button className='ml-auto' onClick={() => set({ stamp: p.saved })}>
          {t(p.task ? 'New task' : 'New campaign')}
        </Button>
      </div>
      {list.error && <p role='alert'>{list.error.message}</p>}
      {list.isLoading && t('Loading...')}
      {!list.isLoading && !rows.length && (
        <p className='rounded-xl border border-dashed p-12 text-center'>
          {t('No results')}
        </p>
      )}
      {rows.slice(page * 12, page * 12 + 12).map((a) => {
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
            className='bg-card space-y-3 rounded-xl border p-5'
            key={a.ID}
          >
            <div className='flex flex-wrap items-center gap-3'>
              <h3 className='font-semibold'>
                {String((p.task && r.Task) || r.Name)}
              </h3>
              <span className='bg-muted rounded-full px-3 py-1 text-xs'>
                {t(`Ops ${a.Runtime}`)}
              </span>
              <span className='text-muted-foreground text-xs'>
                {a.Code} · {t(`Ops ${r.Category}`)} / {t(`Ops ${r.Kind}`)} ·{' '}
                {r.Visible ? t('Visible') : t('Hidden')} · v{a.Revision}
              </span>
              <strong className='ml-auto'>
                {String(r.Amount)} {t('Points')} · {t(`Ops ${r.Expiry}`)}{' '}
                {r.Expiry === 'days' && String(r.Days)}
              </strong>
            </div>
            <div className='flex flex-wrap gap-4 text-sm'>
              {['People', 'Paid', 'Reserved', 'Remaining'].map((k) => (
                <span key={k}>
                  {t(`Ops ${k}`)} <b>{String(a[k as keyof Campaign])}</b>
                </span>
              ))}
              <span>
                {t('Ops Target')} {String(r.Target)} · {t(`Ops ${r.Period}`)}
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
                  <OperationRows rows={changeRows(r, proposal)} />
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
            <details>
              <summary className='cursor-pointer text-sm'>
                {t('Details')}
              </summary>
              <dl className='mt-3 grid gap-2 sm:grid-cols-3'>
                {Object.entries(r).map(([k, v]) => (
                  <div key={k} className='text-sm break-words'>
                    <dt className='text-muted-foreground'>
                      {fieldLabel(k, r.Kind)}
                    </dt>
                    <dd className='wrap-anywhere'>
                      {fieldValue(k, v, r.Kind)}
                    </dd>
                  </div>
                ))}
              </dl>
            </details>
          </article>
        )
      })}
      <div className='flex justify-end gap-3'>
        <Button
          variant='outline'
          disabled={!page}
          onClick={() => turn(page - 1)}
        >
          {t('Previous')}
        </Button>
        {page + 1}
        <Button
          variant='outline'
          disabled={rows.length <= (page + 1) * 12}
          onClick={() => turn(page + 1)}
        >
          {t('Next')}
        </Button>
      </div>
    </div>
  )
}

// Settings changes are versioned and do not overwrite child campaign switches.
function Settings(p: Actions & { risk: boolean; config: Config }) {
  const { t } = useTranslation()
  const [v, set] = useState(p.config.Settings.Data)
  const active = (v.Categories ?? []) as string[]
  const keys = p.risk
    ? ['UserRate', 'IPRate', 'Blacklist']
    : [
        'Enabled',
        'DefaultVisible',
        'Zone',
        'Budget',
        'DailyBudget',
        'UserDaily',
        'UserTotal',
        'SweepSeconds',
        'BatchSize',
        'RetrySeconds',
        'Attempts',
      ]
  return (
    <form
      className='bg-card mb-5 space-y-5 rounded-xl border p-6'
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
      <h2 className='font-semibold'>
        {t(p.risk ? 'Ops risk' : 'Ops settings')} · v{p.config.Revision}
      </h2>
      <p className='text-muted-foreground text-sm'>
        {t('Changes take effect on save. Existing entitlements are preserved.')}
      </p>
      <div className='grid gap-4 sm:grid-cols-2 lg:grid-cols-3'>
        {keys.map((k) => (
          <Field key={k} name={k} values={v} onChange={set} />
        ))}
      </div>
      {!p.risk && (
        <fieldset>
          <legend className='mb-3 font-semibold'>
            {t('Enabled categories')}
          </legend>
          <div className='grid grid-cols-2 gap-3 md:grid-cols-4'>
            {categories.map((k) => (
              <label key={k} className='flex items-center gap-2 text-sm'>
                <input
                  type='checkbox'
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
        </fieldset>
      )}
      <Button
        disabled={p.busy || !changedKeys(p.config.Settings.Data, v).length}
        type='submit'
      >
        {t('Save changes')}
      </Button>
    </form>
  )
}
