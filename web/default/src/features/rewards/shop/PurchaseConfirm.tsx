import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { formatCanvasYuan } from '@/lib/canvas-money'

import { canvasTime, formatPoints, type CanvasMembership } from '../canvas-api'
import {
  type Offer,
  type Quote,
  type Selection,
  type Upgrade,
  monthlyPrice,
  shopPost,
  yuan,
  validity,
} from './api'
import type { Pending } from './pending'

type Props = {
  uid: number
  target?: number
  username?: string
  selection: Selection
  member?: CanvasMembership
  busy: boolean
  error: string
  onClose: () => void
  onSubmit: (checkout: Pending['checkout']) => void
}

// 仅翻译已识别的方式，支持商户自行配置的其他网关代码。
export function MethodLabel({ method }: { method: string }) {
  const { t } = useTranslation()

  if (method === 'free') return t('No payment required')
  if (method === 'alipay') return t('Alipay')
  if (method === 'wxpay') return t('WeChat Pay')
  if (method === 'qqpay') return t('QQ Wallet')
  return method
}

// 已履约订单只使用 upgrade_result，避免付款期间追加消费使预计补发量失真。
export function UpgradeSummary(props: {
  detail: Upgrade
  unitRatio?: string
  offer: Offer
  member?: CanvasMembership
  previousName?: string
  final?: boolean
  testQuota?: boolean
}) {
  const { t } = useTranslation()
  const d = props.detail
  const from =
    props.member?.plan_id === d.from_plan_id
      ? props.member.name
      : (props.previousName ?? d.from_plan_id)
  return (
    <div className='bg-muted/60 space-y-2 rounded-lg p-3 text-sm [overflow-wrap:anywhere]'>
      <p className='font-medium'>
        {from} → {props.offer.name}
      </p>
      {!props.testQuota && (
        <p>
          {t(
            'Locked prices {{from}} → {{to}} · {{remaining}} of {{total}} periods left, including this one',
            {
              from: yuan(d.from_price_cents),
              to: yuan(props.offer.price_cents),
              remaining: d.remaining_periods,
              total: props.offer.periods,
            }
          )}
        </p>
      )}
      <p>
        {t('Used {{used}} · Clear {{clear}} · Grant {{bonus}}', {
          used: formatPoints(d.used_points),
          clear: formatPoints(d.clear_points),
          bonus: formatPoints(d.bonus_points),
        })}
      </p>
      {!props.final && !props.testQuota && (
        <p className='text-muted-foreground'>
          {t(
            'The current unused balance will be cleared. The new grant depends on actual usage at payment.'
          )}
        </p>
      )}
      <p>{t('Period ends {{date}}', { date: canvasTime(d.period_end) })}</p>
      <p>
        {t('Membership expiry remains {{date}}', {
          date: canvasTime(d.expires_at),
        })}
      </p>
      {!props.testQuota && d.period_difference && (
        <p>
          {t('Difference per period')} · {formatCanvasYuan(d.period_difference)}
        </p>
      )}
      {!props.testQuota && (
        <details>
          <summary className='cursor-pointer text-sm font-medium'>
            {t('Difference allocation')}
          </summary>
          <div className='mt-2 space-y-1'>
            <p>
              {t('Period amounts in order')} ·{' '}
              {d.allocation_amounts?.map((value) => `¥${value}`).join(' / ') ??
                d.allocation_cents?.map(yuan).join(' / ')}
            </p>
            {d.subscription_cents > 0 && (
              <p>
                {t('Subscription adjustment')} · {yuan(d.subscription_cents)}
              </p>
            )}
            {d.bonus_points !== '0' && (
              <p>
                {t('New batch {{amount}} · {{unit}} per point', {
                  amount: props.unitRatio
                    ? formatCanvasYuan(props.unitRatio, 1, d.bonus_points)
                    : formatCanvasYuan(d.batch_amount),
                  unit: formatCanvasYuan(props.unitRatio ?? d.unit_price),
                })}
              </p>
            )}
          </div>
        </details>
      )}
    </div>
  )
}

