import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

import { type Row, useOperation, write } from './lib/api'

const base = '/api/operation/billing/'
type Order = {
  ID: string
  Status: string
  UserID: number
  Model: string
  Points: number
  Free: boolean
  Promotion: boolean
  InputTokens: number
  OutputTokens: number
  Member: { Data: { Rate: number; Level: string } }
  Service: string
  Upstream: string
  Estimated: number
  Actual: number | null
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
      PromoPrice: number
      PromoInputPrice: number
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
  tab: string
  role: number
  uid: number
  refresh: () => Promise<void>
}) {
  const { t } = useTranslation()
  const [filters, search] = useState('')
  const [page, go] = useState(1)
  const costs = p.tab === 'costs'
  const q = useOperation<Orders | Row[]>(
    `${base + p.tab}?page=${page}&${filters}`,
    p.uid
  )
  if (q.error) return <p role='alert'>{t('Records unavailable')}</p>
  if (!q.data) return <p>{t('Loading...')}</p>
  if (costs && Array.isArray(q.data)) {
    return (
      <div className='space-y-3'>
        <p>{t('Costs are estimates in CNY cents unless confirmed.')}</p>
        {q.data.map((r) => (
          <div
            className='bg-card flex flex-wrap gap-4 rounded-xl border p-4'
            key={JSON.stringify([r.Day, r.Service, r.Model])}
          >
            {Object.entries(r).map(([k, v]) => (
              <div key={k}>
                <small>{t(`Billing ${k}`)}</small>
                <p>{String(v ?? t('Unknown'))}</p>
              </div>
            ))}
          </div>
        ))}
        {!q.data.length && t('No records')}
      </div>
    )
  }
  const data = q.data as Orders
  async function decide(order: Order, action: string) {
    const id = order.ID
    let input: number | undefined
    let output: number | undefined
    if (action === 'settle' && order.Terms.Data.Unit === 'token') {
      input = Number(window.prompt(t('Verified input tokens')))
      output = Number(window.prompt(t('Verified output tokens')))
      if (
        !Number.isSafeInteger(input) ||
        !Number.isSafeInteger(output) ||
        input < 1 ||
        output < 1 ||
        input > order.Terms.Data.InputLimit ||
        output > order.Quantity
      ) {
        toast.error(t('Check the verified token counts.'))
        return
      }
    }
    const actual =
      action === 'cost' ? window.prompt(t('Billing Actual')) : undefined
    if (action === 'cost' && (!actual || !/^\d+$/.test(actual))) return
    const evidence = window.prompt(t('Evidence reference'))
    const reason = window.prompt(t('Reason'))
    if (
      !evidence ||
      !reason ||
      !window.confirm(
        `${t(`Billing ${action}`)} #${id} ${reason} ${actual ?? ''} ${input ?? ''} ${output ?? ''}`
      )
    ) {
      return
    }
    try {
      await write(base + action, {
        ID: id,
        Reason: reason,
        Confirm: true,
        Evidence: evidence,
        InputTokens: input,
        OutputTokens: output,
        Actual: actual ? Number(actual) : undefined,
      })
      await p.refresh()
      toast.success(t('Saved'))
    } catch {
      toast.error(t('Check the latest status before retrying.'))
    }
  }
  return (
    <div className='space-y-3'>
      <form
        className='grid grid-cols-2 gap-2 md:grid-cols-4'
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
          'mode',
          'task',
          'upstream',
          'status',
          'from',
          'until',
        ].map((k) => (
          <label key={k} className='text-xs'>
            {k === 'business' ? t('Billing Business') : t(`Billing ${k}`)}
            {k === 'business' ? (
              <select
                name={k}
                className='bg-background h-9 w-full rounded-md border px-3'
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
            {o.Terms.Data.Business} {o.Terms.Data.CanvasMode} ·{' '}
            {o.Terms.Data.Code} v{o.Terms.Data.Revision} · {o.Terms.Data.Spec} ·{' '}
            {o.Quantity} ·{' '}
            {o.Promotion ? o.Terms.Data.PromoPrice : o.Terms.Data.Price} /{' '}
            {t(`Billing ${o.Terms.Data.Unit}`)}
          </p>
          <p>
            {o.Free && <strong>{t('Free trial')} · </strong>}
            {o.Promotion && <strong>{t('Promotional price')} · </strong>}
            {o.Member?.Data?.Level && (
              <span>
                {o.Member.Data.Level} · {o.Member.Data.Rate}/10000 ·{' '}
              </span>
            )}
            {t('Billing Points')} {o.Points} · {t('Billing Settled')}{' '}
            {o.Settled} · {t('Billing Returned')} {o.Returned} ·{' '}
            {t('Billing Estimated')} {o.Estimated} · {t('Billing Actual')}{' '}
            {o.Actual ?? t('Unknown')}
          </p>
          {o.Terms.Data.Unit === 'token' && (
            <p>
              {t('Billing InputPrice')}{' '}
              {o.Promotion
                ? o.Terms.Data.PromoInputPrice
                : o.Terms.Data.InputPrice}{' '}
              · {t('Input and output tokens')}{' '}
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
            {p.role === 100 &&
              o.Actual === null &&
              ['settled', 'refunded'].includes(o.Status) && (
                <Button onClick={() => void decide(o, 'cost')}>
                  {t('Billing cost')}
                </Button>
              )}
            {p.role >= 10 &&
              ['review', 'unknown'].includes(o.Status) &&
              [
                'refund',
                'settle',
                ...(o.Status === 'review' && o.Upstream ? ['query'] : []),
              ].map((a) => (
                <Button key={a} onClick={() => void decide(o, a)}>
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
