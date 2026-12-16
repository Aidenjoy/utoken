import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Activity, ArrowLeft, RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { CommunityAdmin } from '@/features/community'
import { ContestAdmin } from '@/features/contest'
import { MarketAdmin } from '@/features/market'
import { NotificationAdmin } from '@/features/notifications'
import { ReachAdmin } from '@/features/reach/ReachAdmin'
import { useAuthStore } from '@/stores/auth-store'

import { Accounts } from './Accounts'
import { Billing } from './Billing'
import { Commerce } from './Commerce'
import { Editor, Field, selectClass } from './Editor'
import { Growth } from './Growth'
import { Insights } from './Insights'
import {
  type Campaign,
  type Config,
  type Row,
  useOperation,
  write,
} from './lib/api'
import { categories } from './lib/schema'
import { ReachAnalytics } from './ReachAnalytics'
import { type Actions, Points, Records } from './Records'
import { Segments } from './Segments'

const growthTabs = ['growth', 'invites', 'vouchers', 'redeemed', 'deliveries']

const commerceTabs = [
  'products',
  'plans',
  'payments',
  'members',
  'finance',
  'channels',
]
const contentTabs = ['content', 'banner', 'popup', 'notice', 'campaign']
const messageTabs = ['messages', 'templates', 'notification_deliveries']
const communityTabs = [
  'works',
  'creators',
  'moderation',
  'reports',
  'boards',
  'community_stats',
]
const tabs = [
  ...communityTabs,
  'market',
  'contests',
  'creator_rewards',
  ...contentTabs,
  'segments',
  ...messageTabs,
  'analytics',
  'accounts',
  ...commerceTabs,
  ...growthTabs,
  'overview',
  'insights',
  'service',
  'price',
  'orders',
  'policy',
  'costs',
  'activities',
  'canvas_activities',
  'promotion',
  'tasks',
  'points',
  'users',
  'rewards',
  'progress',
  'statistics',
  'settings',
  'permissions',
  'audit',
  'risk',
  'events',
  'sweeps',
]

