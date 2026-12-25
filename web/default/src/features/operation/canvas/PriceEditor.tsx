import { useState } from 'react'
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
  modes,
  positiveDecimal,
  validModel,
  type EditorProps,
  type Mode,
  type Price,
} from './schema'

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
  const [rows, setRows] = useState(() =>
    blankPrices(mode).map(
      (row) => existing.find((i) => i.spec === row.spec) ?? row
    )
  )
  const [error, setError] = useState('')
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
  function change(row: Price, key: Channel, value: string | null) {
    setRows(rows.map((r) => (r === row ? { ...r, [key]: value } : r)))
  }
  function submit() {
    if (!validModel.safeParse(name).success) {
      return setError(t('Model IDs must be 1–191 characters each.'))
    }
    if (
      name !== props.model &&
      props.data.items.some((i) => i.model === name)
    ) {
      return setError(t('This ID is already in use.'))
    }
    if (!positiveDecimal.safeParse(multiplier).success) {
      return setError(t('Enter a positive decimal of up to 40 characters.'))
    }
    const valid = configuredPrices(mode, rows)
    if (!valid) {
      return setError(
        t(
          'Check the prices. Enter a positive base price for each enabled resolution.'
        )
      )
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
          className='flex min-h-0 flex-1 flex-col'
          onChange={() => {
            if (error) setError('')
          }}
          onSubmit={(e) => {
            e.preventDefault()
            submit()
          }}
        >
          <fieldset
            disabled={!props.writable}
            className='min-h-0 min-w-0 flex-1 space-y-4 overflow-y-auto p-5'
          >
            <Field
              label={t('Model ID')}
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
                  className={selectClass}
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
                value={multiplier}
                required
                inputMode='decimal'
                onChange={(e) => setMultiplier(e.target.value)}
              />
            </div>
            <PriceMatrix
              rows={rows}
              mode={mode}
              titles={titles}
              change={change}
              select={(next) => {
                if (next === mode) return
                choose(next)
                setRows(blankPrices(next))
                setError('')
              }}
            />
          </fieldset>
          {error && (
            <p role='alert' className='text-destructive px-5 pb-3'>
              {error}
            </p>
          )}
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
  mode,
  rows,
  titles,
  change,
  select,
}: {
  mode: Mode
  rows: Price[]
  titles: Record<Mode, string>
  change: (row: Price, key: Channel, value: string | null) => void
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
  return (
    <>
      <fieldset className='flex flex-wrap items-center gap-2 border-t pt-2'>
        <legend className='pe-3 font-medium'>{t('Pricing mode')}</legend>
        {modes.slice(0, 2).map((m) => (
          <Button
            key={m}
            type='button'
            variant={mode === m ? 'default' : 'outline'}
            aria-pressed={mode === m}
            onClick={() => select(m)}
          >
            {titles[m]}
          </Button>
        ))}
        <select
          aria-label={t('Pricing mode')}
          className={`${selectClass} max-w-full ${additional.includes(mode) ? 'border-foreground font-medium' : 'w-16'}`}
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
      <p className='font-medium'>
        {t('Base prices (CNY)')} · {units[rows[0].unit]}
      </p>
      {rows.map((row) => (
        <div
          key={row.spec || mode}
          className='grid gap-3 sm:grid-cols-[4rem_1fr] sm:items-end'
        >
          {row.spec && (
            <strong className='pb-2 tabular-nums'>{row.spec}</strong>
          )}
          <div className={row.spec ? 'flex gap-3' : 'col-span-full space-y-3'}>
            {modeChannels[mode].map((k) => {
              const optional = mode === 'token' && k !== 'input'
              return (
                <div
                  key={k}
                  className={
                    row.spec
                      ? 'grid min-w-0 flex-1 gap-1'
                      : 'grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1.3fr)] items-center gap-3'
                  }
                >
                  <label htmlFor={`${row.spec}-${k}`}>{channels[k]}</label>
                  {optional && (
                    <Switch
                      aria-label={channels[k]}
                      checked={row[k] != null}
                      onCheckedChange={(on) => change(row, k, on ? '' : null)}
                    />
                  )}
                  <Input
                    className={row.spec ? '' : 'col-start-3'}
                    id={`${row.spec}-${k}`}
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
                </div>
              )
            })}
          </div>
        </div>
      ))}
      {rows.length > 1 && (
        <p className='text-muted-foreground text-xs'>
          {t('Requests for unpriced resolutions are rejected with HTTP 400.')}
        </p>
      )}
    </>
  )
}
