import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  type List,
  money,
  type Product,
  type Settings,
  useShop,
  useShopAction,
} from '@/features/shop/api'
import { History } from '@/features/shop/History'
import { Offer, Pager } from '@/features/shop/Offer'

import { type Draft, ProductEditor } from './ProductEditor'

type Props = { uid: number; role: number; tab: string }

// Each tab loads only the resources visible to this operator.
export function Commerce(props: Props) {
  const { uid, tab, role } = props
  if (tab === 'channels') return <Channels uid={uid} role={role} />
  if (tab === 'finance') return <Finance uid={uid} />
  if (tab === 'members' || tab === 'payments') {
    return (
      <History key={tab} admin={uid} role={role} member={tab === 'members'} />
    )
  }
  return <Products key={tab} {...props} />
}

// Operators can edit drafts. Listing an offer or changing a published version requires admin access.
function Products({ uid, role, tab }: Props) {
  const { t } = useTranslation()
  const member = tab === 'plans'
  const [page, go] = useState(1)
  const [draft, edit] = useState<Draft>()
  const [detail, show] = useState<{ id: string; view: 'sales' | 'versions' }>()
  const { run, busy } = useShopAction(uid)
  const q = useShop<List<Product>>(
    `products?kind=${member ? 'member' : 'recharge'}&page=${page}`,
    uid
  )
  if (draft) {
    return (
      <ProductEditor
        uid={uid}
        member={member}
        draft={draft}
        close={() => edit(undefined)}
      />
    )
  }
  if (q.error) return <p role='alert'>{t('Records unavailable')}</p>
  if (!q.data) return <p>{t('Loading...')}</p>
  return (
    <section className='space-y-3'>
      <Button onClick={() => edit({})}>{t('New product')}</Button>
      {q.data.Rows.map((product) => {
        const { ID, Revision, Code, Rule, Status } = product
        const listed = Status === 'on'
        const toggle = listed ? t('Unlist') : t('List product')
        const name = [
          Code,
          Rule.Data.Name,
          money(Rule.Data.Price),
          `v${Revision}`,
        ].join(' · ')
        const selected = detail?.id === ID
        return (
          <article
            key={ID}
            className='bg-card space-y-3 rounded-xl border p-5 text-sm'
          >
            <p className='text-muted-foreground break-all'>
              #{ID} · {Code} · v{Revision} · <ProductState status={Status} />
            </p>
            <Offer rule={Rule.Data} admin />
            <div className='flex flex-wrap gap-2'>
              {(role >= 10 || Status === 'draft') && (
                <Button variant='outline' onClick={() => edit({ product })}>
                  {t('Edit')}
                </Button>
              )}
              <Button
                variant='outline'
                onClick={() => edit({ product, copy: true })}
              >
                {t('Copy product')}
              </Button>
              {role >= 10 && (
                <Button
                  disabled={busy}
                  onClick={() =>
                    run({
                      action: listed ? 'off' : 'on',
                      label: toggle,
                      detail: name,
                      body: { ID, Revision },
                    })
                  }
                >
                  {toggle}
                </Button>
              )}
              {member && role >= 10 && Status !== 'draft' && (
                <Button
                  disabled={busy}
                  variant='outline'
                  onClick={() => {
                    const user = Number(window.prompt(t('User ID')))
                    if (user > 0 && Number.isSafeInteger(user)) {
                      run({
                        action: 'grant',
                        label: t('Grant membership'),
                        detail: [name, t('User ID'), user].join(' · '),
                        body: { ID, Revision, UserID: user },
                      })
                    }
                  }}
                >
                  {t('Grant membership')}
                </Button>
              )}
              <Button
                variant='outline'
                onClick={() =>
                  show(
                    selected && detail.view === 'sales'
                      ? undefined
                      : { id: ID, view: 'sales' }
                  )
                }
              >
                {t('Product sales')}
              </Button>
              <Button
                variant='outline'
                onClick={() =>
                  show(
                    selected && detail.view === 'versions'
                      ? undefined
                      : { id: ID, view: 'versions' }
                  )
                }
              >
                {t('Version history')}
              </Button>
            </div>
            {selected && detail.view === 'sales' && (
              <History admin={uid} role={role} product={ID} />
            )}
            {selected && detail.view === 'versions' && (
              <Versions uid={uid} product={ID} />
            )}
          </article>
        )
      })}
      <Pager page={page} total={q.data.Total} go={go} />
    </section>
  )
}

// Product lifecycle labels apply to both current and historical revisions.
function ProductState({ status }: { status: string }) {
  const { t } = useTranslation()
  if (status === 'draft') return t('Product draft')
  return status === 'on' ? t('Product on') : t('Product off')
}

// The snapshot identifies who changed the terms and which version was listed.
function Versions({ uid, product }: { uid: number; product: string }) {
  const { t } = useTranslation()
  const [page, go] = useState(1)
  const q = useShop<List<Product>>(
    `versions?product=${product}&page=${page}`,
    uid
  )
  if (q.error) return <p role='alert'>{t('Records unavailable')}</p>
  if (!q.data) return <p>{t('Loading...')}</p>
  return (
    <div className='space-y-2'>
      {q.data.Rows.map((v) => (
        <details className='rounded-lg border p-3' key={v.ID}>
          <summary className='cursor-pointer'>
            v{v.Revision} · <ProductState status={v.Status} /> ·{' '}
            {new Date(v.CreateTime).toLocaleString()} · #{v.CreateBy}
          </summary>
          <Offer rule={v.Rule.Data} admin />
        </details>
      ))}
      <Pager page={page} total={q.data.Total} go={go} />
    </div>
  )
}

