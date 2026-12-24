import { zodResolver } from '@hookform/resolvers/zod'
import {
  Controller,
  useForm,
  useWatch,
  type UseFormRegisterReturn,
} from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import type { z } from 'zod'

import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'

import { EditorDialog, Field } from './Fields'
import {
  productPrices,
  modelList,
  packForm,
  periodDefaults,
  planForm,
  replaceTier,
  tierReview,
  yuan,
} from './product-form'
import { cycles, type EditorProps, type Product } from './schema'

type Props = EditorProps<'products'> & { id: string; close: () => void }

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
      id: props.id,
      name: active?.name ?? '',
      listed: !active?.off_sale,
      tag: active?.tag ?? '',
      description: active?.description ?? '',
      paid: active?.paid_points ?? '',
      bonus: active?.bonus_points ?? '0',
      years: active?.valid_years ?? 2,
      price: active?.price_yuan ?? (active ? yuan(active.price_cents) : ''),
      original:
        active?.original_yuan ?? (active ? yuan(active.original_cents) : ''),
    },
  })
  const submit = handleSubmit((values) => {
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
      valid_years: values.years,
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
    <EditorDialog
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
          error={errors.name && t('Enter a name up to 128 bytes.')}
          {...register('name')}
        />
      </div>
      <div className='grid items-start gap-4 border-t pt-4 sm:grid-cols-3'>
        <Field
          label={t('Paid points')}
          inputMode='numeric'
          error={
            errors.paid &&
            t('Enter a positive whole number up to 9007199254740991.')
          }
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
          label={t('Validity in years')}
          type='number'
          min={1}
          error={
            errors.years &&
            t('Enter whole years with an expiry no later than 9999.')
          }
          {...register('years', { valueAsNumber: true })}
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
    </EditorDialog>
  )
}

