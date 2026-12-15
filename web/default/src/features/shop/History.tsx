import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { instant } from '@/features/rewards/api'

import { type List, money, type Rule, useShop, useShopAction } from './api'
import { Offer, Pager } from './Offer'

type View = 'orders' | 'members' | 'refunds' | 'notices' | 'grants'
type RecordRow = {
  ID: string
  UserID?: number
  Admin?: boolean
  Origin?: string
  PaymentOrderID?: string
  Status: string
  Amount: number
  Trade: string
  CreateTime: string
  Terms?: { Data: Rule }
  Revision: number
  ProductID: string
  Channel: string
  Issue: string
  Deadline: number
  PaidAt: number
  Event: string
  Partial?: boolean
  Reason: string
  Start: number
  End: number
  NextGrant: number
  Due: number
  PointRecordID: string
  ExpiresAt: number
}
type Props = {
  admin?: number
  role?: number
  member?: boolean
  product?: string
  sandbox?: boolean
  recharge?: boolean
}

// Personal pages use only session-bound resources. Operator-only filters stay out of personal queries.
export function History(props: Props) {
  const { t } = useTranslation()
  const [view, setView] = useState<View>(props.member ? 'members' : 'orders')
  const menu: [View, string][] = props.member
    ? [
        ['members', t('Membership history')],
        ['grants', t('Membership grants')],
      ]
    : [
        ['orders', props.recharge ? t('Top-up history') : t('Payment history')],
        ['refunds', t('Refund history')],
      ]
  if (props.admin && !props.member) {
    menu.push(['notices', t('Payment notifications')])
  }
  return (
    <section className='min-w-0 space-y-3'>
      <div className='flex flex-wrap gap-2'>
        {menu.map(([code, label]) => (
          <Button
            key={code}
            variant={view === code ? 'default' : 'outline'}
            aria-pressed={view === code}
            onClick={() => setView(code)}
          >
            {label}
          </Button>
        ))}
      </div>
      <Rows
        key={view}
        {...props}
        view={view}
        showRefunds={() => setView('refunds')}
      />
    </section>
  )
}

