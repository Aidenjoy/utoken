import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

import { buttonVariants } from '@/components/ui/button'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Rows } from '@/features/operation/canvas/RecordTable'
import { cn } from '@/lib/utils'

import { canvasTime, formatPoints, useCanvasPanel } from './canvas-api'
import { yuan, type Order, type Selection } from './shop/api'
import {
  SubscriptionError,
  SubscriptionRecords,
  TierName,
} from './SubscriptionRecords'

type PointPurchase = {
  order_id: string
  name: string
  test_quota?: boolean
  paid_points: string
  bonus_points: string
  total_points: string
  paid_cents: number
  original_cents: number
  paid_at: number
  valid_months: number
  expires_at: number
  status: 'available' | 'used' | 'expired'
}

type Purchase = Pick<Selection, 'kind' | 'cycle'> & {
  order_id: string
  time: number
  name: string
  amount_cents: number
  status: Order['status'] | 'renewing'
  test_quota?: boolean
}

const actionClass = cn(
  buttonVariants({ variant: 'outline' }),
  'h-auto min-h-8 max-w-full py-1.5 text-center whitespace-normal max-sm:min-h-10'
)

// 购买记录和当前会员统一展示商品周期，是否真的自动续费另看签约状态。
function useCycleNames() {
  const { t } = useTranslation()
  return {
    year: t('Recurring annual plan'),
    quarter: t('Recurring quarterly plan'),
    month: t('Recurring monthly plan'),
    once: '',
    none: '',
  }
}

// 升档沿用原订阅的整段到期日和期次。到期后仍展示最后一档，非会员单独显示开通入口。
function Membership() {
  const { t } = useTranslation()
  const cycles = useCycleNames()
  const { data, isError, refetch } = useCanvasPanel()
  if (isError && (!data || data.membership.status === 'none')) {
    return <SubscriptionError retry={refetch} />
  }
  if (!data) return <p role='status'>{t('Loading...')}</p>
  const member = data.membership
  if (member.status === 'none') {
    return (
      <div className='space-y-4 py-12 text-center'>
        <p role='status'>
          {t('You have not subscribed to a membership plan yet.')}
        </p>
        <Link
          to='/rewards'
          search={{ tab: 'plans' }}
          className={cn(buttonVariants(), 'max-sm:min-h-10')}
        >
          {t('Join membership')}
        </Link>
      </div>
    )
  }
  return (
    <>
      {isError && <SubscriptionError retry={refetch} />}
      <Rows
        items={[member]}
        rowKey={(m) => m.plan_id}
        columns={[
          [
            t('Renewal cycle'),
            (m) => (
              <>
                {cycles[m.cycle]}
                {m.status === 'active' && (
                  <p className='text-muted-foreground text-xs @3xl/list:max-w-36'>
                    {m.auto_renew
                      ? t('Auto-renewal on')
                      : t('Auto-renewal off')}
                  </p>
                )}
              </>
            ),
          ],
          [t('Current tier'), (m) => <TierName item={m} />],
          [t('Sale price'), (m) => yuan(m.price_cents)],
          [
            t('List price'),
            (m) => (
              <s className='text-muted-foreground'>{yuan(m.original_cents)}</s>
            ),
          ],
          [t('Monthly points'), (m) => formatPoints(m.period_points)],
          [
            t('Status'),
            (m) =>
              m.status === 'active'
                ? t('Membership active')
                : t('Subscription expired'),
          ],
          [
            t('Subscription end date'),
            (m) => canvasTime(m.expires_at).slice(0, 10),
          ],
          [
            t('Current period'),
            (m) =>
              t('Period {{current}} of {{total}}', {
                current: m.period,
                total: m.periods,
              }),
          ],
          [
            t('Actions'),
            () => (
              <Link
                to='/rewards'
                search={{ tab: 'plans' }}
                className={actionClass}
              >
                {t('Upgrade membership')}
              </Link>
            ),
          ],
        ]}
      />
      <p className='text-muted-foreground border-t px-3 py-3 text-xs leading-relaxed'>
        {t('Each period lasts 31 days.')} · {t('Beijing time')}
      </p>
    </>
  )
}

// 表格内日期和时分秒分行对齐，窄屏逐项展示时可使用整行宽度。
function BatchTime(props: { seconds: number }) {
  const [date, time] = canvasTime(props.seconds).split(' ')
  return (
    <>
      {date}{' '}
      <span className='text-muted-foreground @3xl/list:block'>{time}</span>
    </>
  )
}

