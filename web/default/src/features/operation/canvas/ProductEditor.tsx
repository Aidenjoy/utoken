import { zodResolver } from '@hookform/resolvers/zod'
import { useQuery } from '@tanstack/react-query'
import { useEffect, useRef, type ComponentProps } from 'react'
import {
  Controller,
  useForm,
  useWatch,
  type UseFormRegisterReturn,
} from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import type { z } from 'zod'

import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { formatCanvasYuan } from '@/lib/canvas-money'
import { operationRequestId, readBusiness } from '@/lib/operation-client'

import { EditorDialog, Field } from './Fields'
import { useChannels } from './labels'
import {
  productPrices,
  modelList,
  packForm,
  periodDefaults,
  planForm,
  replaceTier,
  tierDiscount,
  tierReview,
  yuan,
} from './product-form'
import { base } from './RecordTable'
import {
  type Settings,
  components,
  cycles,
  productAmount,
  type EditorProps,
  type Product,
} from './schema'

// 为新商品选用当前周期内未被占用的显示名称。
function nextName(items: Product[], baseName: string) {
  const names = new Set(items.map((i) => i.name))
  let value = baseName
  for (let i = 2; names.has(value); i++) value = baseName + i
  return value
}

type Props = EditorProps<'products'> & { id: string; close: () => void }

// 新增在列表第一行前展开，原有档位在弹窗内编辑，关闭后仍停在原行。
function TierEditor({
  creating,
  ...props
}: ComponentProps<typeof EditorDialog> & { creating: boolean }) {
  const { t } = useTranslation()
  const form = useRef<HTMLFormElement>(null)
  useEffect(() => {
    form.current
      ?.querySelector<HTMLInputElement>(
        'input[name="name"], input[name="year.name"]'
      )
      ?.select()
  }, [])
  if (!creating) return <EditorDialog {...props} />
  return (
    <form
      ref={form}
      aria-label={props.title}
      onSubmit={props.onSubmit}
      noValidate
      className='min-w-0 space-y-4 border-y p-4 text-sm wrap-anywhere'
    >
      <h3 className='font-semibold'>{props.title}</h3>
      {props.children}
      <div className='flex justify-end gap-2'>
        <Button
          size='lg'
          className='max-sm:min-h-11'
          type='button'
          variant='outline'
          onClick={props.close}
        >
          {t('Cancel')}
        </Button>
        <Button size='lg' className='max-sm:min-h-11' type='submit'>
          {t('Save changes')}
        </Button>
      </div>
    </form>
  )
}

// 商品描述为纯文本，可换行。与服务端一致，按 UTF-8 字节数校验。
function ProductDescription(props: {
  input: UseFormRegisterReturn
  invalid: boolean
}) {
  const { t } = useTranslation()
  return (
    <label className='block min-w-0 font-medium'>
      {t('Product description')}
      <Textarea
        rows={2}
        className='mt-1.5 max-h-40 font-normal'
        placeholder={t('Optional')}
        aria-invalid={props.invalid}
        {...props.input}
      />
      {props.invalid && (
        <span role='alert' className='text-destructive mt-1.5 block text-xs'>
          {t('Use plain text up to 1,000 bytes.')}
        </span>
      )}
    </label>
  )
}