// The isolated fixture is the only available provider. No payment secret enters this form.
function Channels({ uid, role }: Pick<Props, 'uid' | 'role'>) {
  const { t } = useTranslation()
  const q = useShop<Settings>('settings', uid)
  const { run, busy } = useShopAction(uid)
  if (q.error) return <p role='alert'>{t('Records unavailable')}</p>
  if (!q.data) return <p>{t('Loading...')}</p>
  const { Policy, Revision, Sandbox } = q.data
  const switches: [string, string, boolean][] = [
    ['Visible', t('Show storefront'), Policy.Visible],
    ['Channel', t('Mock payment channel'), Policy.Channel],
    ['Recharge', t('Allow top-ups'), Policy.Recharge],
    ['Membership', t('Allow memberships'), Policy.Membership],
    [
      'recharge',
      t('Top-up category'),
      !!Policy.Categories?.includes('recharge'),
    ],
    [
      'member',
      t('Membership category'),
      !!Policy.Categories?.includes('member'),
    ],
  ]
  return (
    <form
      key={Revision}
      className='bg-card space-y-4 rounded-xl border p-5 text-sm'
      onSubmit={(e) => {
        e.preventDefault()
        const values = new FormData(e.currentTarget)
        const policy = {
          Visible: values.has('Visible'),
          Channel: values.has('Channel'),
          Recharge: values.has('Recharge'),
          Membership: values.has('Membership'),
          Categories: ['member', 'recharge'].filter((k) => values.has(k)),
          Timeout: Number(values.get('Timeout')),
        }
        run({
          action: 'policy',
          label: t('Save sales settings'),
          detail: switches
            .map(
              ([k, label]) => `${label} · ${values.has(k) ? t('On') : t('Off')}`
            )
            .join('\n'),
          body: { Policy: policy, Revision, Reason: values.get('Reason') },
        })
      }}
    >
      <p className='font-semibold'>{t('Live payments are not supported.')}</p>
      <p>
        {Sandbox
          ? t('Test payments only. No money will be collected.')
          : t('Mock payments require an isolated test server.')}
      </p>
      <fieldset
        disabled={role < 100 || busy}
        className='grid gap-4 sm:grid-cols-2'
      >
        {switches.map(([key, label, value]) => (
          <label key={key} className='flex items-center gap-2'>
            <input
              type='checkbox'
              name={key}
              defaultChecked={value}
              disabled={
                !Sandbox && ['Channel', 'Recharge', 'Membership'].includes(key)
              }
            />
            {label}
          </label>
        ))}
        <label>
          {t('Order timeout in minutes')}
          <Input
            name='Timeout'
            required
            type='number'
            min={1}
            max={1440}
            defaultValue={Policy.Timeout || ''}
          />
        </label>
        {role >= 100 && (
          <label>
            {t('Reason')}
            <Input name='Reason' required />
          </label>
        )}
      </fieldset>
      {role >= 100 && (
        <Button type='submit' disabled={busy}>
          {t('Save sales settings')}
        </Button>
      )}
    </form>
  )
}

type Report = Record<
  | 'Orders'
  | 'Received'
  | 'Refunded'
  | 'Net'
  | 'Purchased'
  | 'Bonus'
  | 'Buyers'
  | 'Active'
  | 'Expired'
  | 'Consumed'
  | 'Estimated'
  | 'Missing'
  | 'Review'
  | 'Unused',
  string
> & { Actual: string | null; Sandbox: boolean }

// Cash, point liabilities and procurement estimates have distinct units.
function Finance({ uid }: { uid: number }) {
  const { t } = useTranslation()
  const { data: f, error } = useShop<Report>('finance', uid)
  if (error) return <p role='alert'>{t('Records unavailable')}</p>
  if (!f) return <p>{t('Loading...')}</p>
  const metrics: [string, string][] = [
    [t('Top-up orders'), f.Orders],
    [t('Payments received'), money(f.Received)],
    [t('Confirmed refunds'), money(f.Refunded)],
    [t('Net receipts'), money(f.Net)],
    [t('Top-up points'), f.Purchased],
    [t('Bonus points'), f.Bonus],
    [t('Points spent'), f.Consumed],
    [t('Unused points'), f.Unused],
    [t('Membership buyers'), f.Buyers],
    [t('Active members'), f.Active],
    [t('Expired members'), f.Expired],
    [t('Pending reconciliation'), f.Review],
    [t('Known model cost'), f.Actual === null ? t('Unknown') : money(f.Actual)],
    [t('Estimated model cost'), money(f.Estimated)],
    [t('Unreported costs'), f.Missing],
  ]
  return (
    <section className='space-y-3'>
      {f.Sandbox && (
        <p className='font-semibold text-amber-600'>
          {t('Isolated test data only. Excluded from official accounts.')}
        </p>
      )}
      <p className='text-muted-foreground text-sm'>
        {t(
          'Cost estimates are separate from provider invoices. Net receipts do not represent profit.'
        )}
      </p>
      <dl className='grid gap-3 sm:grid-cols-2 lg:grid-cols-4'>
        {metrics.map(([label, value]) => (
          <div key={label} className='bg-card rounded-xl border p-4'>
            <dt className='text-muted-foreground text-sm'>{label}</dt>
            <dd className='mt-2 text-xl font-semibold break-all tabular-nums'>
              {value}
            </dd>
          </div>
        ))}
      </dl>
    </section>
  )
}
