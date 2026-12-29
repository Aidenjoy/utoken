import { ChevronLeft, ChevronRight, ReceiptText, Search } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'

import { type Row, useOperation, write } from './lib/api'
import { billingSpec, orderIssue } from './lib/billing-labels'
import {
  auditAction,
  auditReason,
  fieldValue,
  operationUsername,
} from './lib/review'
import { selectClass } from './lib/schema'
import { RecordDetails } from './RecordDetails'
import { useOperationConfirm } from './use-operation-confirm'

const base = '/api/operation/billing/'
type Order = {
  ID: string
  Status: string
  UserID: number
  Model: string
  Capability: string
  Points: number
  InputTokens: number
  OutputTokens: number
  Service: string
  Upstream: string
  Settled: number
  Returned: number
  Issue: string
  CredentialVersion: number
  Quantity: number
  Terms: {
    Data: {
      Unit: string
      Business: string
      CanvasMode: string
      InputLimit: number
      InputPrice: number
      Price: number
      Revision: number
      Spec: string
      Code: string
    }
  }
}
// 管理订单及其操作日志共享当页用户名，提交决策仍只使用订单编号。
type Orders = {
  Rows: Order[]
  Total: number
  Logs: Row[]
  Audit: Row[]
  Usernames?: Record<string, string>
}