// 根据本次报价展示续费承诺。即使档位有续费价，一次性订单也不会代扣。
function QuoteDetails(props: {
  quote: Quote
  member?: CanvasMembership
  testQuota: boolean
}) {
  const { t } = useTranslation()
  const q = props.quote
  const o = q.offer
  if (props.testQuota) {
    return (
      <div className='space-y-2 leading-relaxed wrap-anywhere'>
        <h3 className='text-base font-semibold'>{o.name}</h3>
        {o.kind === 'pack' ? (
          <p>
            {t('General top-up points')} · {formatPoints(o.total_points)} ·{' '}
            {validity(o)}
          </p>
        ) : (
          <p>
            {t('{{points}} points every 31 days', {
              points: formatPoints(o.period_points),
            })}
            {!o.upgrade && (
              <>
                {' · '}
                {t('{{periods}} grants · {{points}} points total', {
                  periods: o.periods,
                  points: formatPoints(o.total_points),
                })}
              </>
            )}
          </p>
        )}
        {q.upgrade_detail && (
          <UpgradeSummary
            detail={q.upgrade_detail}
            offer={o}
            member={props.member}
            testQuota
          />
        )}
      </div>
    )
  }
  const labels = {
    once: t('Recharge points'),
    year: t('Annual plan'),
    quarter: t('Quarterly plan'),
    month: t('Monthly plan'),
  }
  return (
    <>
      <div className='space-y-1 leading-relaxed [overflow-wrap:anywhere]'>
        <h3 className='text-base font-semibold'>
          {o.name} · {labels[o.cycle]}
        </h3>
        {o.kind === 'pack' ? (
          <>
            <p>
              {t('{{paid}} paid + {{bonus}} bonus', {
                paid: formatPoints(o.paid_points),
                bonus: formatPoints(o.bonus_points),
              })}{' '}
              · {validity(o)}
            </p>
            <p>
              {t('{{points}} points credited', {
                points: formatPoints(o.total_points),
              })}
            </p>
          </>
        ) : (
          <>
            <p>
              {t('Monthly equivalent {{price}}', {
                price: monthlyPrice(o),
              })}{' '}
              ·{' '}
              {t('{{points}} points every 31 days', {
                points: formatPoints(o.period_points),
              })}
            </p>
            {!o.upgrade && (
              <p>
                {t('{{periods}} grants · {{points}} points total', {
                  periods: o.periods,
                  points: formatPoints(o.total_points),
                })}
              </p>
            )}
          </>
        )}
        <p className='text-muted-foreground'>
          {q.auto_renew && o.renew_cents != null && o.cycle !== 'once'
            ? {
                year: t('From next year, {{price}} per year. Cancel anytime.', {
                  price: yuan(o.renew_cents),
                }),
                quarter: t(
                  'From next quarter, {{price}} per quarter. Cancel anytime.',
                  { price: yuan(o.renew_cents) }
                ),
                month: t(
                  'From next month, {{price}} per month. Cancel anytime.',
                  { price: yuan(o.renew_cents) }
                ),
              }[o.cycle]
            : t('This is a one-time payment. No future automatic charges.')}
        </p>
      </div>
      <dl className='[&>dt]:text-muted-foreground grid grid-cols-[1fr_auto] gap-2 border-y py-3 tabular-nums [&>dd]:text-right'>
        <dt>{t('Original price')}</dt>
        <dd>{yuan(o.original_cents)}</dd>
        <dt>{t('Discount')}</dt>
        <dd>{yuan(o.saving_cents)}</dd>
        <dt>{t('Offer price')}</dt>
        <dd>{yuan(o.price_cents)}</dd>
      </dl>
      {q.upgrade_detail && (
        <UpgradeSummary
          detail={q.upgrade_detail}
          unitRatio={q.upgrade_unit_ratio}
          offer={o}
          member={props.member}
        />
      )}
    </>
  )
}

