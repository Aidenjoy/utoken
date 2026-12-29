import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  canvasTime,
  type CanvasPanel,
  type Category,
  defaultOrder,
  formatPoints,
  usePointLabels,
} from '@/features/rewards/canvas-api'

import { OperationRows } from '../OperationDialog'
import { amount, useChannels } from './labels'
import { RecordDialog, RecordTable, Rows, type Column } from './RecordTable'
import { type Price, components } from './schema'

type Batch = {
  batch_id: string
  category: Category
  points: string
  unit_price: string
  expires_at: number
  due: string
  paid: string
}
type Entry = Batch & {
  id: string
  username: string
  source: string
  status: string
  action: string
  request_id: string
  task_id: string
  model: string
  time: number
  remaining: string
  category_balance: string
  amount: string
  remaining_amount: string
}
type Account = Pick<CanvasPanel, 'balance' | 'order'> & {
  id: number
  username: string
}
type Log = {
  id: string
  request_id: string
  task_id: string
  username: string
  model: string
  spec: string
  type: string
  status: string
  time: number
  usage: Partial<Record<(typeof components)[number], number>>
  prices: Price[]
  multiplier: string
  prepaid: string
  due: string
  paid: string
  points: string
  unpaid: string
  channel_paid: string | null
  profit: string | null
  details: Batch[]
}

// 人工批次可永久有效，其他缺少到期时间的历史记录仍显示空值。
function batchExpiry(row: Batch, permanent: string): string {
  return row.category === 'admin' && row.expires_at === 0
    ? permanent
    : canvasTime(row.expires_at)
}

// 每行只显示一次渠道实收和利润。按锁定价格和批次展开，禁止用当前配置重算。
export function Usage(props: { uid: number; request?: string; task?: string }) {
  const { t } = useTranslation()
  const labels = usePointLabels()
  const channels = useChannels()
  const [row, inspect] = useState<Log>()
  const types: Record<string, string> = {
    consume: t('Consumption'),
    refund: t('Refund'),
  }
  const states: Record<string, string> = {
    success: t('Success'),
    failed: t('Failed'),
    returned: t('Returned'),
  }
  const units = {
    million_tokens: t('Per million tokens'),
    second: t('Per second'),
    image: t('Per image'),
  }
  return (
    <>
      <RecordTable<Log>
        uid={props.uid}
        path='usage'
        initial={{ request_id: props.request, task_id: props.task }}
        filters={[
          { key: 'model', title: t('Model name') },
          { key: 'username', title: t('Username') },
          { key: 'type', title: t('Type'), choices: types },
          { key: 'status', title: t('Status'), choices: states },
          { key: 'request_id', title: t('Upstream request ID') },
          { key: 'task_id', title: t('Task ID') },
          { key: 'from', title: t('Start time (UTC+8)'), time: true },
          { key: 'until', title: t('End time (UTC+8)'), time: true },
        ]}
        columns={[
          [t('Time'), (r) => canvasTime(r.time)],
          [t('User'), (r) => r.username],
          [
            t('Model'),
            (r) => (
              <>
                {r.model}
                <p className='text-muted-foreground text-xs'>
                  {r.spec && `${r.spec} · `}
                  {r.multiplier}×
                </p>
              </>
            ),
          ],
          [t('Type'), (r) => types[r.type]],
          [t('Status'), (r) => states[r.status]],
          [t('Amount due'), (r) => amount(r.due)],
          [t('Amount paid'), (r) => amount(r.paid)],
          [t('Points paid'), (r) => formatPoints(r.points)],
          [t('Channel charge'), (r) => amount(r.channel_paid)],
          [t('Profit'), (r) => amount(r.profit)],
          [
            t('Actions'),
            (r) => (
              <Button variant='outline' onClick={() => inspect(r)}>
                {t('Details')}
              </Button>
            ),
          ],
        ]}
      />
      {row && (
        <RecordDialog
          title={`${row.username} · ${row.model} · ${canvasTime(row.time)}`}
          close={() => inspect(undefined)}
        >
          <div className='grid gap-4 sm:grid-cols-2'>
            <OperationRows
              rows={[
                {
                  label: t('Type'),
                  value: `${types[row.type]} · ${states[row.status]}`,
                },
                { label: t('Specification'), value: row.spec },
                { label: t('Price multiplier'), value: `${row.multiplier}×` },
                { label: t('Upstream request ID'), value: row.request_id },
                { label: t('Task ID'), value: row.task_id },
                {
                  label: t('Actual usage'),
                  value:
                    components
                      .filter((k) => row.usage?.[k])
                      .map((k) => `${channels[k]} ${row.usage[k]}`)
                      .join(' · ') || '—',
                },
              ]}
            />
            <OperationRows
              rows={[
                { label: t('Prepaid amount'), value: amount(row.prepaid) },
                { label: t('Amount due'), value: amount(row.due) },
                { label: t('Amount paid'), value: amount(row.paid) },
                { label: t('Points paid'), value: formatPoints(row.points) },
                { label: t('Uncollected amount'), value: amount(row.unpaid) },
                { label: t('Channel charge'), value: amount(row.channel_paid) },
                { label: t('Profit'), value: amount(row.profit) },
              ]}
            />
          </div>
          <h3 className='font-medium'>{t('Locked base prices')}</h3>
          <Rows
            items={row.prices ?? []}
            rowKey={(r) => r.spec}
            columns={[
              [t('Specification'), (r) => r.spec],
              [t('Pricing unit'), (r) => units[r.unit]],
              [
                t('Base prices (CNY)'),
                (r) =>
                  components
                    .filter((k) => r[k] != null)
                    .map((k) => `${channels[k]} ${amount(r[k])}`)
                    .join(' · '),
              ],
            ]}
          />
          <h3 className='font-medium'>{t('Batch breakdown')}</h3>
          <Rows
            items={row.details ?? []}
            rowKey={(r) => r.batch_id}
            columns={[
              [t('Batch ID'), (r) => r.batch_id],
              [t('Category'), (r) => labels[r.category] ?? t('Other')],
              [t('Points'), (r) => formatPoints(r.points)],
              [t('Unit price'), (r) => amount(r.unit_price)],
              [t('Expires at'), (r) => batchExpiry(r, t('Ops permanent'))],
              [t('Batch amount due'), (r) => amount(r.due)],
              [t('Batch amount paid'), (r) => amount(r.paid)],
            ]}
          />
        </RecordDialog>
      )}
    </>
  )
}