// 只提交可编辑列，用户端的到账量和立省金额由当前服务端版本重新生成。
export function PackEditor(props: Props) {
  const { t } = useTranslation()
  const { items } = props.data
  const active = items.find((item) => item.id === props.id)
  const {
    register,
    control,
    handleSubmit,
    setError,
    formState: { errors },
  } = useForm({
    resolver: zodResolver(packForm),
    defaultValues: {
      id: props.id || operationRequestId(),
      name:
        active?.name ??
        nextName(
          items.filter((i) => i.kind === 'pack'),
          t('New tier')
        ),
      listed: !active?.off_sale,
      tag: active?.tag ?? '',
      description: active?.description ?? '',
      paid: active?.paid_points ?? '',
      bonus: active?.bonus_points ?? '0',
      months: active?.valid_months || (active?.valid_years ?? 2) * 12,
      price: active?.price_yuan ?? (active ? yuan(active.price_cents) : ''),
      original:
        active?.original_yuan ?? (active ? yuan(active.original_cents) : ''),
    },
  })
  const [paid, bonus, price, original] = useWatch({
    control,
    name: ['paid', 'bonus', 'price', 'original'] as const,
  })
  const total = Number(paid) + Number(bonus)
  const submit = handleSubmit((values) => {
    if (
      items.some(
        (i) => i.kind === 'pack' && i.name === values.name && i.id !== values.id
      )
    ) {
      setError(
        'name',
        { message: t('This name is already in use.') },
        { shouldFocus: true }
      )
      return
    }
    if (!active && items.some((item) => item.id === values.id)) {
      setError(
        'id',
        { message: t('This ID is already in use.') },
        { shouldFocus: true }
      )
      return
    }
    const pack: Product = {
      id: values.id,
      name: values.name,
      kind: 'pack',
      cycle: 'once',
      paid_points: values.paid,
      bonus_points: values.bonus,
      ...productPrices(values),
      valid_months: values.months,
      valid_years: values.months % 12 === 0 ? values.months / 12 : 0,
      period_points: '0',
      rank: 0,
      concurrency: 0,
      storage_gb: 0,
      models: [],
      tag: values.tag,
      description: values.description,
      off_sale: !values.listed,
    }
    props.confirm(
      { ...props.data, items: replaceTier(items, [pack]) },
      tierReview(t, [pack], items)
    )
  })
  return (
    <TierEditor
      creating={!active}
      title={active ? t('Edit point pack') : t('Add point pack')}
      close={props.close}
      onSubmit={submit}
    >
      <Controller
        control={control}
        name='listed'
        render={({ field }) => (
          <div className='flex items-center gap-3'>
            <span className='font-medium'>{t('Sale status')}</span>
            <Switch
              aria-label={t('Sale status')}
              checked={field.value}
              onCheckedChange={field.onChange}
            />
            <span>{field.value ? t('On sale') : t('Off sale')}</span>
          </div>
        )}
      />
      <div className='grid items-start gap-4 sm:grid-cols-2'>
        <Field
          label={t('Tier ID')}
          readOnly={!!active}
          error={
            errors.id &&
            (errors.id.type
              ? t('Use 1–64 lowercase letters, digits, hyphens or underscores.')
              : errors.id.message)
          }
          {...register('id')}
        />
        <Field
          label={t('Tier name')}
          error={
            errors.name &&
            (errors.name.type
              ? t('Enter a name up to 128 bytes.')
              : errors.name.message)
          }
          {...register('name')}
        />
      </div>
      <div className='grid items-start gap-4 border-t pt-4 sm:grid-cols-3'>
        <Field
          label={t('Paid points')}
          inputMode='numeric'
          error={errors.paid && t('Enter a non-negative integer.')}
          {...register('paid')}
        />
        <Field
          label={t('Bonus points')}
          inputMode='numeric'
          error={
            errors.bonus &&
            t('Enter zero or a whole number within the total points limit.')
          }
          {...register('bonus')}
        />
        <Field
          label={t('Validity in months')}
          type='number'
          min={1}
          error={
            errors.months &&
            t('Enter whole months with an expiry no later than 9999.')
          }
          {...register('months', { valueAsNumber: true })}
        />
      </div>
      <div className='grid items-start gap-4 border-t pt-4 sm:grid-cols-2'>
        <p className='text-muted-foreground text-sm sm:col-span-2'>
          {t(
            'Prices support up to 8 decimal places. Payments are rounded to the nearest cent.'
          )}
        </p>
        <Field
          label={t('Current price (CNY)')}
          inputMode='decimal'
          error={
            errors.price &&
            t(
              'Enter up to 8 decimal places. The rounded price must be at least ¥0.01.'
            )
          }
          {...register('price')}
        />
        <Field
          label={t('Original price (CNY)')}
          inputMode='decimal'
          error={
            errors.original && t('Original price must cover the current price.')
          }
          {...register('original')}
        />
      </div>
      <div className='grid items-start gap-4 border-t pt-4 sm:grid-cols-2'>
        <Field
          label={t('Tier tagline')}
          placeholder={t('Optional')}
          error={errors.tag && t('Enter a label up to 128 bytes.')}
          {...register('tag')}
        />
        <ProductDescription
          input={register('description')}
          invalid={!!errors.description}
        />
      </div>
      <p aria-live='polite' className='text-sm tabular-nums'>
        {t('Total points')} ·{' '}
        {/^\d+$/.test(paid) &&
        /^\d+$/.test(bonus) &&
        Number.isSafeInteger(total)
          ? total.toLocaleString()
          : '—'}{' '}
        · {t('Discount')} {tierDiscount(price, original)}
      </p>
    </TierEditor>
  )
}

