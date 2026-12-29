import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  type CanvasMembership,
  canvasTime,
  formatPoints,
} from '@/features/rewards/canvas-api'
import { AccountShop } from '@/features/rewards/shop'
import { type Offer, validity, yuan } from '@/features/rewards/shop/api'

import { OperationRows } from '../OperationDialog'
import { DeleteAccount } from './Directory'
import { amount } from './labels'
import { RecordDialog, RecordTable } from './RecordTable'

type User = { user_id: number; username: string }
type Member = User & {
  role: number
  can_upgrade: boolean
  membership: CanvasMembership
}
type Customer = User & { balance: string }
type Change = {
  time: number
  type: string
  actor: string
  before: CanvasMembership
  after: CanvasMembership
  paid_cents: number | null
  unused_amount: string | null
}
type Purchase = {
  offer: Offer
  paid_cents?: number
  unit_price: string
  paid_at: number
  expires_at: number
  remaining: string
  remaining_amount: string
  status: string
  actor: string
}

function useMembershipLabels() {
  const { t } = useTranslation()
  return {
    cycles: {
      year: t('Annual plan'),
      quarter: t('Quarterly plan'),
      month: t('Monthly plan'),
      none: t('Not subscribed'),
    },
    status: {
      none: t('Not subscribed'),
      active: t('Active'),
      expired: t('Expired'),
    },
  }
}

// 会籍详情和历史对比只从快照取值，不引用当前在售权益和价格。
function Snapshot({ member: m }: { member: CanvasMembership }) {
  const { t } = useTranslation()
  const { cycles, status } = useMembershipLabels()
  const none = !m.status || m.status === 'none'
  let renewal = t('One-time purchase')
  if (m.renew_cents != null) renewal = m.auto_renew ? t('On') : t('Off')
  return (
    <OperationRows
      rows={[
        { label: t('Status'), value: status[m.status] ?? status.none },
        { label: t('Concurrent tasks'), value: m.concurrency },
        { label: t('Storage (GB)'), value: m.storage_gb },
        ...(none
          ? []
          : [
              { label: t('Tier name'), value: m.name },
              { label: t('Billing cycle'), value: cycles[m.cycle] },
              { label: t('Offer price'), value: yuan(m.price_cents) },
              { label: t('Original price'), value: yuan(m.original_cents) },
              {
                label: t('Renewal price (CNY)'),
                value: m.renew_cents == null ? '—' : yuan(m.renew_cents),
              },
              {
                label: t('Points per period'),
                value: formatPoints(m.period_points),
              },
              {
                label: t('Subscription expiry'),
                value: canvasTime(m.expires_at),
              },
              {
                label: t('Current period'),
                value: `${m.period} / ${m.periods}`,
              },
              { label: t('Period expiry'), value: canvasTime(m.period_end) },
              {
                label: t('Eligible models'),
                value: m.models?.join(' · ') || t('Inherit site permissions'),
              },
              { label: t('Auto-renewal'), value: renewal },
            ]),
      ]}
    />
  )
}