// 充值和加赠来自同一到账批次，立省按该单实付金额计算，日期不从当前商品配置推算。
function PointSubscriptions() {
  const { t } = useTranslation()
  const states = {
    available: t('Available'),
    used: t('Used up'),
    expired: t('Expired'),
  }
  return (
    <SubscriptionRecords<PointPurchase>
      path='points/purchases'
      empty={t('You have not topped up any general points yet.')}
      columns={[
        [t('Tier name'), (r) => <TierName item={r} />],
        [t('Purchased'), (r) => formatPoints(r.paid_points)],
        [t('Bonus'), (r) => formatPoints(r.bonus_points)],
        [
          t('Credited points'),
          (r) => <strong>{formatPoints(r.total_points)}</strong>,
        ],
        [t('Sale price'), (r) => yuan(r.paid_cents)],
        [
          t('List price'),
          (r) => (
            <s className='text-muted-foreground'>{yuan(r.original_cents)}</s>
          ),
        ],
        [t('Savings'), (r) => yuan(r.original_cents - r.paid_cents)],
        [t('Credited at'), (r) => <BatchTime seconds={r.paid_at} />],
        [
          t('Validity'),
          (r) =>
            r.valid_months % 12 === 0
              ? t('{{years}} yr', { years: r.valid_months / 12 })
              : t('{{months}} mo', { months: r.valid_months }),
        ],
        [t('Expiry time'), (r) => <BatchTime seconds={r.expires_at} />],
        [t('Status'), (r) => states[r.status]],
        [
          t('Actions'),
          () => (
            <Link
              to='/rewards'
              search={{ tab: 'shop' }}
              className={actionClass}
            >
              {t('Top up points')}
            </Link>
          ),
        ],
      ]}
    />
  )
}

// 交易按原始订单展示，保留升档前的会员订单和未完成支付的状态。
function PurchaseHistory() {
  const { t } = useTranslation()
  const cycles = useCycleNames()
  const states = {
    pending: t('Awaiting payment'),
    renewing: t('Renewal in progress'),
    paid: t('Payment received, processing order'),
    fulfilled: t('Payment successful'),
    review: t('Payment under review'),
    expired: t('Payment window expired'),
    failed: t('Payment failed'),
    cancelled: t('Order cancelled'),
  }
  return (
    <SubscriptionRecords<Purchase>
      path='orders'
      empty={t('You have no purchase history yet.')}
      columns={[
        [t('Transaction time'), (r) => canvasTime(r.time)],
        [
          t('Product name'),
          (r) =>
            r.kind === 'plan'
              ? `${t('Membership purchase')} · ${cycles[r.cycle]} · ${r.name}`
              : `${t('Points store top-up')} · ${r.name}`,
        ],
        [t('Order ID'), (r) => r.order_id],
        [t('Transaction amount'), (r) => yuan(r.amount_cents)],
        [
          t('Transaction status'),
          (r) =>
            r.test_quota && r.status === 'fulfilled'
              ? t('Test quota granted')
              : states[r.status],
        ],
      ]}
    />
  )
}

// 沿用积分明细的页面布局。面板只挂载选中的内容，未打开的列表不发送请求。
export function Subscriptions() {
  const { t } = useTranslation()
  return (
    <main className='h-full w-full min-w-0 overflow-y-auto'>
      <div className='mx-auto max-w-7xl space-y-6 p-4 sm:p-7 lg:p-9'>
        <div className='flex flex-wrap items-center justify-between gap-3'>
          <h1 className='text-2xl font-semibold'>
            {t('Subscription management')}
          </h1>
          <Link
            to='/rewards'
            search={{ tab: 'points' }}
            className={cn(
              buttonVariants({ variant: 'link' }),
              'text-foreground underline'
            )}
          >
            {t('Points details')}
          </Link>
        </div>
        <Tabs defaultValue='membership' className='gap-5'>
          <div className='border-b'>
            <TabsList
              variant='line'
              aria-label={t('Subscription management')}
              className='max-w-full gap-2 px-0 group-data-horizontal/tabs:h-auto sm:gap-5'
            >
              <TabsTrigger
                value='membership'
                className='min-h-10 whitespace-normal'
              >
                {t('Membership subscriptions')}
              </TabsTrigger>
              <TabsTrigger
                value='points'
                className='min-h-10 whitespace-normal'
              >
                {t('Point subscriptions')}
              </TabsTrigger>
              <TabsTrigger
                value='purchases'
                className='min-h-10 whitespace-normal'
              >
                {t('Purchase history')}
              </TabsTrigger>
            </TabsList>
          </div>
          <TabsContent value='membership'>
            <Membership />
          </TabsContent>
          <TabsContent
            value='points'
            className='@3xl/list:@max-4xl/list:[&_table]:text-xs @3xl/list:@max-6xl/list:[&_td]:px-1.5 @3xl/list:@max-6xl/list:[&_th]:px-1.5'
          >
            <PointSubscriptions />
          </TabsContent>
          <TabsContent value='purchases'>
            <PurchaseHistory />
          </TabsContent>
        </Tabs>
      </div>
    </main>
  )
}