// 统一上下架，三周期分别维护价格、名称和权益。
export function PlanEditor(props: Props) {
  const { t } = useTranslation()
  const { items } = props.data
  const rows = items.filter((item) => item.id === props.id)
  const active = rows[0]
  const channels = useChannels()
  const prices = useQuery({
    queryKey: ['operation', props.uid, `${base}pricing`],
    queryFn: ({ signal }) =>
      readBusiness<Settings['pricing']>(`${base}pricing`, {
        signal,
        skipErrorHandler: true,
        skipBusinessError: true,
      }),
    retry: false,
  })
  const defaults = (cycle: (typeof cycles)[number]) => {
    const v = periodDefaults(rows, cycle)
    return {
      ...v,
      price: v.price || '0',
      original: v.original || '0',
      name:
        v.name ||
        nextName(
          items.filter((i) => i.cycle === cycle),
          t('New tier')
        ),
    }
  }
  const {
    register,
    control,
    handleSubmit,
    setError,
    formState: { errors },
    getFieldState,
    setValue,
  } = useForm<z.infer<typeof planForm>>({
    resolver: zodResolver(planForm),
    defaultValues: {
      id: props.id || operationRequestId(),
      listed: !active?.off_sale,
      year: defaults('year'),
      quarter: defaults('quarter'),
      month: defaults('month'),
    },
  })
  const watched = useWatch({ control })
  const titles = {
    year: t('Annual plan'),
    quarter: t('Quarterly plan'),
    month: t('Monthly plan'),
  }
  const validPrice = t(
    'Enter up to 8 decimal places. The rounded price must be at least ¥0.01.'
  )
  const positive = t('Enter a non-negative integer.')
  const submit = handleSubmit((values) => {
    if (!active && items.some((item) => item.id === values.id)) {
      setError(
        'id',
        { message: t('This ID is already in use.') },
        { shouldFocus: true }
      )
      return
    }
    const tier: Product[] = []
    for (const cycle of cycles) {
      const entry = values[cycle]
      if (
        items.some(
          (i) =>
            i.cycle === cycle && i.id !== values.id && i.name === entry.name
        )
      ) {
        setError(
          `${cycle}.name`,
          {
            message: t('This name is already in use.'),
          },
          { shouldFocus: true }
        )
        return
      }
      const models = modelList(entry.models)
      if (
        !models.length &&
        (!active || rows.find((row) => row.cycle === cycle)?.models.length)
      ) {
        setError(
          `${cycle}.models`,
          {
            type: 'required',
            message: t('Select at least one model for this billing cycle.'),
          },
          { shouldFocus: true }
        )
        return
      }
      tier.push({
        id: values.id,
        name: entry.name,
        rank: rows.find((i) => i.cycle === cycle)?.rank ?? 1,
        kind: 'plan',
        cycle,
        off_sale: !values.listed,
        tag: entry.tag,
        description: entry.description,
        ...productPrices(entry),
        period_points: entry.points,
        concurrency: entry.concurrency,
        storage_gb: entry.storage,
        models,
        paid_points: '0',
        bonus_points: '0',
        valid_years: 0,
      })
    }
    props.confirm(
      { ...props.data, items: replaceTier(items, tier) },
      tierReview(t, tier, rows)
    )
  })
  return (
    <TierEditor
      creating={!active}
      title={active ? t('Edit membership tier') : t('Add membership tier')}
      close={props.close}
      onSubmit={submit}
    >
      <div className='grid items-start gap-4 md:grid-cols-3'>
        <Field
          label={t('Tier ID')}
          readOnly={!!active}
          error={
            errors.id &&
            (errors.id.type
              ? t('Use 1–64 lowercase letters, digits, hyphens or underscores.')
              : errors.id.message)
          }
          {...register('id')}
        />
        <Controller
          control={control}
          name='listed'
          render={({ field }) => (
            <label className='flex items-center gap-2'>
              {t('Sale status')}
              <Switch checked={field.value} onCheckedChange={field.onChange} />
              {field.value ? t('On sale') : t('Off sale')}
            </label>
          )}
        />
      </div>

      <div className='text-muted-foreground space-y-1 text-sm'>
        <p>
          {t(
            'Prices support up to 8 decimal places. Payments are rounded to the nearest cent.'
          )}{' '}
          {t('Leave the renewal price blank for a one-time purchase.')}
        </p>
        <p>
          {t(
            'Select models or enter one ID per line. Existing empty lists inherit site permissions.'
          )}
        </p>
      </div>
      <div className='grid gap-5 md:grid-cols-[repeat(auto-fit,minmax(13rem,1fr))]'>
        {cycles.map((cycle) => {
          const current = watched[cycle]
          const periods = { year: 12, quarter: 3, month: 1 }[cycle]
          const price =
            current?.price && productAmount.test(current.price)
              ? current.price
              : ''
          const points = current?.points ?? ''
          const total = /^[1-9]\d{0,15}$/.test(points)
            ? String(BigInt(points) * BigInt(periods))
            : '0'
          return (
            <fieldset key={cycle} className='@container min-w-0 border-t pt-2'>
              <legend className='pe-3 font-semibold'>{titles[cycle]}</legend>
              <div className='grid items-start gap-3 @xs:grid-cols-2'>
                <Field
                  label={t('Tier name')}
                  error={
                    getFieldState(`${cycle}.name`).error &&
                    t('Enter a unique tier name.')
                  }
                  {...register(`${cycle}.name`)}
                />
                <Field
                  label={t('Tier tagline')}
                  placeholder={t('Optional')}
                  error={
                    getFieldState(`${cycle}.tag`).error &&
                    t('Enter a label up to 128 bytes.')
                  }
                  {...register(`${cycle}.tag`)}
                />
                <Field
                  label={t('Current price (CNY)')}
                  inputMode='decimal'
                  error={getFieldState(`${cycle}.price`).error && validPrice}
                  {...register(`${cycle}.price`)}
                />
                <Field
                  label={t('Original price (CNY)')}
                  inputMode='decimal'
                  error={
                    getFieldState(`${cycle}.original`).error &&
                    t('Original price must cover the current price.')
                  }
                  {...register(`${cycle}.original`)}
                />
                <Field
                  label={t('Renewal price (CNY)')}
                  inputMode='decimal'
                  readOnly={cycle === 'year' && active?.id === 'supreme'}
                  placeholder={t('One-time purchase')}
                  error={getFieldState(`${cycle}.renew`).error && validPrice}
                  {...register(`${cycle}.renew`)}
                />
                <Field
                  label={t('Points per period')}
                  inputMode='numeric'
                  error={
                    getFieldState(`${cycle}.points`).error &&
                    t('Enter a non-negative integer.')
                  }
                  {...register(`${cycle}.points`)}
                />
                <dl
                  aria-live='polite'
                  className='bg-muted/50 col-span-full grid grid-cols-3 gap-1 rounded-md p-2 text-xs tabular-nums'
                >
                  <div>
                    <dt className='text-muted-foreground'>{t('Discount')}</dt>
                    <dd>{tierDiscount(price, current?.original ?? '')}</dd>
                  </div>
                  <div>
                    <dt className='text-muted-foreground'>
                      {t('Monthly equivalent')}
                    </dt>
                    <dd>{formatCanvasYuan(price, periods, '1', 0)}</dd>
                  </div>
                  <div>
                    <dt className='text-muted-foreground'>{t('Unit price')}</dt>
                    <dd>{formatCanvasYuan(price, total, '1', 3)}</dd>
                  </div>
                </dl>
                <div className='col-span-full grid grid-cols-2 gap-3'>
                  <Field
                    label={t('Concurrency')}
                    type='number'
                    min={0}
                    error={
                      getFieldState(`${cycle}.concurrency`).error && positive
                    }
                    {...register(`${cycle}.concurrency`, {
                      valueAsNumber: true,
                    })}
                  />
                  <Field
                    label={t('Storage (GB)')}
                    type='number'
                    min={0}
                    error={getFieldState(`${cycle}.storage`).error && positive}
                    {...register(`${cycle}.storage`, { valueAsNumber: true })}
                  />
                </div>
                <div className='col-span-full'>
                  <label className='block space-y-1.5 font-medium'>
                    {t('Eligible models')}
                    <Textarea
                      className='mt-1.5 max-h-40 font-normal'
                      rows={2}
                      aria-invalid={getFieldState(`${cycle}.models`).invalid}
                      {...register(`${cycle}.models`)}
                    />
                  </label>
                  {prices.data && (
                    <details className='my-2'>
                      <summary className='cursor-pointer'>
                        {t('Base prices (CNY)')}
                      </summary>
                      <div className='max-h-48 space-y-2 overflow-y-auto py-2 text-xs'>
                        {[
                          ...new Set(prices.data.items.map((i) => i.model)),
                        ].map((model) => (
                          <label key={model} className='block wrap-anywhere'>
                            <input
                              type='checkbox'
                              checked={modelList(
                                watched[cycle]?.models ?? ''
                              ).includes(model)}
                              onChange={(e) => {
                                const existing = modelList(
                                  watched[cycle]?.models ?? ''
                                )
                                setValue(
                                  `${cycle}.models`,
                                  (e.target.checked
                                    ? [...existing, model]
                                    : existing.filter((i) => i !== model)
                                  ).join('\n'),
                                  { shouldValidate: true, shouldDirty: true }
                                )
                              }}
                            />{' '}
                            {model}
                            <span className='text-muted-foreground block'>
                              {prices.data.items
                                .filter((i) => i.model === model)
                                .map(
                                  (i) =>
                                    `${i.spec} ${components
                                      .filter((k) => i[k] != null)
                                      .map((k) => `${channels[k]} ${i[k]}`)
                                      .join(' / ')}`
                                )
                                .join(' · ')}
                            </span>
                          </label>
                        ))}
                      </div>
                    </details>
                  )}
                  {getFieldState(`${cycle}.models`).error && (
                    <p role='alert' className='text-destructive text-xs'>
                      {getFieldState(`${cycle}.models`).error?.type ===
                      'required'
                        ? t('Select at least one model for this billing cycle.')
                        : t('Model IDs must be 1–191 characters each.')}
                    </p>
                  )}
                </div>
                <div className='col-span-full'>
                  <ProductDescription
                    input={register(`${cycle}.description`)}
                    invalid={getFieldState(`${cycle}.description`).invalid}
                  />
                </div>
              </div>
            </fieldset>
          )
        })}
      </div>
    </TierEditor>
  )
}
