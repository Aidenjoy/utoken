import { useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useBillingCatalog } from '@/features/model-services/use-billing-catalog'
import { useRewards, type Wallet } from '@/features/rewards/api'
import { Consumption } from '@/features/rewards/Consumption'
import { api } from '@/lib/api'

type Quote = {
  Points: number
  Quote: string
  Model: string
  Spec: string
  Quantity: number
  Unit: string
}

// Explicit platform mode lives beside original projects. No failed quote falls through to a user key.
export function PointStudio() {
  const { t } = useTranslation()
  const client = useQueryClient()
  const { data: wallet } = useRewards<Wallet>('wallet')
  const [open, setOpen] = useState(false)
  const [code, pick] = useState('')
  const [busy, lock] = useState(false)
  const [sent, mark] = useState(false)
  const [message, show] = useState('')
  const key = useRef('')
  const catalog = useBillingCatalog()
  const entries =
    catalog.data?.Offers?.filter((x) => x.Business === 'director') ?? []
  const offer = code ? entries.find((x) => x.Code === code) : entries[0]
  async function submit(form: HTMLFormElement) {
    if (!offer || busy) return
    lock(true)
    show('')
    const fd = new FormData(form)
    if (!key.current) key.current = crypto.randomUUID()
    const request = {
      Business: 'director',
      Mode: 'points',
      Code: offer.Code,
      Prompt: fd.get('Prompt'),
      Quantity: Number(fd.get('Quantity')),
      RequestID: key.current,
    }
    const options = {
      headers: { 'X-Operation': '1' },
      timeout: 12000,
      skipBusinessError: true,
    }
    try {
      const { data } = await api.post('/api/billing/quote', request, options)
      if (!data.success) {
        show(data.message)
        return
      }
      const q: Quote = data.data
      if (
        !window.confirm(
          [
            t('Confirm platform points'),
            offer.Code,
            q.Model,
            q.Spec,
            `${t('Billing Quantity')} ${q.Quantity}`,
            `${t('Quoted points')} ${q.Points} · ${t(`Billing ${q.Unit}`)}`,
          ].join('\n')
        )
      ) {
        return
      }
      const res = await api.post(
        '/api/billing/submit',
        { ...request, Quote: q.Quote },
        options
      )
      if (!res.data.success) {
        show(res.data.message)
        return
      }
      key.current = ''
      mark(true)
      toast.success(t('Order received'))
    } catch {
      mark(true)
      show(t('Check the latest status before retrying.'))
    } finally {
      lock(false)
      await client.invalidateQueries({ queryKey: ['rewards'] })
    }
  }
  if (!catalog.data || (entries.length === 0 && !sent && !message)) return null
  return (
    <section className='bg-muted/30 mb-5 space-y-3 rounded-xl border p-4 text-sm'>
      <div className='flex flex-wrap items-center gap-3'>
        <strong>{t('Point studio')}</strong>
        <Button
          type='button'
          variant='outline'
          aria-expanded={open}
          disabled={busy || entries.length === 0}
          onClick={() => {
            setOpen(!open)
            pick('')
          }}
        >
          {t('Billing points')}
        </Button>
        <span>
          {t('Available points')} {wallet?.Balance ?? '—'} ·{' '}
          {t('Frozen points')} {wallet?.Frozen ?? '—'}
        </span>
        <Link
          className='ms-auto underline'
          to='/rewards'
          search={{ tab: 'orders' }}
        >
          {t('My orders')}
        </Link>
      </div>
      <p className='text-muted-foreground'>
        {t(
          'Project workflows use your original key. Only this form spends points.'
        )}
      </p>
      {open &&
        (!offer ? (
          <p>{t('No points model available')}</p>
        ) : (
          <form
            key={offer.Code}
            onSubmit={(e) => {
              e.preventDefault()
              void submit(e.currentTarget)
            }}
            onChange={() => {
              key.current = ''
              show('')
            }}
            className='space-y-3'
          >
            <fieldset
              disabled={busy}
              className='flex flex-wrap items-end gap-3'
            >
              <label>
                {t('Billing Model')}
                <select
                  aria-label={t('Billing Model')}
                  className='bg-background block h-9 w-full rounded-lg border px-2'
                  value={offer.Code}
                  onChange={(e) => pick(e.target.value)}
                >
                  {entries.map((x) => (
                    <option key={x.Code} value={x.Code}>
                      {x.Service} · {x.Model} · {x.Spec} · {x.Code}
                    </option>
                  ))}
                </select>
              </label>
              <label>
                {t('Billing Quantity')}
                <Input
                  name='Quantity'
                  type='number'
                  min={1}
                  max={offer.Maximum}
                  readOnly={offer.Unit === 'package'}
                  required
                  defaultValue={offer.Unit === 'package' ? offer.Maximum : 1}
                />
              </label>
              <label className='min-w-48 flex-1'>
                {t('Creation prompt')}
                <Input name='Prompt' maxLength={4000} required />
              </label>
              <Button type='submit'>{t('Get quote')}</Button>
            </fieldset>
            <p>
              {t('Billing points')} · {offer.Price} /{' '}
              {t(`Billing ${offer.Unit}`)} · {t('Billing Minimum')}{' '}
              {offer.Minimum}
            </p>
          </form>
        ))}
      {message && <p role='alert'>{message}</p>}
      {sent && <Consumption compact />}
    </section>
  )
}
