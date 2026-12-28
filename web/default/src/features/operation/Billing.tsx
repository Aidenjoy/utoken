import { Calculator, Pencil, Plug, Save } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { TRY_ON_RATIOS, TRY_ON_SIZES } from '@/features/workbench/constants'
import { buildImageSize } from '@/lib/image-size'
import { cn } from '@/lib/utils'

import { BillingOrders } from './BillingOrders'
import { type Row, useOperation, write } from './lib/api'
import { changedKeys, fieldValue, operationUsername } from './lib/review'
import { selectClass } from './lib/schema'
import { useListUsernames } from './lib/use-list-usernames'
import type { OperationRow } from './OperationDialog'
import { useOperationConfirm } from './use-operation-confirm'
import { UserListField } from './UserListField'

const base = '/api/operation/billing/'
type Props = {
  tab: string
  role: number
  uid: number
  refresh: () => Promise<void>
}
// 历史版本的创建人名称只用于展示，不随编辑表单提交。
type Entry = Row & {
  ID: string
  CreatorName?: string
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
// 计费策略返回单个版本，服务和价目接口均返回版本列表。
type PolicySettings = { Policy: { Data: Row }; Revision: number }

function isPolicySettings(
  data: Entry[] | PolicySettings | undefined
): data is PolicySettings {
  return !!data && !Array.isArray(data)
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
const summaryFields = new Set([
  'Code',
  'Name',
  'Enabled',
  'Model',
  'Business',
  'Spec',
  'Unit',
  'Price',
  'Status',
])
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

// 配置名单按版本保存本地选择，预览和确认仅显示用户名。密钥不进入组件状态和确认内容。
function Configuration({ tab, role, uid, refresh }: Props) {
  const { t } = useTranslation()
  const { confirm, dialog } = useOperationConfirm()
  const policy = tab === 'policy'
  const services = tab === 'service'
  const list = useOperation<Entry[] | PolicySettings>(
    base + (policy ? 'settings' : tab + 's'),
    uid
  )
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
  const data = list.data
  const settings = isPolicySettings(data) ? data : undefined
  const [audience, setAudience] = useState<{
    revision: number
    ids: number[]
  }>()
  const currentUsers = (settings?.Policy.Data.Users ?? []) as number[]
  const users =
    audience && audience.revision === settings?.Revision
      ? audience.ids
      : currentUsers
  const directoryUsers = useListUsernames(currentUsers, users)
  const { names } = directoryUsers
  const { business, capability, unit } = pricing
  const canvas = tab === 'price' && business === 'canvas'
  if (list.error || directory.error) {
    return <p role='alert'>{t('Records unavailable')}</p>
  }
  if (!data || !directory.data) return <p>{t('Loading...')}</p>
  const rows = Array.isArray(data) ? data : []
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

  // 编辑与确认共用字段名称，避免把画布的输出 Token、语音或调用数当作图片数量。
  function fieldLabel(k: string) {
    if (canvas && k === 'Spec' && capability === 'image') {
      return t('Image size in pixels, e.g. 1024x1024')
    }
    if (canvas && k === 'Spec' && capability === 'audio') {
      return t('Voice ID for MP3 output')
    }
    if (canvas && k === 'Maximum' && capability === 'text') {
      return t('Maximum output tokens')
    }
    if (canvas && k === 'Maximum' && single) return t('Calls')
    return t(`Billing ${k}`)
  }

  // 将已提交版本和待保存配置按相同口径展示，保留空名单和立即生效的业务含义。
  function displayValue(k: string, value: unknown): string {
    if (k === 'Models') {
      return (value as Entry['Models'])?.Data?.join(', ') || t('None')
    }
    if (k === 'Users' || k === 'BlockedModels') {
      if (Array.isArray(value) && value.length) {
        return k === 'Users'
          ? fieldValue(k, value, undefined, names)
          : value.join(', ')
      }
      return k === 'Users' ? t('All users') : t('None')
    }
    if (switches.has(k)) return value ? t('On') : t('Off')
    if (k === 'Effective' && !value) return t('Immediately')
    if (choices[k] && k !== 'Spec') {
      return value ? t(`Billing ${value}`) : t('Text prompt only')
    }
    return String(value ?? '—')
  }

  // 预览和保存使用同一份价格参数，确认摘要仅接收可展示字段，密钥只在保存时发送。
  async function submit(form: HTMLFormElement, preview: boolean) {
    if (busy) return
    if (policy && (directoryUsers.loading || directoryUsers.failed)) return
    const fd = new FormData(form)
    const row: Row = {}
    for (const k of fields) {
      const v = String(fd.get(k) ?? '').trim()
      if (k === 'Key') continue
      if (numbers.has(k)) row[k] = Number(v)
      else if (switches.has(k)) row[k] = fd.has(k)
      else if (k === 'Users') row[k] = users
      else if (['Models', 'BlockedModels'].includes(k)) {
        const items = v
          .split(/[,，]/)
          .map((x) => x.trim())
          .filter(Boolean)
        if (k === 'Models') row[k] = { Data: items }
        else row[k] = items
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
      const summary: OperationRow[] = []
      for (const k of fields) {
        // 尚未通过服务端检查的地址可能夹带凭证，不回显到确认弹窗。
        if (k === 'BaseURL') continue
        if (k === 'Key') {
          summary.push({
            label: t('API Key'),
            value: fd.get(k) ? t('Set new key') : t('Keep existing key'),
          })
          continue
        }
        const value = displayValue(k, row[k])
        const before = k in values ? displayValue(k, values[k]) : undefined
        // 同人数换人、账号已注销或目录不可用时，显示文案相同也不能丢掉名单变更。
        if (k === 'Users') {
          if (!changedKeys({ Users: currentUsers }, { Users: users }).length) {
            continue
          }
        } else if (before === value && !summaryFields.has(k)) continue
        summary.push({ label: fieldLabel(k), value, before })
      }
      let title = t('Save model pricing?')
      if (policy) title = t('Save billing policy?')
      if (services) title = t('Save model service?')
      const confirmed = await confirm({
        title,
        confirmLabel: t('Save configuration'),
        rows: summary,
      })
      if (!confirmed) return
      const key = String(fd.get('Key') ?? '')
      if (services) {
        ;(form.elements.namedItem('Key') as HTMLInputElement).value = ''
      }
      await write(
        base + tab,
        {
          [tab.charAt(0).toUpperCase() + tab.slice(1)]: row,
          Key: key,
          Confirm: true,
          Revision: settings?.Revision ?? edit?.Revision ?? 0,
        },
        true
      )
      form.reset()
      setEdit(undefined)
      setPricing({ business: 'director', capability: 'image', unit: 'call' })
      pick('')
      show('')
      await refresh()
      toast.success(t('Saved'))
    } catch (error) {
      toast.error(
        error instanceof Error
          ? error.message
          : t('Check the latest status before retrying.')
      )
    } finally {
      setBusy(false)
    }
  }
  return (
    <section className='@container space-y-4 wrap-anywhere'>
      {dialog}
      {services && (
        <p className='text-muted-foreground text-sm'>
          {t('Only verified platform accounts are permitted.')}
        </p>
      )}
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
          className='bg-card grid items-end gap-4 rounded-xl border p-4 sm:p-5 @xl:grid-cols-2 @3xl:grid-cols-3'
          onSubmit={(e) => {
            e.preventDefault()
            void submit(e.currentTarget, false)
          }}
        >
          <h2 className='col-span-full flex flex-wrap items-baseline gap-2 border-b pb-3 font-semibold'>
            {t(`Ops ${tab}`)}
            {edit && (
              <span className='text-muted-foreground text-sm font-normal'>
                {t('Edit')} · {edit.Code} · v{edit.Revision}
              </span>
            )}
            {settings && (
              <span className='text-muted-foreground text-xs font-normal'>
                v{settings.Revision}
              </span>
            )}
          </h2>
          {fields.map((k) => {
            let value = values[k]
            if (k === 'Models') value = edit?.Models?.Data
            if (Array.isArray(value)) value = value.join(',')
            const label = fieldLabel(k)
            if (k === 'Users' && settings) {
              return (
                <UserListField
                  key={k}
                  label={label}
                  ids={users}
                  lookup={directoryUsers}
                  onChange={(ids) =>
                    setAudience({ revision: settings.Revision, ids })
                  }
                />
              )
            }
            if (single && k === 'Maximum') value = 1
            if (switches.has(k)) {
              return (
                <label
                  key={k}
                  className='flex min-h-9 cursor-pointer items-center gap-2 text-sm font-medium'
                >
                  <input
                    className='accent-primary size-4 shrink-0'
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
              <label
                key={k}
                className={cn(
                  'grid min-w-0 gap-1.5 text-sm font-medium',
                  k === 'BlockedModels' && '@3xl:col-span-2'
                )}
              >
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
                    className='read-only:bg-muted/50 h-9 font-normal tabular-nums'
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
            <label className='grid min-w-0 gap-1.5 text-sm font-medium'>
              {canvas
                ? t('Preview units or maximum output tokens')
                : t('Billing Quantity')}
              <Input
                className='h-9 font-normal'
                name='Quantity'
                type='number'
                defaultValue={1}
                min={1}
              />
            </label>
          )}
          <div className='col-span-full flex flex-wrap items-center justify-end gap-2 border-t pt-4'>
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
                <Calculator aria-hidden />
                {t('Preview price')}
              </Button>
            )}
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
            <Button
              type='submit'
              disabled={busy || directoryUsers.loading || directoryUsers.failed}
            >
              <Save aria-hidden />
              {directoryUsers.loading
                ? t('Loading...')
                : t('Save configuration')}
            </Button>
          </div>
        </form>
      )}
      <p role='status' className='bg-muted rounded-lg p-3 text-sm empty:hidden'>
        {info}
      </p>
      {!policy && (
        <div className='bg-card divide-y rounded-xl border'>
          {!rows.length && (
            <p className='text-muted-foreground py-12 text-center text-sm'>
              {t('No records')}
            </p>
          )}
          {rows.map((r, i) => (
            <article
              key={r.ID}
              className={cn(
                'grid min-w-0 items-center gap-3 p-4 text-sm sm:px-5 @2xl:grid-cols-[minmax(0,1fr)_auto]',
                edit?.ID === r.ID && 'bg-muted/60'
              )}
            >
              <div className='min-w-0 space-y-1'>
                <div className='flex flex-wrap items-center gap-2'>
                  <strong className='font-semibold'>{r.Code}</strong>
                  <span className='text-muted-foreground text-xs'>
                    v{r.Revision}
                  </span>
                  <span className='bg-muted rounded-md px-2 py-0.5 text-xs'>
                    {t(`Billing ${r.Status}`)}
                  </span>
                </div>
                <p className='text-muted-foreground'>
                  {services
                    ? `${String(r.Name)} ${String(r.Hint)}`
                    : `${t(`Billing ${r.Business}`)} · ${String(r.CanvasMode || r.Capability)} · ${String(r.Model)} · ${String(r.Spec)} · ${String(
                        r.Price
                      )} / ${t(`Billing ${r.Unit}`)}`}
                </p>
                <details>
                  <summary className='w-fit cursor-pointer py-1 font-medium'>
                    {t('Details')}
                  </summary>
                  <dl className='grid gap-3 py-3 @2xl:grid-cols-2 @4xl:grid-cols-3'>
                    {(services
                      ? serviceFields
                      : pricingFields(r.Business, r.Capability, r.Unit)
                    )
                      .filter((k) => k !== 'Key')
                      .map((k) => {
                        let text = String(r[k] ?? '')
                        if (k === 'Models') {
                          text = r.Models?.Data?.join(', ') ?? ''
                        }
                        return (
                          <div key={k}>
                            <dt className='text-muted-foreground text-xs'>
                              {t(`Billing ${k}`)}
                            </dt>
                            <dd className='mt-1'>{text || '—'}</dd>
                          </div>
                        )
                      })}
                  </dl>
                  <p className='text-muted-foreground text-xs'>
                    {String(r.CreateTime)} · {t('Ops CreateBy')}{' '}
                    {r.CreatorName || operationUsername(r.CreateBy)}
                  </p>
                </details>
              </div>
              <div className='flex flex-wrap justify-end gap-2 empty:hidden'>
                {canEdit &&
                  !rows.slice(0, i).some((x) => x.Code === r.Code) && (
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
                      <Pencil aria-hidden />
                      {t('Edit')}
                    </Button>
                  )}
                {services && role === 100 && (
                  <Button
                    variant='outline'
                    disabled={busy}
                    onClick={async () => {
                      const confirmed = await confirm({
                        title: t('Verify connection'),
                        description: t(
                          'Contact the upstream catalog? Charges may apply.'
                        ),
                        confirmLabel: t('Verify connection'),
                        rows: [
                          { label: t('Billing Name'), value: String(r.Name) },
                          {
                            label: t('Billing Code'),
                            value: `${r.Code} · v${r.Revision}`,
                          },
                        ],
                      })
                      if (!confirmed) return
                      setBusy(true)
                      try {
                        const ids = await write(`${base}verify`, {
                          ID: r.ID,
                          Confirm: true,
                        })
                        show(`${t('Verified models')} ${ids.join(', ')}`)
                      } catch {
                        toast.error(t('Verification failed'))
                      } finally {
                        setBusy(false)
                      }
                    }}
                  >
                    <Plug aria-hidden />
                    {t('Verify connection')}
                  </Button>
                )}
              </div>
            </article>
          ))}
        </div>
      )}
    </section>
  )
}