export function Members(props: {
  uid: number
  role: number
  writable: boolean
  canManageUsers: boolean
}) {
  const { t } = useTranslation()
  const { cycles, status } = useMembershipLabels()
  const [history, show] = useState<Member>()
  const [details, inspect] = useState<Member>()
  const [compare, view] = useState<Change>()
  const [selected, buy] = useState<Member>()
  const [deleting, remove] = useState<Member>()
  const events: Record<string, string> = {
    open: t('Activate'),
    upgrade: t('Upgrade membership'),
    renew: t('Renew'),
    cancel: t('Cancel auto-renewal'),
    period: t('Period expiry'),
    expire: t('Subscription expiry'),
  }
  return (
    <>
      <RecordTable<Member>
        uid={props.uid}
        path='members'
        filters={[
          { key: 'username', title: t('Username') },
          { key: 'name', title: t('Tier name') },
          { key: 'cycle', title: t('Billing cycle'), choices: cycles },
          { key: 'status', title: t('Status'), choices: status },
        ]}
        columns={[
          [t('User'), (r) => r.username],
          [t('Tier name'), (r) => r.membership.name || status.none],
          [
            t('Billing cycle'),
            (r) =>
              r.membership.status === 'none' ? '' : cycles[r.membership.cycle],
          ],
          [t('Status'), (r) => status[r.membership.status]],
          [
            t('Offer price'),
            (r) =>
              r.membership.status === 'none'
                ? ''
                : yuan(r.membership.price_cents),
          ],
          [
            t('Points per period'),
            (r) => formatPoints(r.membership.period_points),
          ],
          [t('Period expiry'), (r) => canvasTime(r.membership.period_end)],
          [
            t('Subscription expiry'),
            (r) => canvasTime(r.membership.expires_at),
          ],
          [
            t('Actions'),
            (r) => (
              <div className='flex flex-wrap gap-1 sm:min-w-48'>
                <Button variant='outline' onClick={() => inspect(r)}>
                  {t('Details')}
                </Button>
                <Button variant='outline' onClick={() => show(r)}>
                  {t('Membership changes')}
                </Button>
                {props.writable && (
                  <Button
                    variant='ghost'
                    disabled={
                      r.membership.status === 'expired' ||
                      (r.membership.status === 'active' && !r.can_upgrade)
                    }
                    onClick={() => buy(r)}
                  >
                    {r.membership.status === 'none'
                      ? t('Join membership')
                      : events.upgrade}
                  </Button>
                )}
                {props.canManageUsers && r.role < props.role && (
                  <Button
                    variant='ghost'
                    className='text-destructive'
                    disabled={r.membership.status !== 'none'}
                    onClick={() => remove(r)}
                  >
                    {t('Delete')}
                  </Button>
                )}
              </div>
            ),
          ],
        ]}
      />
      {deleting && props.canManageUsers && (
        <DeleteAccount
          uid={props.uid}
          id={deleting.user_id}
          username={deleting.username}
          close={() => remove(undefined)}
        />
      )}
      {details && (
        <RecordDialog title={details.username} close={() => inspect(undefined)}>
          <Snapshot member={details.membership} />
        </RecordDialog>
      )}
      {history && (
        <RecordDialog
          title={`${history.username} · ${t('Membership changes')}`}
          close={() => show(undefined)}
        >
          <RecordTable<Change>
            uid={props.uid}
            path={`members/${history.user_id}/changes`}
            empty={t('No membership changes')}
            filters={[
              { key: 'type', title: t('Change type'), choices: events },
              { key: 'start_time', time: true, title: t('Start time (UTC+8)') },
              { key: 'end_time', time: true, title: t('End time (UTC+8)') },
            ]}
            columns={[
              [t('Time'), (r) => canvasTime(r.time)],
              [t('Change type'), (r) => events[r.type]],
              [
                t('Actor'),
                (r) => (r.actor === 'system' ? t('System') : r.actor),
              ],
              [t('Before change'), (r) => r.before.name || status.none],
              [t('After change'), (r) => r.after.name || status.none],
              [
                t('Amount paid'),
                (r) => (r.paid_cents == null ? '' : yuan(r.paid_cents)),
              ],
              [t('Unused amount'), (r) => amount(r.unused_amount)],
              [
                t('Actions'),
                (r) => (
                  <Button variant='outline' onClick={() => view(r)}>
                    {t('Details')}
                  </Button>
                ),
              ],
            ]}
          />
          {compare && (
            <RecordDialog
              title={`${history.username} · ${events[compare.type]}`}
              close={() => view(undefined)}
            >
              <div className='grid gap-5 sm:grid-cols-2'>
                {(['before', 'after'] as const).map((key) => (
                  <div key={key}>
                    <h3 className='mb-2 font-medium'>
                      {key === 'before'
                        ? t('Before change')
                        : t('After change')}
                    </h3>
                    <Snapshot member={compare[key]} />
                  </div>
                ))}
              </div>
            </RecordDialog>
          )}
        </RecordDialog>
      )}
      {selected && (
        <RecordDialog title={selected.username} close={() => buy(undefined)}>
          {selected.membership.status === 'active' && (
            <div className='mb-3 flex flex-wrap gap-x-4 gap-y-1 text-sm tabular-nums'>
              <span>
                {t('Offer price')} · {yuan(selected.membership.price_cents)}
              </span>
              <span>
                {t('Current period')} · {selected.membership.period} /{' '}
                {selected.membership.periods}
              </span>
              <span>
                {t('Points per period')} ·{' '}
                {formatPoints(selected.membership.period_points)}
              </span>
            </div>
          )}
          <AccountShop
            uid={props.uid}
            tab='plans'
            target={selected.user_id}
            username={selected.username}
            membership={selected.membership}
          />
        </RecordDialog>
      )}
    </>
  )
}