// 账户只读。批次和流水分页独立，跳转到生成记录时带原关联标识。
export function Accounts(props: {
  uid: number
  canReadUsage: boolean
  sourceOrder: string[]
}) {
  const { t } = useTranslation()
  const labels = usePointLabels()
  const [selected, select] = useState<{ row: Account; flows: boolean }>()
  const [action, setAction] = useState('')
  const [usage, inspect] = useState<Entry>()
  const columns: Column<Account>[] = [
    [t('User'), (r) => r.username],
    ...defaultOrder.map(
      (k): Column<Account> => [labels[k], (r) => formatPoints(r.balance[k])]
    ),
    [t('Total'), (r) => formatPoints(r.balance.total)],
  ]
  const states: Record<string, string> = {
    available: t('Available'),
    used: t('Used up'),
    expired: t('Expired'),
    cleared: t('Cleared'),
  }
  const actions: Record<string, string> = {
    earned: t('Credited'),
    spent: t('Consumed'),
    expired: t('Expired'),
  }
  const sources: Record<string, string> = {
    register: t('Registration gift'),
    login: t('Daily sign-in gift'),
    recharge: t('Points store'),
    member: t('Membership grant'),
    admin: labels.admin,
    upgrade_grant: t('Upgrade grant'),
    refund: t('Failure refund'),
    debit: t('Generation charge'),
    upgrade: t('Upgrade clearance'),
    expire: t('Expiry clearance'),
  }
  const groups: Record<string, string[]> = {
    earned: [
      'register',
      'login',
      'recharge',
      'member',
      'upgrade_grant',
      'refund',
    ],
    spent: ['debit', 'upgrade'],
    expired: ['expire'],
  }
  const flows = selected?.flows
  const names = [
    ...(flows
      ? (groups[action] ?? Object.values(groups).flat())
      : groups.earned),
  ]
  // 固定来源用后端字典项 ID 对齐，切换语言不会改变业务排序。
  const sourceIds = Object.fromEntries(
    [groups.earned, groups.spent, groups.expired].flatMap((group, index) =>
      group.map((name, i) => [name, `dict_${index + 4}_${i + 1}`])
    )
  )
  names.sort(
    (a, b) =>
      props.sourceOrder.indexOf(sourceIds[a]) -
      props.sourceOrder.indexOf(sourceIds[b])
  )
  // 人工发放不在内置来源字典中，单独附在到账来源后，避免挤占原有字典项 ID。
  if (!flows || !action || action === 'earned') names.push('admin')
  const source = {
    key: 'source',
    title: t('Source'),
    choices: Object.fromEntries(names.map((k) => [k, sources[k]])),
  }
  const common: Column<Entry>[] = [
    [t('Batch ID'), (r) => r.batch_id],
    [t('Category'), (r) => labels[r.category] ?? t('Other')],
    [t('Source'), (r) => sources[r.source] ?? t('Other')],
  ]
  return (
    <>
      <RecordTable<Account>
        uid={props.uid}
        path='accounts'
        filters={[{ key: 'username', title: t('Username') }]}
        columns={[
          ...columns,
          [
            t('Point usage order'),
            (r) => r.order.map((k) => labels[k] ?? t('Other')).join(' → '),
          ],
          [
            t('Details'),
            (r) => (
              <div className='flex flex-wrap gap-2'>
                {[false, true].map((f) => (
                  <Button
                    key={String(f)}
                    variant='outline'
                    onClick={() => {
                      setAction('')
                      select({ row: r, flows: f })
                    }}
                  >
                    {f ? t('Point ledger') : t('Point batches')}
                  </Button>
                ))}
              </div>
            ),
          ],
        ]}
      />
      {selected && (
        <RecordDialog
          title={`${selected.row.username} · ${
            flows ? t('Point ledger') : t('Point batches')
          }`}
          close={() => select(undefined)}
        >
          <Rows columns={columns} items={[selected.row]} />
          <RecordTable<Entry>
            uid={props.uid}
            path={`accounts/${selected.row.id}${flows ? '/flows' : '/batches'}`}
            onFilter={(key, value) => {
              if (key === 'action' || !key) setAction(value)
            }}
            filters={
              flows
                ? [
                    { key: 'username', title: t('Username') },
                    { key: 'action', title: t('Action'), choices: actions },
                    source,
                    { key: 'from', title: t('Start time (UTC+8)'), time: true },
                    { key: 'until', title: t('End time (UTC+8)'), time: true },
                  ]
                : [
                    {
                      key: 'category',
                      title: t('Category'),
                      choices: Object.fromEntries(
                        defaultOrder.map((k) => [k, labels[k]])
                      ),
                    },
                    source,
                    { key: 'status', title: t('Status'), choices: states },
                  ]
            }
            columns={
              flows
                ? [
                    [t('Time'), (r) => canvasTime(r.time)],
                    [t('User'), (r) => r.username],
                    [t('Action'), (r) => actions[r.action]],
                    ...common,
                    [t('Model'), (r) => r.model],
                    [
                      t('Points change'),
                      (r) =>
                        r.points && BigInt(r.points) > 0n
                          ? `+${formatPoints(r.points)}`
                          : formatPoints(r.points),
                    ],
                    [t('Remaining points'), (r) => formatPoints(r.remaining)],
                    [
                      t('Category balance'),
                      (r) => formatPoints(r.category_balance),
                    ],
                    [t('Unit price'), (r) => amount(r.unit_price)],
                    [t('Batch amount due'), (r) => amount(r.due)],
                    [t('Batch amount paid'), (r) => amount(r.paid)],
                    [
                      t('Expires at'),
                      (r) => batchExpiry(r, t('Ops permanent')),
                    ],
                    [t('Upstream request ID'), (r) => r.request_id],
                    [t('Task ID'), (r) => r.task_id],
                    [t('Created at'), (r) => canvasTime(r.time)],
                    [
                      t('Details'),
                      (r) =>
                        props.canReadUsage &&
                        (r.request_id || r.task_id) && (
                          <Button variant='outline' onClick={() => inspect(r)}>
                            {t('Usage logs')}
                          </Button>
                        ),
                    ],
                  ]
                : [
                    ...common,
                    [t('Status'), (r) => states[r.status]],
                    [t('Credited points'), (r) => formatPoints(r.points)],
                    [t('Remaining points'), (r) => formatPoints(r.remaining)],
                    [t('Batch amount'), (r) => amount(r.amount)],
                    [t('Remaining amount'), (r) => amount(r.remaining_amount)],
                    [t('Unit price'), (r) => amount(r.unit_price)],
                    [t('Effective time'), (r) => canvasTime(r.time)],
                    [
                      t('Expires at'),
                      (r) => batchExpiry(r, t('Ops permanent')),
                    ],
                    [t('Created at'), (r) => canvasTime(r.time)],
                  ]
            }
          />
          {usage && (
            <RecordDialog
              title={t('Usage logs')}
              close={() => inspect(undefined)}
            >
              <Usage
                uid={props.uid}
                request={usage.request_id}
                task={usage.task_id}
              />
            </RecordDialog>
          )}
        </RecordDialog>
      )}
    </>
  )
}
