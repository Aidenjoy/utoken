import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { api } from '@/lib/api'
import { buildImageSize } from '@/lib/image-size'

import { BillingOrders } from './BillingOrders'
import { selectClass } from './Editor'
import { type Row, useOperation, write } from './lib/api'

const base = '/api/operation/billing/'
type Props = {
  tab: string
  role: number
  uid: number
  refresh: () => Promise<void>
}
type Entry = Row & {
  ID: string
  Code: string
  Revision: number
  Models?: { Data: string[] }
  Status: string
  Model?: string
  Service?: string
}
const serviceFields = [
  'Code',
  'Name',
  'Account',
  'BaseURL',
  'Key',
  'Models',
  'Rate',
  'DailyCost',
  'Jobs',
  'Status',
]
const priceFields = [
  'Code',
  'Service',
  'Model',
  'Business',
  'Capability',
  'Spec',
  'Unit',
  'Price',
  'Minimum',
  'Maximum',
  'Cost',
  'DailyCost',
  'Jobs',
  'Effective',
  'MemberOnly',
  'Status',
]
const policyFields = [
  'Enabled',
  'Legacy',
  'Image',
  'Video',
  'Director',
  'Workbench',
  'Default',
  'Users',
  'BlockedModels',
  'BlockedLegacy',
  'DailyCost',
  'DailyPoints',
  'MaxPoints',
  'UserPoints',
  'UserJobs',
]
const switches = new Set([
  'MemberOnly',
  'Enabled',
  'Legacy',
  'Image',
  'Video',
  'Director',
  'Workbench',
])
const numbers = new Set([
  'Rate',
  'DailyCost',
  'Jobs',
  'Price',
  'Minimum',
  'Maximum',
  'Cost',
  'Effective',
  'DailyPoints',
  'MaxPoints',
  'UserPoints',
  'UserJobs',
])
const choices: Record<string, string[]> = {
  Status: ['off', 'on'],
  Business: ['director', 'workbench'],
  Capability: ['image', 'video'],
  Spec: [
    '1024x1024',
    '1024x1536',
    '1536x1024',
    '480p',
    '720p',
    '1080p',
    ...new Set(
      ['2K', '4K'].flatMap((size) =>
        [
          '1:1',
          '3:4',
          '4:3',
          '16:9',
          '9:16',
          '3:2',
          '2:3',
          '4:5',
          '5:4',
          '21:9',
        ].map((ratio) => buildImageSize(size, ratio))
      )
    ),
  ],
  Unit: ['call', 'image', 'second', 'package'],
  Default: ['legacy', 'points'],
}

// Billing loads only the current console section. Orders and costs have separate read projections.
export function Billing(p: Props) {
  if (p.tab === 'orders' || p.tab === 'costs') return <BillingOrders {...p} />
  return <Configuration {...p} />
}