// Payment actions use order identifiers, never amounts or an asserted payment result.
function Rows({
  view,
  admin,
  role = 1,
  product,
  sandbox,
  recharge,
  showRefunds,
}: Props & { view: View; showRefunds: () => void }) {
  const { t } = useTranslation()
  const [page, go] = useState(1)
  const [query, filter] = useState('')
  const { busy, run } = useShopAction(admin)
  const params = new URLSearchParams(query)
  if (product) params.set('product', product)
  if (recharge) params.set('kind', 'recharge')
  params.set('page', String(page))
  const q = useShop<List<RecordRow>>(`${view}?${params.toString()}`, admin)
  const orders = view === 'orders'
  const members = view === 'members'
  const refunds = view === 'refunds'
  const states: Record<string, string> = {
    pending: t('Pending payment'),
    processing: t('Payment processing'),
    paid: t('Paid, awaiting delivery'),
    done: t('Delivered'),
    failed: t('Payment failed'),
    closed: t('Order closed'),
    review: t('Manual review'),
    refunding: t('Refund in progress'),
    refunded: t('Refunded'),
    active: t('Active membership'),
    revoked: t('Membership revoked'),
    rejected: t('Refund declined'),
    approved: t('Refund approved'),
    expired: members ? t('Membership expired') : t('Skipped after expiry'),
    granted: t('Granted'),
    renewal: t('Renewal'),
    activation: t('Activation'),
    return: t('Reactivation'),
    scheduled: t('Scheduled membership'),
    requested: t('Refund requested'),
  }
  const now = Math.floor(Date.now() / 1000)
  return (
    <>
      {admin && (
        <form
          className='grid items-end gap-2 text-sm sm:grid-cols-3 lg:grid-cols-5'
          onSubmit={(e) => {
            e.preventDefault()
            const form = new FormData(e.currentTarget)
            const search = new URLSearchParams()
            form.forEach((v, k) => {
              if (String(v).trim()) search.set(k, String(v).trim())
            })
            go(1)
            filter(search.toString())
          }}
        >
          {view !== 'notices' && (
            <label>
              {t('User ID')}
              <Input name='user' type='number' min='1' />
            </label>
          )}
          <label>
            {t('Payment order ID')}
            <Input name='order' inputMode='numeric' pattern='[0-9]+' />
          </label>
          {orders && (
            <label>
              {t('Amount in fen')}
              <Input name='amount' type='number' min='0' />
            </label>
          )}
          {orders && !product && (
            <label>
              {t('Product ID')}
              <Input name='product' pattern='[0-9]+' />
            </label>
          )}
          {orders && (
            <label>
              {t('Status')}
              <select
                name='status'
                className='bg-background h-9 w-full rounded-lg border px-2'
              >
                <option value=''>{t('All')}</option>
                {[
                  'pending',
                  'processing',
                  'paid',
                  'done',
                  'failed',
                  'closed',
                  'review',
                  'refunding',
                  'refunded',
                  'revoked',
                ].map((s) => (
                  <option key={s} value={s}>
                    {states[s]}
                  </option>
                ))}
              </select>
            </label>
          )}
          <Button type='submit'>{t('Search')}</Button>
        </form>
      )}
      {q.error && <p role='alert'>{t('Records unavailable')}</p>}
      {q.isPending && <p>{t('Loading...')}</p>}
      {q.data?.Rows.map((row) => {
        const id = row.PaymentOrderID || row.ID
        const rule = row.Terms?.Data
        let status = row.Status
        if (members && status === 'active') {
          if (row.Start > now) status = 'scheduled'
          if (row.End <= now) status = 'expired'
        }
        const detail = [
          id,
          rule?.Name,
          orders || refunds ? money(row.Amount) : '',
          row.UserID,
        ]
          .filter(Boolean)
          .join(' · ')
        const action = (action: string, label: string) => (
          <Button
            variant={action === 'pay' ? 'default' : 'outline'}
            size='sm'
            disabled={busy}
            onClick={() =>
              run({
                action,
                label,
                detail,
                body: { ID: id },
                done: action === 'refund' ? showRefunds : undefined,
              })
            }
          >
            {label}
          </Button>
        )
        return (
          <article
            key={row.ID}
            className='bg-card space-y-3 rounded-xl border p-4 text-sm break-words'
          >
            <div className='flex flex-wrap justify-between gap-2 font-medium'>
              <span>
                {rule?.Name || t('Payment order ID')} · #{id}
              </span>
              <span className='text-primary'>{states[status] ?? status}</span>
            </div>
            <p className='text-muted-foreground text-xs'>
              {admin && row.UserID && (
                <span>
                  {t('User ID')} {row.UserID} ·{' '}
                </span>
              )}
              {new Date(row.CreateTime).toLocaleString()} {row.Channel}{' '}
              {row.Trade} {row.Event}
            </p>
            {(orders || refunds || view === 'notices') && (
              <strong>{money(row.Amount)}</strong>
            )}
            {orders && (
              <p>
                {row.PaidAt ? t('Paid at') : t('Payment deadline')} ·{' '}
                {instant(row.PaidAt || row.Deadline)}
              </p>
            )}
            {status === 'refunding' && (
              <p className='text-muted-foreground'>
                {t(
                  'All assets for this order are frozen pending refund confirmation.'
                )}
              </p>
            )}
            {(status === 'review' || row.Issue === 'refund review') && (
              <p className='text-destructive'>
                {t(
                  'Manual review is required. Check the records before retrying.'
                )}
              </p>
            )}
            {row.Issue && row.Issue !== 'refund review' && (
              <p className='text-destructive'>{row.Issue}</p>
            )}
            {row.Reason && (
              <p>
                {t('Reason')} · {row.Reason}
              </p>
            )}
            {members && (
              <>
                <p>
                  {row.Admin && t('Admin grant')}{' '}
                  {row.Origin && states[row.Origin]}
                </p>
                <p>
                  {instant(row.Start)} → {instant(row.End)}
                </p>
                {row.NextGrant > 0 &&
                  status !== 'expired' &&
                  status !== 'revoked' && (
                    <p>
                      {t('Next grant')} · {instant(row.NextGrant)}
                    </p>
                  )}
                {rule && <Offer rule={rule} />}
              </>
            )}
            {orders && rule && (
              <details>
                <summary className='cursor-pointer'>
                  {t('Order details')} · {t('Product ID')} {row.ProductID} · v
                  {row.Revision}
                </summary>
                <Offer rule={rule} />
              </details>
            )}
            {view === 'grants' && (
              <p>
                {instant(row.Due)} · {status === 'granted' && '+'}
                {row.Amount} {t('Points')} ·{' '}
                {row.ExpiresAt ? instant(row.ExpiresAt) : t('No expiry')} · #
                {row.PointRecordID}
              </p>
            )}
            <div className='flex flex-wrap gap-2'>
              {orders &&
                !admin &&
                sandbox &&
                status === 'pending' &&
                row.Deadline > now &&
                action('pay', t('Simulate payment'))}
              {orders &&
                (!admin || role >= 10) &&
                row.Channel === 'sandbox' &&
                [
                  'pending',
                  'processing',
                  'review',
                  'paid',
                  'refunding',
                ].includes(status) &&
                action('query', t('Check payment'))}
              {orders &&
                role >= 10 &&
                ['paid', 'refunding'].includes(status) &&
                action('retry', t('Retry delivery'))}
              {orders &&
                !admin &&
                status === 'done' &&
                row.Issue !== 'refund review' &&
                row.Amount > 0 &&
                action('refund', t('Request full refund'))}
              {refunds &&
                role >= 10 &&
                ['requested', 'review'].includes(status) && (
                  <>
                    {!row.Partial && action('approve', t('Approve refund'))}
                    {action('reject', t('Decline refund'))}
                  </>
                )}
              {members &&
                role >= 10 &&
                row.Admin &&
                ['active', 'scheduled'].includes(status) &&
                action('revoke', t('Revoke membership'))}
            </div>
          </article>
        )
      })}
      {q.data && <Pager page={page} total={q.data.Total} go={go} />}
    </>
  )
}
