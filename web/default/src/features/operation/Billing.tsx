import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { TRY_ON_RATIOS, TRY_ON_SIZES } from '@/features/workbench/constants'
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
  Business?: string
  Capability?: string
  Unit?: string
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
  'Jobs',
  'Effective',
  'Status',
]
const tokenFields = ['InputLimit', 'InputPrice']
const canvasUnits: Record<string, string[]> = {
  image: ['image', 'call', 'package'],
  video: ['second', 'call', 'package'],
  text: ['call', 'token'],
  audio: ['call'],
  asr: ['call'],
}

// 收窄动态表单范围，导演、工作台价目不能夹带画布规则。
function pricingFields(business?: string, capability?: string, unit?: string) {
  if (business !== 'canvas') return priceFields
  const mode = capability === 'video' || capability === 'image'
  return [
    ...priceFields.flatMap((k) =>
      k === 'Capability' && mode ? [k, 'CanvasMode'] : [k]
    ),
    ...(unit === 'token' ? tokenFields : []),
  ]
}
const policyFields = [
  'Enabled',
  'Image',
  'Video',
  'Director',
  'Workbench',
  'Canvas',
  'Text',
  'Audio',
  'ASR',
  'Users',
  'BlockedModels',
  'DailyPoints',
  'MaxPoints',
  'UserPoints',
  'UserJobs',
]
const switches = new Set([
  'Enabled',
  'Image',
  'Video',
  'Director',
  'Workbench',
  'Canvas',
  'Text',
  'Audio',
  'ASR',
])
const numbers = new Set([
  ...tokenFields,
  'Rate',
  'Jobs',
  'Price',
  'Minimum',
  'Maximum',
  'Effective',
  'DailyPoints',
  'MaxPoints',
  'UserPoints',
  'UserJobs',
])
// Derive valid workbench sizes from the same resolution and ratio controls used by image requests.
const workbenchSizes = [
  ...new Set(
    TRY_ON_SIZES.flatMap((size) =>
      TRY_ON_RATIOS.map(({ value }) => buildImageSize(size, value))
    )
  ),
]
const choices: Record<string, string[]> = {
  Status: ['off', 'on'],
  Business: ['director', 'workbench', 'canvas'],
  CanvasMode: ['', 'img2img', 'edit', 'expand'],
  Capability: ['image', 'video'],
  Spec: ['1024x1024', '1024x1536', '1536x1024'],
  Unit: ['call', 'image', 'package'],
}

// Billing loads only the current console section.
export function Billing(p: Props) {
  if (p.tab === 'orders') return <BillingOrders {...p} />
  return <Configuration key={p.tab} {...p} />
}