// 订单按用户名筛选，复核时显示同一份用户名，实际结算仍须后端校验订单状态。
export function BillingOrders(p: {
  role: number
  uid: number
  refresh: () => Promise<void>
}) {
  const { t } = useTranslation()
  const { confirm, dialog } = useOperationConfirm()
  const [busy, setBusy] = useState(false)
  const [filters, search] = useState('')
  const [page, go] = useState(1)
  const q = useOperation<Orders>(`${base}orders?page=${page}&${filters}`, p.uid)
  const data = q.data
  const filterLabels: Record<string, string> = {
    username: t('Username'),
    business: t('Billing Business'),
  }
  // 重查或从缓存切换到订单详情时，表单回显当前结果对应的本地时间与筛选条件。
  const criteria = new URLSearchParams(filters)
  for (const name of ['from', 'until']) {
    const value = criteria.get(name)
    if (!value) continue
    const date = new Date(Number(value) * 1000)
    if (!Number.isFinite(date.getTime())) continue
    const local = new Date(date.getTime() - date.getTimezoneOffset() * 60000)
    criteria.set(name, local.toISOString().slice(0, 16))
  }
  // 核对订单和上游凭证后提交。按 Token 结算时，用该订单的冻结上限校验实际用量。
  async function decide(order: Order, action: string) {
    if (busy) return
    const tokens = action === 'settle' && order.Terms.Data.Unit === 'token'
    const tokenFields = tokens
      ? [
          {
            name: 'InputTokens',
            label: `${t('Verified input tokens')} (1–${order.Terms.Data.InputLimit})`,
            type: 'number' as const,
            min: 1,
            max: order.Terms.Data.InputLimit,
          },
          {
            name: 'OutputTokens',
            label: `${t('Verified output tokens')} (1–${order.Quantity})`,
            type: 'number' as const,
            min: 1,
            max: order.Quantity,
          },
        ]
      : []
    let title = t('Resume order tracking')
    if (action === 'refund') title = t('Refund order')
    if (action === 'settle') title = t('Settle order')
    const form = await confirm({
      title,
      confirmLabel: t(`Billing ${action}`),
      destructive: action !== 'query',
      rows: [
        { label: t('Order number'), value: order.ID },
        {
          label: t('Username'),
          value: operationUsername(order.UserID, data?.Usernames),
        },
        { label: t('Model'), value: order.Model },
        { label: t('Billing Points'), value: order.Points },
      ],
      fields: [
        ...tokenFields,
        {
          name: 'Evidence',
          label: t('Evidence reference'),
          pattern: '^[a-zA-Z0-9_-]{1,60}$',
          patternMessage: t(
            'Use 1–60 letters, digits, underscores or hyphens.'
          ),
        },
      ],
    })
    if (!form) return
    setBusy(true)
    try {
      await write(base + action, {
        ID: order.ID,
        Confirm: true,
        Evidence: form.get('Evidence'),
        InputTokens: tokens ? Number(form.get('InputTokens')) : undefined,
        OutputTokens: tokens ? Number(form.get('OutputTokens')) : undefined,
      })
      await p.refresh()
      toast.success(t('Saved'))
    } catch {
      toast.error(t('Check the latest status before retrying.'))
    } finally {
      setBusy(false)
    }
  }
  return (
    <div className='@container space-y-4 wrap-anywhere'>
      {dialog}
      <form
        key={filters}
        className='bg-card grid grid-cols-2 items-end gap-3 rounded-xl border p-4 sm:p-5 @3xl:grid-cols-12'
        onSubmit={(e) => {
          e.preventDefault()
          const params = new URLSearchParams()
          for (const [k, v] of new FormData(e.currentTarget).entries()) {
            if (v) {
              params.set(
                k,
                ['from', 'until'].includes(k)
                  ? String(new Date(String(v)).getTime() / 1000)
                  : String(v)
              )
            }
          }
          go(1)
          search(params.toString())
        }}
      >
        {[
          'username',
          'id',
          'upstream',
          'business',
          'model',
          'service',
          'status',
          'from',
          'until',
        ].map((k) => (
          <label
            key={k}
            className={cn(
              'grid min-w-0 gap-1.5 text-sm font-medium',
              ['from', 'until', 'upstream'].includes(k) && 'col-span-2',
              ['business', 'model', 'service', 'status'].includes(k)
                ? '@3xl:col-span-3'
                : '@3xl:col-span-4'
            )}
          >
            {filterLabels[k] ?? t(`Billing ${k}`)}
            {k === 'business' ? (
              <select
                name={k}
                defaultValue={criteria.get(k) ?? ''}
                className={selectClass}
              >
                <option value=''>{t('All')}</option>
                {['director', 'workbench', 'canvas'].map((v) => (
                  <option key={v} value={v}>
                    {t(`Billing ${v}`)}
                  </option>
                ))}
              </select>
            ) : (
              <Input
                className='h-9 font-normal'
                defaultValue={criteria.get(k) ?? ''}
                name={k}
                type={['from', 'until'].includes(k) ? 'datetime-local' : 'text'}
              />
            )}
          </label>
        ))}
        <div className='col-span-2 flex flex-wrap items-center justify-end gap-2 @3xl:col-span-4 @3xl:min-h-9'>
          <Button
            type='reset'
            variant='outline'
            onClick={() => {
              go(1)
              search('')
            }}
          >
            {t('Reset')}
          </Button>
          <Button type='submit'>
            <Search aria-hidden />
            {t('Search')}
          </Button>
        </div>
      </form>
      {q.error && (
        <p className='text-destructive text-sm' role='alert'>
          {t('Records unavailable')}
        </p>
      )}
      {q.isLoading && (
        <p className='text-muted-foreground text-sm' role='status'>
          {t('Loading...')}
        </p>
      )}
      {data && !q.error && (
        <section className='bg-card divide-y rounded-xl border text-sm'>
          <h2 className='flex flex-wrap items-baseline gap-2 px-4 py-3 font-semibold sm:px-5'>
            {t('Ops orders')}{' '}
            <span className='text-muted-foreground text-xs font-normal tabular-nums'>
              {t('{{count}} items', { count: data.Total })}
            </span>
          </h2>
          {data.Rows.map((o) => (
            <article
              key={o.ID}
              className='grid min-w-0 items-center gap-3 p-4 sm:px-5 @3xl:grid-cols-[minmax(0,1fr)_minmax(17rem,40%)]'
            >
              <div className='min-w-0 space-y-1.5'>
                <div className='flex flex-wrap items-center gap-2'>
                  <strong className='font-semibold'>{o.Model}</strong>
                  <span
                    className={cn(
                      'rounded-md px-2 py-0.5 text-xs font-medium',
                      ['review', 'unknown'].includes(o.Status)
                        ? 'bg-warning/15'
                        : 'bg-muted'
                    )}
                  >
                    {t(`Order ${o.Status}`)}
                  </span>
                  <span className='text-muted-foreground text-xs tabular-nums select-all'>
                    #{o.ID}
                  </span>
                </div>
                <p>
                  {t('Username')} {operationUsername(o.UserID, data.Usernames)}{' '}
                  · {o.Service} v{o.CredentialVersion}
                  {o.Upstream && <> · {o.Upstream}</>}
                </p>
                <p className='text-muted-foreground text-xs leading-5'>
                  {t(`Billing ${o.Terms.Data.Business}`)}
                  {o.Terms.Data.CanvasMode && (
                    <>
                      {' '}
                      ·{' '}
                      {t(`Billing ${o.Terms.Data.CanvasMode}`, {
                        defaultValue: o.Terms.Data.CanvasMode,
                      })}
                    </>
                  )}{' '}
                  · {o.Terms.Data.Code} v{o.Terms.Data.Revision} ·{' '}
                  {billingSpec(o.Capability, o.Terms.Data.Spec)} · {o.Quantity}{' '}
                  · {o.Terms.Data.Price} / {t(`Billing ${o.Terms.Data.Unit}`)}
                </p>
                {o.Terms.Data.Unit === 'token' && (
                  <p className='text-muted-foreground text-xs leading-5'>
                    {t('Billing InputPrice')} {o.Terms.Data.InputPrice} ·{' '}
                    {t('Input and output tokens')}{' '}
                    {o.InputTokens > 0 ? o.InputTokens : t('Unknown')} /{' '}
                    {o.OutputTokens > 0 ? o.OutputTokens : t('Unknown')}
                  </p>
                )}
                {o.Issue && (
                  <p className='text-destructive text-sm'>
                    {orderIssue(o.Issue)}
                  </p>
                )}
              </div>
              <div className='space-y-3'>
                <dl className='grid grid-cols-3 gap-2 @3xl:text-end'>
                  {(['Points', 'Settled', 'Returned'] as const).map((field) => (
                    <div key={field}>
                      <dt className='text-muted-foreground text-xs'>
                        {t(`Billing ${field}`)}
                      </dt>
                      <dd className='mt-1 font-semibold tabular-nums'>
                        {o[field]}
                      </dd>
                    </div>
                  ))}
                </dl>
                <div className='flex flex-wrap justify-end gap-2'>
                  <Button
                    variant='outline'
                    onClick={() => {
                      go(1)
                      search(`id=${o.ID}`)
                    }}
                  >
                    {t('Details')}
                  </Button>
                  {p.role >= 10 &&
                    ['review', 'unknown'].includes(o.Status) &&
                    [
                      'refund',
                      'settle',
                      ...(o.Status === 'review' && o.Upstream ? ['query'] : []),
                    ].map((a) => (
                      <Button
                        key={a}
                        disabled={busy}
                        variant={a === 'refund' ? 'destructive' : 'outline'}
                        onClick={() => void decide(o, a)}
                      >
                        {t(`Billing ${a}`)}
                      </Button>
                    ))}
                </div>
              </div>
            </article>
          ))}
          {data.Logs?.map((l) => (
            <p key={String(l.ID)} className='px-4 py-3 text-sm sm:px-5'>
              {fieldValue('CreateTime', l.CreateTime)} ·{' '}
              {t(`Order ${l.Status}`)}
              {l.Issue ? ` · ${orderIssue(String(l.Issue))}` : null}
            </p>
          ))}
          {data.Audit?.map((a) => (
            <div
              key={String(a.ID)}
              className='flex flex-wrap items-center gap-2 px-4 py-3 text-sm sm:px-5'
            >
              <span>
                {operationUsername(a.ActorID, data.Usernames)} ·{' '}
                {auditAction(String(a.Action))}
                {a.Reason ? ` · ${auditReason(a)}` : null}
              </span>
              <RecordDetails audit row={a} names={data.Usernames} />
            </div>
          ))}
          {!data.Rows.length && (
            <p
              className='text-muted-foreground flex flex-col items-center gap-2 py-12'
              role='status'
            >
              <ReceiptText aria-hidden className='size-6' />
              {t('No records')}
            </p>
          )}
          {(data.Total > 30 || page > 1) && (
            <div className='flex flex-wrap items-center justify-end gap-3 px-4 py-3 tabular-nums sm:px-5'>
              <Button
                variant='outline'
                disabled={page === 1}
                onClick={() => go(page - 1)}
              >
                <ChevronLeft aria-hidden />
                {t('Previous')}
              </Button>
              <span>
                {page} / {Math.max(1, Math.ceil(data.Total / 30))}
              </span>
              <Button
                variant='outline'
                disabled={page * 30 >= data.Total}
                onClick={() => go(page + 1)}
              >
                {t('Next')}
                <ChevronRight aria-hidden />
              </Button>
            </div>
          )}
        </section>
      )}
    </div>
  )
}