// Operations renders a role-scoped console using the existing authenticated workspace.
export function Operations({ role }: { role: number }) {
  const { t } = useTranslation()
  const uid = useAuthStore((s) => s.auth.user?.id) ?? 0
  const [tab, open] = useState('overview')
  let scope: 'canvas' | 'client' | 'creator' | undefined
  if (tab === 'creator_rewards') scope = 'creator'
  if (tab === 'promotion') scope = 'client'
  if (tab === 'canvas_activities') scope = 'canvas'
  const [saved, markSaved] = useState(0)
  const [selected, pick] = useState('')
  const client = useQueryClient()
  const refresh = () => client.invalidateQueries({ queryKey: ['operation'] })
  const config = useOperation<Config>('settings', uid)
  const mutation = useMutation({
    mutationFn: ({ action, body }: { action: string; body: Row }) =>
      write(action, body),
    onSuccess: async () => {
      await refresh()
      markSaved((v) => v + 1)
      toast.success(t('Saved'))
    },
    onError: (err) => toast.error(err.message),
  })
  const save = (action: string, body: Row) => {
    const reason = body.Reason || body.reason || window.prompt(t('Reason'))
    if (!String(reason ?? '').trim() || mutation.isPending) return
    if (
      !window.confirm(
        `${t('Confirm this operation?')}\n${t(`Ops ${action}`, {
          defaultValue: action,
        })} · ${reason}\n${JSON.stringify(body).slice(0, 600)}`
      )
    ) {
      return
    }
    mutation.mutate({ action, body: { ...body, Reason: reason } })
  }
  const p = { role, uid, busy: mutation.isPending, save }
  const allowed = tabs.filter((k) => {
    if (
      ['settings', 'permissions', 'audit', 'policy', 'channels'].includes(k)
    ) {
      return role === 100
    }
    if (['events', 'risk', 'sweeps', 'accounts', 'finance'].includes(k)) {
      return role >= 10
    }
    return true
  })
  return (
    <main className='bg-muted/20 h-full min-w-0 overflow-auto'>
      <div className='mx-auto max-w-[1500px] space-y-5 p-4 md:p-7'>
        <header className='flex flex-wrap items-center gap-3'>
          <Activity className='text-primary size-6' />
          <h1 className='text-xl font-bold'>{t('Operations')}</h1>
          <span className='bg-card rounded-full border px-3 py-1 text-xs'>
            {t(`Ops role${role}`)}
          </span>
          {config.data && (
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
        <nav className='bg-card flex flex-wrap gap-1 rounded-xl border p-2'>
          {allowed.map((k) => (
            <Button
              size='sm'
              variant={tab === k ? 'default' : 'ghost'}
              key={k}
              onClick={() => open(k)}
            >
              {t(`Ops ${k}`)}
            </Button>
          ))}
        </nav>
        {config.isLoading && t('Loading...')}
        {config.error && <p role='alert'>{config.error.message}</p>}
        {config.data && allowed.includes(tab) && (
          <div key={tab}>
            {communityTabs.includes(tab) && (
              <CommunityAdmin uid={uid} role={role} tab={tab} />
            )}
            {tab === 'market' && <MarketAdmin uid={uid} role={role} />}
            {tab === 'contests' && <ContestAdmin uid={uid} role={role} />}
            {contentTabs.includes(tab) && (
              <ReachAdmin uid={uid} role={role} tab={tab} />
            )}
            {messageTabs.includes(tab) && (
              <NotificationAdmin
                uid={uid}
                role={role}
                tab={tab === 'notification_deliveries' ? 'deliveries' : tab}
              />
            )}
            {tab === 'segments' && <Segments uid={uid} role={role} />}
            {tab === 'analytics' && <ReachAnalytics uid={uid} />}
            {tab === 'insights' && <Insights role={role} uid={uid} />}

            {tab === 'accounts' && <Accounts uid={uid} role={role} />}
            {commerceTabs.includes(tab) && (
              <Commerce uid={uid} role={role} tab={tab} />
            )}
            {growthTabs.includes(tab) && (
              <Growth
                tab={tab}
                uid={uid}
                role={role}
                refresh={refresh}
                edit={() => open('activities')}
              />
            )}
            {['overview', 'statistics'].includes(tab) && (
              <Summary uid={uid} stats={tab === 'statistics'} />
            )}
            {[
              'activities',
              'tasks',
              'canvas_activities',
              'promotion',
              'creator_rewards',
            ].includes(tab) && (
              <Campaigns
                {...p}
                config={config.data}
                task={tab === 'tasks'}
                scope={scope}
                saved={saved}
              />
            )}
            {['service', 'price', 'orders', 'policy', 'costs'].includes(
              tab
            ) && <Billing tab={tab} uid={uid} role={role} refresh={refresh} />}
            {tab === 'points' && <Points {...p} user={selected} />}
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
  p: Actions & {
    config: Config
    task: boolean
    saved: number
    scope?: 'canvas' | 'client' | 'creator'
  }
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
      (!p.scope || a.Rule.Data.Category === p.scope) &&
      (!status || a.Runtime === status) &&
      [a.Rule.Data.Name, a.Rule.Data.Task, a.Code]
        .join(' ')
        .toLowerCase()
        .includes(search.toLowerCase())
  )
  if (editing && editing.stamp === p.saved) {
    return (
      <Editor
        uid={p.uid}
        scope={p.scope}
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
      {p.scope === 'client' && (
        <p>{t('Client identity is unverified. Publishing is disabled.')}</p>
      )}
      {p.scope === 'creator' && (
        <p className='text-muted-foreground text-sm'>
          {t(
            'Use stackable cumulative rules for milestones. For creator growth, the model filter matches an awarded honor. Contest prizes require automatic delivery to all eligible entrants.'
          )}
        </p>
      )}
      {p.scope === 'canvas' && (
        <p className='text-muted-foreground text-sm'>
          {t(
            'Only verified canvas results count. A workflow requires every node to succeed.'
          )}
        </p>
      )}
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
        const proposal = a.Proposal?.Data
        if (proposal && p.role >= 10) buttons.push('accept', 'decline')
        if (a.Status === 'draft' && r.Category !== 'client') {
          buttons.push('submit')
        }
        if (p.role >= 10) {
          if (
            r.Category !== 'client' &&
            ['draft', 'submitted'].includes(a.Status)
          ) {
            buttons.push('publish')
          }
          if (a.Status === 'submitted') buttons.push('reject')
          if (a.Status === 'published') buttons.push('pause')
          if (a.Status === 'paused') buttons.push('resume')
          if (['paused', 'published'].includes(a.Status)) {
            buttons.push(r.Enabled ? 'disable' : 'enable', 'end')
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
            {(r.Category === 'canvas' ||
              [
                'image',
                'video',
                'creation',
                'model',
                'first_image',
                'first_video',
              ].includes(String(r.Kind))) && (
              <p className='text-sm text-amber-700 dark:text-amber-300'>
                {t(
                  'Check reward caps against the lowest points price before publishing.'
                )}
              </p>
            )}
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
                  {Object.keys(proposal)
                    .filter(
                      (k) =>
                        JSON.stringify(proposal[k]) !== JSON.stringify(r[k])
                    )
                    .map((k) => (
                      <p className='break-all' key={k}>
                        {t(`Ops ${k}`)} · {String(r[k])} → {String(proposal[k])}
                      </p>
                    ))}
                </div>
              )}
              {!proposal &&
                ['draft', 'published', 'paused'].includes(a.Status) && (
                  <Button
                    size='sm'
                    variant='outline'
                    onClick={() => set({ a, stamp: p.saved })}
                  >
                    {p.role === 5 && a.Status !== 'draft'
                      ? t('Ops propose')
                      : t('Edit')}
                  </Button>
                )}
              <Button
                size='sm'
                variant='outline'
                onClick={() => {
                  const Code = window.prompt(t('Ops Code'))
                  if (Code) {
                    p.save('copy', { ID: a.ID, Revision: a.Revision, Code })
                  }
                }}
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
                    p.save(b, { ID: a.ID, Revision: a.Revision, Rule: r })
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
                    <dt className='text-muted-foreground'>{t(`Ops ${k}`)}</dt>
                    <dd>{String(v ?? '—')}</dd>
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
        p.save(p.risk ? 'risk' : 'settings', {
          Revision: p.config.Revision,
          Settings: v,
        })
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
                  disabled={k === 'client'}
                  checked={k !== 'client' && active.includes(k)}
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
      <Button disabled={p.busy} type='submit'>
        {t('Save changes')}
      </Button>
    </form>
  )
}