// 管理员免付充值仍保留订单凭证。历史实付代购按原订单展示，不能用操作人推断积分来源。
export function Customers(props: { uid: number; writable: boolean }) {
  const { t } = useTranslation()
  const [history, show] = useState<Customer>()
  const [selected, buy] = useState<Customer>()
  const states: Record<string, string> = {
    available: t('Available'),
    used: t('Used up'),
    expired: t('Expired'),
  }
  const state = { key: 'status', title: t('Status'), choices: states }
  return (
    <>
      <RecordTable<Customer>
        uid={props.uid}
        path='customers'
        filters={[{ key: 'username', title: t('Username') }, state]}
        columns={[
          [t('Username'), (r) => r.username],
          [t('General top-up point balance'), (r) => formatPoints(r.balance)],
          [
            t('Actions'),
            (r) => (
              <div className='flex flex-wrap gap-2'>
                {props.writable && (
                  <Button variant='outline' onClick={() => buy(r)}>
                    {t('Recharge points')}
                  </Button>
                )}
                <Button variant='outline' onClick={() => show(r)}>
                  {t('Purchases and expiry')}
                </Button>
              </div>
            ),
          ],
        ]}
      />
      {history && (
        <RecordDialog
          title={`${history.username} · ${t('Purchases and expiry')}`}
          close={() => show(undefined)}
        >
          <RecordTable<Purchase>
            uid={props.uid}
            path={`customers/${history.user_id}/purchases`}
            filters={[{ key: 'name', title: t('Tier name') }, state]}
            empty={t('No purchases')}
            columns={[
              [t('Tier name'), (r) => r.offer.name],
              [t('Status'), (r) => states[r.status]],
              [
                t('Point source'),
                (r) =>
                  r.offer.test_quota ? t('Test quota') : t('User recharge'),
              ],
              [t('Credited points'), (r) => formatPoints(r.offer.total_points)],
              [t('Paid points'), (r) => formatPoints(r.offer.paid_points)],
              [t('Bonus points'), (r) => formatPoints(r.offer.bonus_points)],
              [
                t('Amount paid'),
                (r) => yuan(r.paid_cents ?? r.offer.price_cents),
              ],
              [t('Original price'), (r) => yuan(r.offer.original_cents)],
              [t('Discount'), (r) => yuan(r.offer.saving_cents)],
              [t('Unit price'), (r) => amount(r.unit_price)],
              [t('Time'), (r) => canvasTime(r.paid_at)],
              [t('Validity'), (r) => validity(r.offer)],
              [t('Expires at'), (r) => canvasTime(r.expires_at)],
              [t('Remaining points'), (r) => formatPoints(r.remaining)],
              [t('Remaining amount'), (r) => amount(r.remaining_amount)],
              [
                t('Actor'),
                (r) => (r.actor === 'system' ? t('System') : r.actor),
              ],
            ]}
          />
        </RecordDialog>
      )}
      {selected && (
        <RecordDialog title={selected.username} close={() => buy(undefined)}>
          <AccountShop
            uid={props.uid}
            tab='shop'
            target={selected.user_id}
            username={selected.username}
          />
        </RecordDialog>
      )}
    </>
  )
}