// Configuration never stores the secret in component state, mutation cache or confirmation text.
function Configuration({ tab, role, uid, refresh }: Props) {
  const { t } = useTranslation()
  const policy = tab === 'policy'
  const services = tab === 'service'
  const list = useOperation<
    Entry[] | { Policy: { Data: Row }; Revision: number }
  >(base + (policy ? 'settings' : tab + 's'), uid)
  const directory = useOperation<Entry[]>(`${base}services`, uid)
  const [edit, setEdit] = useState<Entry>()
  const [busy, setBusy] = useState(false)
  const [info, show] = useState('')
  const [service, pick] = useState('')
  const [pricing, setPricing] = useState<{
    business: string
    capability: string
    unit: string
  }>({ business: 'director', capability: 'image', unit: 'call' })
  const { business, capability, unit } = pricing
  const canvas = tab === 'price' && business === 'canvas'
  if (list.error || directory.error) {
    return <p role='alert'>{t('Records unavailable')}</p>
  }
  if (!list.data || !directory.data) return <p>{t('Loading...')}</p>
  const rows = Array.isArray(list.data) ? list.data : []
  const settings = Array.isArray(list.data) ? undefined : list.data
  const values: Row = settings?.Policy.Data ?? edit ?? {}
  const codes = [...new Set(directory.data.map((s) => s.Code))]
  const models =
    directory.data.find((s) => s.Code === (service || codes[0]))?.Models
      ?.Data ?? []
  const options = { ...choices, Service: codes, Model: models } as Record<
    string,
    string[]
  >
  if (business === 'workbench') {
    options.Capability = ['image']
    options.Spec = workbenchSizes
  }
  if (capability === 'video') {
    options.Spec = ['480p', '720p', '1080p']
    options.Unit = canvasUnits.video
  }
  if (canvas) {
    options.Capability = Object.keys(canvasUnits)
    options.Unit = canvasUnits[capability]
    if (capability === 'video') options.CanvasMode = ['', 'i2v']
    if (capability === 'image') delete options.Spec
    if (capability === 'text') options.Spec = ['standard']
    if (capability === 'audio') delete options.Spec
    if (capability === 'asr') options.Spec = ['wav']
  }
  const single =
    business === 'workbench' ||
    (canvas && ['audio', 'asr'].includes(capability))
  let fields = pricingFields(business, capability, unit)
  if (policy) fields = policyFields
  if (services) fields = serviceFields
  const canEdit = role === 100 || (tab === 'price' && role >= 10)
  // Price preview and publication use the same server validator.
  async function submit(form: HTMLFormElement, preview: boolean) {
    const fd = new FormData(form)
    const row: Row = {}
    for (const k of fields) {
      const v = String(fd.get(k) ?? '').trim()
      if (k === 'Key') continue
      if (numbers.has(k)) row[k] = Number(v)
      else if (switches.has(k)) row[k] = fd.has(k)
      else if (['Users', 'Models', 'BlockedModels'].includes(k)) {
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
        show(`${t('Estimated points')} ${data.Points}`)
        return
      }
      const confirmation: string[] = [t('Confirm this operation?')]
      if (tab === 'price') {
        confirmation.push(
          `${t('Billing Business')} · ${t(`Billing ${row.Business}`)}`,
          `${row.Code} · ${row.Model} · ${row.Spec}`,
          `${t('Billing Price')} · ${row.Price} / ${t(`Billing ${row.Unit}`)}`
        )
      }
      if (!window.confirm(confirmation.join('\n'))) return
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
          Revision: settings?.Revision ?? edit?.Revision ?? 0,
        },
        { headers: { 'X-Operation': '1' } }
      )
      if (!data.success) {
        toast.error(data.message)
        return
      }
      form.reset()
      setEdit(undefined)
      setPricing({ business: 'director', capability: 'image', unit: 'call' })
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
      {canvas && unit === 'token' && (
        <p className='text-sm'>
          {t(
            'Token prices are points per 1,000 tokens. Configure input and output separately.'
          )}
        </p>
      )}
      {canEdit && (
        <form
          key={settings?.Revision ?? edit?.ID ?? 'new'}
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
            let label = t(`Billing ${k}`)
            if (canvas && k === 'Spec' && capability === 'image') {
              label = t('Image size in pixels, e.g. 1024x1024')
            }
            if (canvas && k === 'Spec' && capability === 'audio') {
              label = t('Voice ID for MP3 output')
            }
            if (canvas && k === 'Maximum' && capability === 'text') {
              label = t('Maximum output tokens')
            }
            if (single && k === 'Maximum') {
              if (canvas) label = t('Calls')
              value = 1
            }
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
            let selectKey = k
            if (k === 'Model') selectKey = service
            if (k === 'Capability') selectKey = business
            if (['Spec', 'CanvasMode', 'Unit'].includes(k)) {
              selectKey = business + capability + k
            }
            if (k === 'Capability') value = capability
            if (k === 'Unit') value = unit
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
                    key={selectKey}
                    required={k !== 'CanvasMode'}
                    defaultValue={String(
                      options[k].includes(String(value))
                        ? value
                        : (options[k][0] ?? '')
                    )}
                    onChange={(e) => {
                      const selected = e.target.value
                      if (k === 'Service') pick(selected)
                      if (k === 'Business') {
                        setPricing({
                          business: selected,
                          capability: 'image',
                          unit: selected === 'canvas' ? 'image' : 'call',
                        })
                      }
                      if (k === 'Capability') {
                        setPricing({
                          ...pricing,
                          capability: selected,
                          unit: canvas ? canvasUnits[selected][0] : 'call',
                        })
                      }
                      if (k === 'Unit') {
                        setPricing({ ...pricing, unit: selected })
                      }
                    }}
                  >
                    {options[k].map((x) => {
                      let text = x
                      if (choices[k] && k !== 'Spec') {
                        text = x ? t(`Billing ${x}`) : t('Text prompt only')
                      }
                      return (
                        <option key={x} value={x}>
                          {text}
                        </option>
                      )
                    })}
                  </select>
                ) : (
                  <Input
                    key={
                      k === 'Spec' || k === 'Maximum'
                        ? business + capability
                        : k
                    }
                    autoComplete='off'
                    type={type}
                    min={0}
                    name={k}
                    defaultValue={String(value ?? '')}
                    readOnly={
                      (k === 'Code' && !!edit) || (single && k === 'Maximum')
                    }
                    required={
                      ![
                        'Users',
                        'BlockedModels',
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
              {canvas
                ? t('Preview units or maximum output tokens')
                : t('Billing Quantity')}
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
                  setPricing({
                    business: 'director',
                    capability: 'image',
                    unit: 'call',
                  })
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
              : `${t(`Billing ${r.Business}`)} · ${String(r.CanvasMode || r.Capability)} · ${String(r.Model)} · ${String(r.Spec)} · ${String(
                  r.Price
                )} / ${t(`Billing ${r.Unit}`)}`}
          </span>
          <details>
            <summary>{t('Details')}</summary>
            <dl>
              {(services
                ? serviceFields
                : pricingFields(r.Business, r.Capability, r.Unit)
              )
                .filter((k) => k !== 'Key')
                .map((k) => {
                  let text = String(r[k])
                  if (k === 'Models') text = r.Models?.Data.join(', ') ?? ''
                  return (
                    <div key={k}>
                      {t(`Billing ${k}`)} · {text}
                    </div>
                  )
                })}
            </dl>
            {String(r.CreateTime)} · {String(r.CreateBy)}
          </details>
          {canEdit && !rows.slice(0, i).some((x) => x.Code === r.Code) && (
            <Button
              variant='outline'
              onClick={() => {
                setEdit(r)
                setPricing({
                  business: r.Business ?? 'director',
                  capability: r.Capability ?? 'image',
                  unit: r.Unit ?? 'call',
                })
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