// Configuration never stores the secret in component state, mutation cache or confirmation text.
function Configuration({ tab, role, uid, refresh }: Props) {
  const { t } = useTranslation()
  const policy = tab === 'policy'
  const services = tab === 'service'
  const list = useOperation<Entry[]>(
    base + (policy ? 'settings' : tab + 's'),
    uid
  )
  const directory = useOperation<Entry[]>(`${base}services`, uid)
  const [edit, setEdit] = useState<Entry>()
  const [busy, setBusy] = useState(false)
  const [info, show] = useState('')
  const [service, pick] = useState('')
  if (list.error || directory.error) {
    return <p role='alert'>{t('Records unavailable')}</p>
  }
  if (!list.data || !directory.data) return <p>{t('Loading...')}</p>
  const rows = Array.isArray(list.data) ? list.data : []
  const settings = list.data as unknown as {
    Policy: { Data: Row }
    Revision: number
  }
  const values: Row = policy ? settings.Policy.Data : (edit ?? {})
  const codes = [...new Set(directory.data.map((s) => s.Code))]
  const models =
    directory.data.find((s) => s.Code === (service || codes[0]))?.Models
      ?.Data ?? []
  const options = { ...choices, Service: codes, Model: models } as Record<
    string,
    string[]
  >
  let fields = priceFields
  if (policy) fields = policyFields
  if (services) fields = serviceFields
  const canEdit = role === 100 || (!services && role >= 10)
  // Price preview and publication use the same server validator.
  async function submit(form: HTMLFormElement, preview: boolean) {
    const fd = new FormData(form)
    const row: Row = {}
    for (const k of fields) {
      const v = String(fd.get(k) ?? '').trim()
      if (k === 'Key') continue
      if (numbers.has(k)) row[k] = Number(v)
      else if (switches.has(k)) row[k] = fd.has(k)
      else if (
        ['Users', 'Models', 'BlockedLegacy', 'BlockedModels'].includes(k)
      ) {
        const items = v
          .split(/[,，]/)
          .map((x) => x.trim())
          .filter(Boolean)
        if (k === 'Models') row[k] = { Data: items }
        else row[k] = k === 'Users' ? items.map(Number) : items
      } else row[k] = v
    }
    setBusy(true)
    try {
      if (preview) {
        const data = await write(`${base}preview`, {
          Price: row,
          Quantity: Number(fd.get('Quantity')),
        })
        show(`${t('Preview points and cost')} ${data.Points} / ${data.Cost}`)
        return
      }
      if (!window.confirm(t('Confirm this operation?'))) return
      const key = String(fd.get('Key') ?? '')
      if (services) {
        ;(form.elements.namedItem('Key') as HTMLInputElement).value = ''
      }
      const { data } = await api.post(
        base + tab,
        {
          [tab.charAt(0).toUpperCase() + tab.slice(1)]: row,
          Key: key,
          Reason: fd.get('Reason'),
          Confirm: true,
          RequestID: crypto.randomUUID(),
          Revision: policy ? settings.Revision : (edit?.Revision ?? 0),
        },
        { headers: { 'X-Operation': '1' } }
      )
      if (!data.success) {
        toast.error(data.message)
        return
      }
      form.reset()
      setEdit(undefined)
      pick('')
      show('')
      await refresh()
      toast.success(t('Saved'))
    } catch {
      toast.error(t('Check the latest status before retrying.'))
    } finally {
      setBusy(false)
    }
  }
  return (
    <section className='space-y-4'>
      {services && <p>{t('Only verified platform accounts are permitted.')}</p>}
      {tab === 'price' && (
        <p>
          {t(
            'CNY cents per image or second. Check creation rewards before publishing.'
          )}
        </p>
      )}
      {canEdit && (
        <form
          key={policy ? settings.Revision : (edit?.ID ?? 'new')}
          className='bg-card grid gap-4 rounded-xl border p-5 sm:grid-cols-2 lg:grid-cols-3'
          onSubmit={(e) => {
            e.preventDefault()
            void submit(e.currentTarget, false)
          }}
        >
          {fields.map((k) => {
            let value = values[k]
            if (k === 'Models') value = edit?.Models?.Data
            if (Array.isArray(value)) value = value.join(',')
            const label = t(`Billing ${k}`)
            if (switches.has(k)) {
              return (
                <label key={k} className='flex items-center gap-2'>
                  <input
                    name={k}
                    type='checkbox'
                    defaultChecked={Boolean(value)}
                  />
                  {label}
                </label>
              )
            }
            let type = 'text'
            if (numbers.has(k)) type = 'number'
            if (k === 'Key') type = 'password'
            return (
              <label key={k} className='space-y-1 text-sm'>
                {label}
                {options[k] ? (
                  <select
                    className={selectClass}
                    name={k}
                    key={k === 'Model' ? service : k}
                    required
                    defaultValue={String(value ?? options[k][0] ?? '')}
                    onChange={(e) => {
                      if (k === 'Service') pick(e.target.value)
                    }}
                  >
                    {options[k].map((x) => (
                      <option key={x} value={x}>
                        {choices[k] && k !== 'Spec' ? t(`Billing ${x}`) : x}
                      </option>
                    ))}
                  </select>
                ) : (
                  <Input
                    autoComplete='off'
                    type={type}
                    min={0}
                    name={k}
                    defaultValue={String(value ?? '')}
                    readOnly={k === 'Code' && !!edit}
                    required={
                      ![
                        'Users',
                        'BlockedModels',
                        'BlockedLegacy',
                        'Rate',
                        'Minimum',
                        'Effective',
                      ].includes(k) && !(k === 'Key' && edit)
                    }
                  />
                )}
              </label>
            )
          })}
          {tab === 'price' && (
            <label>
              {t('Billing Quantity')}
              <Input name='Quantity' type='number' defaultValue={1} min={1} />
            </label>
          )}
          <label>
            {t('Reason')}
            <Input name='Reason' required />
          </label>
          <div className='flex flex-wrap items-end gap-2'>
            {tab === 'price' && (
              <Button
                disabled={busy}
                variant='outline'
                type='button'
                onClick={(e) => {
                  if (e.currentTarget.form) {
                    void submit(e.currentTarget.form, true)
                  }
                }}
              >
                {t('Preview price')}
              </Button>
            )}
            <Button type='submit' disabled={busy}>
              {t('Save configuration')}
            </Button>
            {edit && (
              <Button
                type='button'
                variant='outline'
                onClick={() => {
                  setEdit(undefined)
                  pick('')
                }}
              >
                {t('Cancel')}
              </Button>
            )}
          </div>
        </form>
      )}
      <p aria-live='polite'>{info}</p>
      {rows.map((r, i) => (
        <article
          key={r.ID}
          className='bg-card flex flex-wrap items-center gap-3 rounded-xl border p-4 text-sm'
        >
          <strong>
            {r.Code} · v{r.Revision}
          </strong>
          <span>{t(`Billing ${r.Status}`)}</span>
          <span>
            {services
              ? `${String(r.Name)} ${String(r.Hint)}`
              : `${String(r.Model)} · ${String(r.Spec)} · ${String(
                  r.Price
                )} / ${t(`Billing ${r.Unit}`)}`}
          </span>
          <details>
            <summary>{t('Details')}</summary>
            <dl>
              {fields
                .filter((k) => k !== 'Key')
                .map((k) => (
                  <div key={k}>
                    {t(`Billing ${k}`)} ·{' '}
                    {k === 'Models' ? r.Models?.Data.join(', ') : String(r[k])}
                  </div>
                ))}
            </dl>
            {String(r.CreateTime)} · {String(r.CreateBy)}
          </details>
          {canEdit && !rows.slice(0, i).some((x) => x.Code === r.Code) && (
            <Button
              variant='outline'
              onClick={() => {
                setEdit(r)
                pick(r.Service ?? '')
              }}
            >
              {t('Edit')}
            </Button>
          )}
          {services && role === 100 && (
            <Button
              variant='outline'
              onClick={async () => {
                if (
                  !window.confirm(
                    t('Contact the upstream catalog? Charges may apply.')
                  )
                ) {
                  return
                }
                try {
                  const ids = await write(`${base}verify`, {
                    ID: r.ID,
                    Confirm: true,
                  })
                  show(`${t('Verified models')} ${ids.join(', ')}`)
                } catch {
                  toast.error(t('Verification failed'))
                }
              }}
            >
              {t('Verify connection')}
            </Button>
          )}
        </article>
      ))}
    </section>
  )
}