// 统一 ID、名称与级别，三周期分别维护价格和权益。模型空列表不增加授权范围。
export function PlanEditor(props: Props) {
  const { t } = useTranslation()
  const { items } = props.data
  const rows = items.filter((item) => item.id === props.id)
  const active = rows[0]
  const {
    register,
    control,
    handleSubmit,
    setError,
    formState: { errors },
    getFieldState,
  } = useForm<z.infer<typeof planForm>>({
    resolver: zodResolver(planForm),
    defaultValues: {
      id: props.id,
      name: active?.name ?? '',
      rank: active?.rank,
      year: periodDefaults(rows, 'year'),
      quarter: periodDefaults(rows, 'quarter'),
      month: periodDefaults(rows, 'month'),
    },
  })
  const listed = useWatch({
    control,
    name: ['year.listed', 'quarter.listed', 'month.listed'] as const,
  })
  const enabled = cycles.filter((_, index) => listed[index])
  const titles = {
    year: t('Annual plan'),
    quarter: t('Quarterly plan'),
    month: t('Monthly plan'),
  }
  const validPrice = t(
    'Enter up to 8 decimal places. The rounded price must be at least ¥0.01.'
  )
  const positive = t('Enter a positive whole number.')
  const submit = handleSubmit((values) => {
    if (!active && items.some((item) => item.id === values.id)) {
      setError(
        'id',
        { message: t('This ID is already in use.') },
        { shouldFocus: true }
      )
      return
    }
    if (
      items.some((item) => item.id !== values.id && item.rank === values.rank)
    ) {
      setError(
        'rank',
        { message: t('This rank is already in use.') },
        { shouldFocus: true }
      )
      return
    }
    // 步骤1。未上架的旧周期沿用原值，只更新整个档位共享的名称和等级。
    const tier: Product[] = []
    const shared = { id: values.id, name: values.name, rank: values.rank }
    const source = cycles.find((cycle) => values[cycle].listed)
    const draft = source && values[source]
    for (const cycle of cycles) {
      const current = values[cycle]
      const old = rows.find((item) => item.cycle === cycle)
      if (!current.listed && old) {
        tier.push({ ...old, ...shared, off_sale: true })
        continue
      }
      // 步骤2。新增档位需至少一个可售周期；未上架周期按首个可售周期复制，同时校验更长周期的总量。
      const entry = current.listed ? current : draft
      if (!entry?.listed) {
        setError('root.cycle', {
          message: t('Select at least one billing cycle.'),
        })
        return
      }
      if (
        !current.listed &&
        source &&
        !Number.isSafeInteger(Number(entry.points) * 12)
      ) {
        setError(
          `${source}.points`,
          { type: 'overflow' },
          { shouldFocus: true }
        )
        return
      }
      tier.push({
        ...shared,
        kind: 'plan',
        cycle,
        off_sale: !current.listed,
        tag: entry.tag,
        description: entry.description,
        ...productPrices(entry),
        period_points: entry.points,
        concurrency: entry.concurrency,
        storage_gb: entry.storage,
        models: modelList(entry.models),
        paid_points: '0',
        bonus_points: '0',
        valid_years: 0,
      })
    }
    // 步骤3。核对三个周期的真实售卖状态和高精度价格后才发布新版本。
    const draftSource =
      !active && tier.some((item) => item.off_sale) ? source : undefined
    props.confirm(
      { ...props.data, items: replaceTier(items, tier) },
      tierReview(t, tier, rows, draftSource)
    )
  })
  return (
    <EditorDialog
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
        <Field
          label={t('Tier name')}
          error={errors.name && t('Enter a name up to 128 bytes.')}
          {...register('name')}
        />
        <Field
          label={t('Rank')}
          type='number'
          min={1}
          error={
            errors.rank && (errors.rank.type ? positive : errors.rank.message)
          }
          {...register('rank', { valueAsNumber: true })}
        />
      </div>
      <fieldset className='min-w-0'>
        <legend className='font-semibold'>{t('Billing cycle')}</legend>
        <p className='text-muted-foreground mt-1 text-sm'>
          {t(
            'Enable a cycle to edit it. Inactive cycles keep their saved settings.'
          )}
        </p>
        <div className='mt-3 grid gap-x-5 gap-y-2 md:grid-cols-3'>
          {cycles.map((cycle) => (
            <Controller
              key={cycle}
              name={`${cycle}.listed`}
              control={control}
              render={({ field }) => (
                <div className='bg-muted/60 flex min-h-11 items-center gap-3 rounded-lg px-3 py-2'>
                  <span className='font-medium'>{titles[cycle]}</span>
                  <span className='text-muted-foreground ms-auto text-xs'>
                    {field.value ? t('On sale') : t('Off sale')}
                  </span>
                  <Switch
                    aria-label={titles[cycle]}
                    checked={field.value}
                    onCheckedChange={field.onChange}
                  />
                </div>
              )}
            />
          ))}
        </div>
        {errors.root?.cycle && !enabled.length && (
          <p role='alert' className='text-destructive mt-2 text-sm'>
            {errors.root.cycle.message}
          </p>
        )}
      </fieldset>
      {enabled.length > 0 && (
        <div className='text-muted-foreground space-y-1 text-sm'>
          <p>
            {t(
              'Prices support up to 8 decimal places. Payments are rounded to the nearest cent.'
            )}{' '}
            {t('Leave the renewal price blank for a one-time purchase.')}
          </p>
          <p>
            {t(
              'Enter one model ID per line. An empty list adds no limits. Model access still requires authorization.'
            )}
          </p>
        </div>
      )}
      <div className='grid gap-5 md:grid-cols-[repeat(auto-fit,minmax(13rem,1fr))]'>
        {enabled.map((cycle) => {
          return (
            <fieldset key={cycle} className='@container min-w-0 border-t pt-2'>
              <legend className='pe-3 font-semibold'>{titles[cycle]}</legend>
              <div className='grid items-start gap-3 @lg:grid-cols-2'>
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
                  placeholder={t('One-time purchase')}
                  error={getFieldState(`${cycle}.renew`).error && validPrice}
                  {...register(`${cycle}.renew`)}
                />
                <Field
                  label={t('Points per period')}
                  inputMode='numeric'
                  error={
                    getFieldState(`${cycle}.points`).error &&
                    t('Enter a positive integer within the total points limit.')
                  }
                  {...register(`${cycle}.points`)}
                />
                <div className='grid grid-cols-2 gap-3'>
                  <Field
                    label={t('Concurrency')}
                    type='number'
                    min={1}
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
                    min={1}
                    error={getFieldState(`${cycle}.storage`).error && positive}
                    {...register(`${cycle}.storage`, { valueAsNumber: true })}
                  />
                </div>
                <div>
                  <label className='block space-y-1.5 font-medium'>
                    {t('Eligible models')}
                    <Textarea
                      className='mt-1.5 max-h-40 font-normal'
                      rows={2}
                      aria-invalid={getFieldState(`${cycle}.models`).invalid}
                      {...register(`${cycle}.models`)}
                    />
                  </label>
                  {getFieldState(`${cycle}.models`).error && (
                    <p role='alert' className='text-destructive text-xs'>
                      {t('Model IDs must be 1–191 characters each.')}
                    </p>
                  )}
                </div>
                <ProductDescription
                  input={register(`${cycle}.description`)}
                  invalid={getFieldState(`${cycle}.description`).invalid}
                />
              </div>
            </fieldset>
          )
        })}
      </div>
    </EditorDialog>
  )
}
