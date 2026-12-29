import { useLayoutEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Switch } from '@/components/ui/switch'
import { cn } from '@/lib/utils'

import { selectClass } from '../lib/schema'
import { Field } from './Fields'
import { useChannels, useModeLabels } from './labels'
import { dictionaryValues, type Permissions } from './permissions'
import {
  blankPrices,
  configuredPrices,
  modeChannels,
  priceMode,
  type Channel,
} from './pricing-model'
import {
  decimal,
  modes,
  positiveDecimal,
  validModel,
  type EditorProps,
  type Mode,
  type Price,
} from './schema'

// 校验失败时关联控件和错误文案，定位到具体规格的价格通道。
type PricingError = { field: string; message: string }

// 沿用提交校验的价格规则，区分允许零价的通道与必须为正数的基准价。
function priceError(
  mode: Mode,
  row: Price,
  channels: Record<Channel, string>,
  t: ReturnType<typeof useTranslation>['t']
): PricingError {
  const malformed = modeChannels[mode].find(
    (key) => row[key] != null && !decimal.safeParse(row[key]).success
  )
  const required = mode === 'token' ? 'input' : 'output'
  let channel: Channel = malformed ?? required
  let message = t('Enter a positive decimal of up to 40 characters.')
  if (malformed && malformed !== required) {
    message = t('Enter a nonnegative decimal of up to 40 characters.')
  } else if (mode === 'video_token') {
    channel = 'video_without_input'
    message = t('Enter a positive price for at least one video input option.')
  }
  return {
    field: `${row.spec}-${channel}`,
    message: [
      row.spec.toUpperCase() || t('Default rate'),
      channels[channel],
      message,
    ].join(' · '),
  }
}

