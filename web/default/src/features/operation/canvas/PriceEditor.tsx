import { zodResolver } from '@hookform/resolvers/zod'
import { useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { selectClass } from '../lib/schema'
import type { OperationRow } from '../OperationDialog'
import { EditorDialog, Field } from './Fields'
import {
  components,
  decimal,
  type EditorProps,
  type Price,
  positiveDecimal,
  validModel,
} from './schema'

const nullableAmount = z.union([decimal, z.literal('')])
const priceForm = z.object({
  model: validModel,
  spec: z.union([
    validModel.refine((value) => new TextEncoder().encode(value).length <= 64),
    z.literal(''),
  ]),
  unit: z.enum(['million_tokens', 'video', 'image', 'second']),
  multiplier: positiveDecimal,
  input: nullableAmount,
  output: nullableAmount,
  cache_read: nullableAmount,
  cache_write: nullableAmount,
  video_with_input: nullableAmount,
  video_without_input: nullableAmount,
})

// 视频计价和通用计价共用服务端单位，按实际保留的视频价格列识别。
function pricingUnit(item: Price): z.infer<typeof priceForm>['unit'] {
  if (item.video_with_input !== null || item.video_without_input !== null) {
    return 'video'
  }
  return item.unit
}

// 视频 token 与常规 token 同为百万用量，基准列互斥；按图和按秒只接收输入输出。
function chargeColumns(unit: z.infer<typeof priceForm>['unit']) {
  if (unit === 'video') return components.slice(4)
  if (unit === 'million_tokens') return components.slice(0, 4)
  return components.slice(0, 2)
}

// 既有型号与规格不能改名或删除。仅在新行允许新组合，空基准与显式零价分别提交。
export function PriceEditor(
  props: EditorProps<'pricing'> & { item?: Price; close: () => void }
) {
  const { t } = useTranslation()
  const { items } = props.data
  const item = props.item
  const {
    register,
    control,
    setError,
    setValue,
    handleSubmit,
    formState: { errors },
  } = useForm<z.infer<typeof priceForm>>({
    resolver: zodResolver(priceForm),
    defaultValues: {
      model: item?.model ?? '',
      spec: item?.spec ?? '',
      unit: item ? pricingUnit(item) : 'million_tokens',
      multiplier: item?.multiplier ?? '1',
      input: item?.input ?? '',
      output: item?.output ?? '',
      cache_read: item?.cache_read ?? '',
      cache_write: item?.cache_write ?? '',
      video_with_input: item?.video_with_input ?? '',
      video_without_input: item?.video_without_input ?? '',
    },
  })
  const unit = useWatch({ control, name: 'unit' })
  const units = {
    million_tokens: t('Per million tokens'),
    video: t('Per million video tokens'),
    second: t('Per second'),
    image: t('Per image'),
  }
  const labels = {
    input: t('Input'),
    output: t('Output'),
    cache_read: t('Cache read'),
    cache_write: t('Cache write'),
    video_with_input: t('With video input'),
    video_without_input: t('Without video input'),
  }
  const submit = handleSubmit((values) => {
    const spec = values.spec.toLowerCase()
    if (
      !item &&
      items.some(
        (entry) =>
          entry.model === values.model && entry.spec.toLowerCase() === spec
      )
    ) {
      setError('spec', { type: 'duplicate' }, { shouldFocus: true })
      return
    }
    const price: Price = {
      model: values.model,
      spec,
      unit: values.unit === 'video' ? 'million_tokens' : values.unit,
      multiplier: values.multiplier,
      input: null,
      output: null,
      cache_read: null,
      cache_write: null,
      video_with_input: null,
      video_without_input: null,
    }
    const allowed = chargeColumns(values.unit)
    for (const column of allowed) {
      price[column] = values[column] || null
    }
    const next = item
      ? items.map((row) =>
          row.model === item.model && row.spec === item.spec ? price : row
        )
      : [...items, price]
    const rows: OperationRow[] = [
      { label: t('Model ID'), value: price.model },
      { label: t('Specification'), value: price.spec || t('Generic') },
      {
        label: t('Pricing unit'),
        before: item && units[pricingUnit(item)],
        value: units[pricingUnit(price)],
      },
      {
        label: t('Price multiplier'),
        before: item && `${item.multiplier}×`,
        value: `${price.multiplier}×`,
      },
    ]
    // 换单位时要展示将被清空的原价格。零价仍然是已定价，从十进制原文核对差异。
    for (const key of components) {
      if (!allowed.includes(key) && (!item || item[key] === null)) continue
      rows.push({
        label: labels[key],
        currency: 'CNY',
        before: item && (item[key] ?? t('Unpriced')),
        value: price[key] ?? t('Unpriced'),
      })
    }
    props.confirm(
      { ...props.data, items: next },
      {
        rows,
        description: t(
          'New pricing only applies to tasks started after publishing.'
        ),
      }
    )
  })
  return (
    <EditorDialog
      title={item ? t('Edit model pricing') : t('Add pricing rule')}
      close={props.close}
      onSubmit={submit}
    >
      <div className='grid min-w-0 items-start gap-4 sm:grid-cols-2'>
        <Field
          label={t('Model ID')}
          list='canvas-priced-models'
          readOnly={!!item}
          error={errors.model && t('Model IDs must be 1–191 characters each.')}
          {...register('model')}
        />
        <datalist id='canvas-priced-models'>
          {[...new Set(items.map((entry) => entry.model))].map((name) => (
            <option key={name} value={name} />
          ))}
        </datalist>
        <Field
          label={t('Specification')}
          readOnly={!!item}
          placeholder={t('Generic')}
          error={
            errors.spec &&
            (errors.spec.type === 'duplicate'
              ? t('This model and specification already have a price.')
              : t('Use up to 64 bytes or leave blank for the generic rate.'))
          }
          {...register('spec')}
        />
        <label className='min-w-0 font-medium'>
          {t('Pricing unit')}
          <select
            className={`${selectClass} mt-1.5 block font-normal max-sm:h-11 max-sm:text-base`}
            {...register('unit', {
              onChange: (event) => {
                const allowed = chargeColumns(event.target.value)
                for (const key of components) {
                  if (!allowed.includes(key)) {
                    setValue(key, '', { shouldValidate: true })
                  }
                }
              },
            })}
          >
            {Object.entries(units).map(([key, title]) => (
              <option key={key} value={key}>
                {title}
              </option>
            ))}
          </select>
        </label>
        <Field
          label={t('Price multiplier')}
          inputMode='decimal'
          error={
            errors.multiplier &&
            t('Enter a positive decimal of up to 40 characters.')
          }
          {...register('multiplier')}
        />
      </div>
      <fieldset className='min-w-0 space-y-4 border-t pt-3'>
        <legend className='pe-3 font-semibold'>{t('Base prices (CNY)')}</legend>
        <p className='text-muted-foreground text-sm leading-relaxed'>
          {t(
            'Leave unpriced components blank. Zero is an explicit price. Changing the unit clears incompatible components.'
          )}
        </p>
        <div className='grid min-w-0 items-start gap-4 sm:grid-cols-2'>
          {chargeColumns(unit).map((key) => (
            <Field
              key={key}
              label={labels[key]}
              inputMode='decimal'
              placeholder={t('Unpriced')}
              error={
                errors[key] &&
                t('Enter a nonnegative decimal of up to 40 characters.')
              }
              {...register(key)}
            />
          ))}
        </div>
      </fieldset>
    </EditorDialog>
  )
}