// 每次打开都重新获取服务端报价，弹窗内不自动替换用户正在确认的价格。
export function PurchaseConfirm(props: Props) {
  const { t } = useTranslation()

  const [chosen, setChosen] = useState<string>()
  const query = useQuery({
    queryKey: ['canvas', props.uid, 'purchase', props.target, props.selection],
    queryFn: ({ signal }) =>
      shopPost<Quote>(
        'shop/quote',
        props.selection,
        undefined,
        signal,
        props.target
      ),
    retry: false,
    gcTime: 0,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })
  const q = query.data
  // 测试订单与普通零元订单分开，只有后台的服务端报价可以选择测试额度。
  const testQuota =
    !!props.target && q?.payable_cents === 0 && q.methods.includes('test')
  const methods =
    q?.payable_cents === 0 && !testQuota ? ['free'] : (q?.methods ?? [])
  const method = chosen ?? methods[0]
  const confirmLabel = testQuota ? t('Confirm grant') : t('Confirm payment')
  const valid =
    q &&
    q.currency === 'CNY' &&
    q.payable_cents >= 0 &&
    q.offer.purchasable &&
    q.offer.upgrade === !!q.upgrade_detail
  const checkout = () => {
    if (!valid || !method || !methods.includes(method) || props.busy) return
    props.onSubmit({
      id: q.offer.id,
      kind: q.offer.kind,
      cycle: q.offer.cycle,
      revision: q.revision,
      payable_cents: q.payable_cents,
      method,
    })
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !props.busy) props.onClose()
      }}
    >
      <DialogContent
        showCloseButton={!props.busy}
        className='flex max-h-[90dvh] flex-col overflow-hidden sm:max-w-md'
      >
        <DialogHeader className='shrink-0'>
          <DialogTitle>
            {t('Confirm order')} {props.username && ` · ${props.username}`}
          </DialogTitle>
          <DialogDescription>
            {testQuota
              ? t(
                  'These points will be credited as test quota. No payment is required.'
                )
              : t('Check the offer and payment method before continuing.')}
          </DialogDescription>
        </DialogHeader>
        <div className='-mx-1 min-h-0 space-y-4 overflow-y-auto px-1'>
          {query.isPending && <p role='status'>{t('Loading...')}</p>}
          {(query.isError || (q && !valid)) && (
            <p role='alert' className='text-destructive'>
              {t(
                'Unable to confirm this offer. Check current prices and any unsettled tasks before retrying.'
              )}
            </p>
          )}
          {valid && (
            <>
              <QuoteDetails
                quote={q}
                member={props.member}
                testQuota={testQuota}
              />
              {!testQuota && (
                <fieldset className='space-y-2' disabled={props.busy}>
                  <legend className='mb-2 font-medium'>
                    {t('Payment method')}
                  </legend>
                  {methods.length ? (
                    <div className='flex flex-wrap gap-2'>
                      {methods.map((m) => (
                        <label
                          key={m}
                          className='has-checked:border-primary flex min-h-10 max-w-full cursor-pointer items-center gap-2 rounded-lg border px-3 [overflow-wrap:anywhere]'
                        >
                          <input
                            type='radio'
                            name='payment-method'
                            value={m}
                            checked={m === method}
                            onChange={() => setChosen(m)}
                          />
                          <MethodLabel method={m} />
                        </label>
                      ))}
                    </div>
                  ) : (
                    <p role='status' className='text-muted-foreground'>
                      {t('No payment method is currently available.')}
                    </p>
                  )}
                </fieldset>
              )}
            </>
          )}
        </div>
        {props.error && (
          <p role='alert' className='text-destructive'>
            {props.error}
          </p>
        )}
        <DialogFooter className='shrink-0 flex-row flex-wrap items-center justify-end'>
          {valid && !testQuota && (
            <div className='me-auto flex flex-wrap items-baseline gap-x-2 font-medium'>
              <span>
                {q.offer.upgrade ? t('Upgrade amount due') : t('Amount due')}
              </span>
              <strong className='text-xl tabular-nums'>
                {yuan(q.payable_cents)}
              </strong>
            </div>
          )}
          <Button
            variant='outline'
            disabled={props.busy}
            onClick={props.onClose}
          >
            {t('Cancel')}
          </Button>
          <Button
            className='h-auto min-h-9 whitespace-normal'
            disabled={
              !valid ||
              !method ||
              !methods.includes(method) ||
              props.busy ||
              query.isFetching
            }
            onClick={checkout}
          >
            {props.busy ? t('Processing...') : confirmLabel}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