// 同一模型共用倍率、标签和计费方式，按分辨率一次提交整套价格。
export function PriceEditor(
  props: EditorProps<'pricing'> & {
    permissions: Permissions
    model: string
    close: () => void
  }
) {
  const { t } = useTranslation()
  const existing = props.data.items.filter((i) => i.model === props.model)
  const first = existing[0]
  const [mode, choose] = useState(priceMode(first))
  const [name, rename] = useState(props.model)
  const [tags, setTags] = useState(first?.tags ?? [])
  const [billing, setBilling] = useState(first?.billing_method ?? '')
  const [multiplier, setMultiplier] = useState(first?.multiplier ?? '1')
  const [initialRows] = useState(() => {
    // 新增只填通用价。旧模型仍按已配置的规格展示，避免保存时丢价或新增兜底价。
    if (first && (mode === 'token' || mode === 'image')) return existing
    const defaults = blankPrices(mode)
    return [
      ...defaults.map((r) => existing.find((i) => i.spec === r.spec) ?? r),
      ...existing.filter((i) => !defaults.some((r) => r.spec === i.spec)),
    ]
  })
  const [rows, setRows] = useState(initialRows)
  const [error, setError] = useState<PricingError>()
  const form = useRef<HTMLFormElement>(null)
  // 在错误文案渲染后定位，避免目标输入框被固定操作栏挡住。
  useLayoutEffect(() => {
    if (!error) return
    const input = form.current?.querySelector<HTMLInputElement>(
      'input[aria-invalid="true"]'
    )
    input?.focus({ preventScroll: true })
    input?.scrollIntoView({ block: 'center' })
  }, [error])
  const channels = useChannels()
  const titles = useModeLabels(props.permissions)
  const tagList = [
    ...new Set([...dictionaryValues(props.permissions, 'Model Tag'), ...tags]),
  ]
  const methods = [
    ...new Set(
      [
        ...dictionaryValues(props.permissions, 'Billing Method'),
        billing,
      ].filter(Boolean)
    ),
  ]
  // 更新指定通道，保留其他规格以及零价与未启用的区别。
  function change(row: Price, key: Channel, value: string | null) {
    setRows(rows.map((r) => (r === row ? { ...r, [key]: value } : r)))
  }
  // 仅还原当前模型的价格草稿。新增时保留已选模式，不触发全局重置或发布。
  function resetPrices() {
    if (first) choose(priceMode(first))
    setRows(first ? initialRows : blankPrices(mode))
    setMultiplier(first?.multiplier ?? '1')
    if (error?.field !== 'model') setError(undefined)
  }
  // 校验整套价格，失败时定位第一个有误的规格，成功时交由发布弹窗复核。
  function submit() {
    if (!validModel.safeParse(name).success) {
      return setError({
        field: 'model',
        message: t('Model IDs must be 1–191 characters each.'),
      })
    }
    if (
      name !== props.model &&
      props.data.items.some((i) => i.model === name)
    ) {
      return setError({
        field: 'model',
        message: t('This model ID is already in use.'),
      })
    }
    if (!positiveDecimal.safeParse(multiplier).success) {
      return setError({
        field: 'multiplier',
        message: t('Enter a positive decimal of up to 40 characters.'),
      })
    }
    const valid = configuredPrices(mode, rows)
    if (!valid) {
      const row =
        rows.find(
          (r) =>
            modeChannels[mode].some((k) => r[k] != null && r[k] !== '') &&
            !configuredPrices(mode, [r])
        ) ?? rows[0]
      return setError(priceError(mode, row, channels, t))
    }
    const edited = valid.map((r) => ({
      ...r,
      mode,
      model: name,
      multiplier,
      tags,
      billing_method: billing,
    }))
    const items = props.data.items.filter((i) => i.model !== props.model)
    const index = first ? props.data.items.indexOf(first) : 0
    items.splice(index, 0, ...edited)
    props.confirm(
      { ...props.data, items, replace: true },
      {
        description: t(
          'New pricing only applies to tasks started after publishing.'
        ),
        rows: [
          { label: t('Model ID'), before: first?.model, value: name },
          {
            label: t('Price multiplier'),
            before: first?.multiplier,
            value: multiplier,
          },
          {
            label: t('Pricing mode'),
            before: first && titles[priceMode(first)],
            value: titles[mode],
          },
          ...edited.map((r) => ({
            label: r.spec || t('Base prices (CNY)'),
            value: modeChannels[mode]
              .filter((k) => r[k] != null)
              .map((k) => `${channels[k]} ¥${r[k]}`)
              .join(' · '),
          })),
        ],
      }
    )
  }
  return (
    <Sheet
      open
      onOpenChange={(open) => {
        if (!open) props.close()
      }}
    >
      <SheetContent
        className='w-full gap-0 sm:max-w-xl'
        aria-describedby={undefined}
      >
        <SheetHeader className='border-b'>
          <SheetTitle>
            {first ? t('Edit model pricing') : t('Add model pricing')}
          </SheetTitle>
        </SheetHeader>
        <form
          ref={form}
          className='flex min-h-0 flex-1 flex-col'
          onChange={() => {
            if (error) setError(undefined)
          }}
          onSubmit={(e) => {
            e.preventDefault()
            submit()
          }}
        >
          <fieldset
            disabled={!props.writable}
            className='min-h-0 min-w-0 flex-1 scroll-py-5 space-y-4 overflow-y-auto overscroll-contain p-5 max-sm:px-4'
          >
            <Field
              label={t('Model ID')}
              error={error?.field === 'model' ? error.message : undefined}
              placeholder='gpt-4'
              value={name}
              required
              onChange={(e) => rename(e.target.value)}
            />
            <p className='text-muted-foreground text-xs'>
              {t('Use the exact model identifier from API requests.')}
            </p>
            <fieldset className='flex flex-wrap gap-x-4 gap-y-2'>
              <legend className='mb-2 font-medium'>{t('Tags')}</legend>
              {tagList.map((tag) => (
                <label key={tag} className='flex items-center gap-2'>
                  <input
                    type='checkbox'
                    checked={tags.includes(tag)}
                    onChange={(e) =>
                      setTags(
                        e.target.checked
                          ? [...tags, tag]
                          : tags.filter((k) => k !== tag)
                      )
                    }
                  />
                  {tag}
                </label>
              ))}
            </fieldset>
            <div className='grid grid-cols-2 items-end gap-3'>
              <label className='grid gap-1.5 font-medium'>
                {t('Billing method')}
                <select
                  className={`${selectClass} max-sm:h-11`}
                  value={billing}
                  onChange={(e) => setBilling(e.target.value)}
                >
                  <option value=''>—</option>
                  {methods.map((m) => (
                    <option key={m}>{m}</option>
                  ))}
                </select>
              </label>
              <Field
                label={t('Price multiplier')}
                error={
                  error?.field === 'multiplier' ? error.message : undefined
                }
                value={multiplier}
                required
                inputMode='decimal'
                onChange={(e) => setMultiplier(e.target.value)}
              />
            </div>
            <PriceMatrix
              error={error}
              rows={rows}
              mode={mode}
              titles={titles}
              change={change}
              reset={props.writable ? resetPrices : undefined}
              select={(next) => {
                if (next === mode) return
                choose(next)
                setRows(blankPrices(next))
                setError(undefined)
              }}
            />
          </fieldset>
          <footer className='flex justify-end gap-2 border-t p-4'>
            <Button type='button' variant='outline' onClick={props.close}>
              {t('Close')}
            </Button>
            {props.writable && (
              <Button type='submit'>{t('Save model pricing')}</Button>
            )}
          </footer>
        </form>
      </SheetContent>
    </Sheet>
  )
}

