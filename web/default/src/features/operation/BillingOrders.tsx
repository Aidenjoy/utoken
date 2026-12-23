import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'

import { type Row, useOperation, write } from './lib/api'
import { useOperationConfirm } from './use-operation-confirm'

const base = '/api/operation/billing/'
type Order = {
  ID: string
  Status: string
  UserID: number
  Model: string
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
type Orders = { Rows: Order[]; Total: number; Logs: Row[]; Audit: Row[] }

// BillingOrders keeps irreversible decisions behind a second confirmation and a server-side state check.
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
  if (q.error) return <p role='alert'>{t('Records unavailable')}</p>
  if (!q.data) return <p>{t('Loading...')}</p>
  const data = q.data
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
        { label: t('Billing user'), value: order.UserID },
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
        { name: 'Reason', label: t('Reason'), type: 'textarea' },
      ],
    })
    if (!form) return
    setBusy(true)
    try {
      await write(base + action, {
        ID: order.ID,
        Reason: form.get('Reason'),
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
    <div className='space-y-3 wrap-anywhere'>
      {dialog}
      <form
        className='grid grid-cols-2 items-end gap-3 md:grid-cols-4'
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
          'user',
          'id',
          'business',
          'model',
          'service',
          'upstream',
          'status',
          'from',
          'until',
        ].map((k) => (
          <label
            key={k}
            className={cn(
              'min-w-0 space-y-1 text-sm',
              ['from', 'until'].includes(k) && 'col-span-2 xl:col-span-1'
            )}
          >
            {k === 'business' ? t('Billing Business') : t(`Billing ${k}`)}
            {k === 'business' ? (
              <select
                name={k}
                className='bg-background h-8 w-full rounded-lg border px-2.5'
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
                name={k}
                type={['from', 'until'].includes(k) ? 'datetime-local' : 'text'}
              />
            )}
          </label>
        ))}
        <Button type='submit' className='self-end'>
          {t('Search')}
        </Button>
      </form>
      {data.Rows.map((o) => (
        <article
          key={o.ID}
          className='bg-card space-y-2 rounded-xl border p-4 text-sm'
        >
          <strong>
            #{o.ID} · {o.Model} · {t(`Order ${o.Status}`)}
          </strong>
          <p>
            {t('Billing user')} {o.UserID} · {o.Service} v{o.CredentialVersion}{' '}
            · {o.Upstream} · {o.Issue}
          </p>
          <p>
            {t(`Billing ${o.Terms.Data.Business}`)} {o.Terms.Data.CanvasMode} ·{' '}
            {o.Terms.Data.Code} v{o.Terms.Data.Revision} · {o.Terms.Data.Spec} ·{' '}
            {o.Quantity} · {o.Terms.Data.Price} /{' '}
            {t(`Billing ${o.Terms.Data.Unit}`)}
          </p>
          <p>
            {t('Billing Points')} {o.Points} · {t('Billing Settled')}{' '}
            {o.Settled} · {t('Billing Returned')} {o.Returned}
          </p>
          {o.Terms.Data.Unit === 'token' && (
            <p>
              {t('Billing InputPrice')} {o.Terms.Data.InputPrice} ·{' '}
              {t('Input and output tokens')}{' '}
              {o.InputTokens > 0 ? o.InputTokens : t('Unknown')} /{' '}
              {o.OutputTokens > 0 ? o.OutputTokens : t('Unknown')}
            </p>
          )}
          <div className='flex flex-wrap gap-2'>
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
        </article>
      ))}
      {data.Logs?.map((l) => (
        <p key={String(l.ID)}>
          {String(l.CreateTime)} · {t(`Order ${l.Status}`)} · {String(l.Issue)}
        </p>
      ))}
      {data.Audit?.map((a) => (
        <p key={String(a.ID)}>
          {String(a.ActorID)} · {String(a.Action)} · {String(a.Reason)} ·{' '}
          {String(a.Current)}
        </p>
      ))}
      {!data.Rows.length && t('No records')}
      <div className='flex gap-2'>
        <Button disabled={page === 1} onClick={() => go(page - 1)}>
          {t('Previous')}
        </Button>
        <Button disabled={page * 30 >= data.Total} onClick={() => go(page + 1)}>
          {t('Next')}
        </Button>
      </div>
    </div>
  )
}