// 小屏保留两个常用模式，其他模式放入一个原生控件，键盘和触屏都可操作。
function PriceMatrix({
  error,
  mode,
  rows,
  titles,
  change,
  reset,
  select,
}: {
  error?: PricingError
  mode: Mode
  rows: Price[]
  titles: Record<Mode, string>
  change: (row: Price, key: Channel, value: string | null) => void
  reset?: () => void
  select: (mode: Mode) => void
}) {
  const { t } = useTranslation()
  const channels = useChannels()
  const units = {
    million_tokens: t('Per million tokens'),
    image: t('Per image'),
    second: t('Per second'),
  }
  const hints = {
    token: t(
      'Prepayment uses only the input rate. Disabled channels have no charge.'
    ),
    second: t(
      'Prepay submitted seconds. Settle using actual duration and resolution.'
    ),
    second_io: t(
      'Prepay output seconds only. Input at zero means only output is billed.'
    ),
    video_token: t(
      'Each resolution has its own rate per million tokens, with and without reference video.'
    ),
    image: t(
      'Set separate prices for each reference image and each generated image.'
    ),
  }

  const additional = modes.slice(2)
  const byResolution = mode !== 'image' && mode !== 'token'
  return (
    <>
      <fieldset className='flex min-w-0 flex-wrap items-center gap-1.5 border-t pt-2'>
        <legend className='pe-3 font-medium'>{t('Pricing mode')}</legend>
        {modes.slice(0, 2).map((m) => (
          <Button
            key={m}
            type='button'
            className='px-2 max-sm:px-1.5'
            variant={mode === m ? 'default' : 'outline'}
            aria-pressed={mode === m}
            onClick={() => select(m)}
          >
            {titles[m]}
          </Button>
        ))}
        <select
          aria-label={t('Pricing mode')}
          className={cn(
            selectClass,
            'h-8 w-16 max-w-full px-1.5',
            additional.includes(mode) &&
              'border-foreground field-sizing-content w-auto font-medium'
          )}
          value={additional.includes(mode) ? mode : ''}
          onChange={(event) => select(event.target.value as Mode)}
        >
          <option value='' disabled>
            …
          </option>
          {additional.map((m) => (
            <option key={m} value={m}>
              {titles[m]}
            </option>
          ))}
        </select>
      </fieldset>
      <p className='text-muted-foreground leading-relaxed'>{hints[mode]}</p>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <p className='font-medium'>
          {t('Base prices (CNY)')} · {units[rows[0].unit]}
        </p>
        {reset && (
          <Button type='button' variant='outline' onClick={reset}>
            {t('Reset prices')}
          </Button>
        )}
      </div>
      {rows.map((row) => (
        <div
          key={row.spec || mode}
          className={cn(
            'grid gap-3',
            byResolution && 'sm:grid-cols-[4rem_1fr] sm:items-end'
          )}
        >
          {byResolution && row.spec && (
            <strong className='pb-2 tabular-nums'>{row.spec}</strong>
          )}
          {!byResolution && (row.spec || rows.length > 1) && (
            <strong>{row.spec.toUpperCase() || t('Default rate')}</strong>
          )}
          <div
            className={byResolution ? 'flex gap-3' : 'col-span-full space-y-3'}
          >
            {modeChannels[mode].map((k) => {
              const optional = mode === 'token' && k !== 'input'
              const id = `${row.spec}-${k}`
              const invalid = error?.field === id
              return (
                <div
                  key={k}
                  className={
                    byResolution
                      ? 'grid min-w-0 flex-1 gap-1'
                      : 'grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1.3fr)] items-center gap-3'
                  }
                >
                  <label htmlFor={id}>{channels[k]}</label>
                  {optional && (
                    <Switch
                      aria-label={channels[k]}
                      checked={row[k] != null}
                      onCheckedChange={(on) => change(row, k, on ? '' : null)}
                    />
                  )}
                  <Input
                    className={byResolution ? '' : 'col-start-3'}
                    id={id}
                    aria-invalid={invalid}
                    aria-describedby={invalid ? `${id}-error` : undefined}
                    inputMode='decimal'
                    placeholder='0'
                    value={row[k] ?? ''}
                    disabled={optional && row[k] == null}
                    onChange={(e) =>
                      change(
                        row,
                        k,
                        optional ? e.target.value : e.target.value || null
                      )
                    }
                  />
                  {invalid && (
                    <p
                      id={`${id}-error`}
                      role='alert'
                      className='text-destructive col-span-full text-xs'
                    >
                      {error.message}
                    </p>
                  )}
                </div>
              )
            })}
          </div>
        </div>
      ))}
      {byResolution && (
        <p className='text-muted-foreground text-xs'>
          {t('Requests for unpriced resolutions are rejected with HTTP 400.')}
        </p>
      )}
    </>
  )
}
