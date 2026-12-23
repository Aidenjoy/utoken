import { zodResolver } from '@hookform/resolvers/zod'
import { useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import type { z } from 'zod'

import { Textarea } from '@/components/ui/textarea'

import { EditorDialog, Field } from './Fields'
import {
  cents,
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

// 只提交可编辑列，用户端的到账量和立省金额由当前服务端版本重新生成。
export function PackEditor(props: Props) {
  const { t } = useTranslation()
  const { items } = props.data
  const active = items.find((item) => item.id === props.id)
  const {
    register,
    handleSubmit,
    setError,
    formState: { errors },
  } = useForm({
    resolver: zodResolver(packForm),
    defaultValues: {
      id: props.id,
      name: active?.name ?? '',
      paid: active?.paid_points ?? '',
      bonus: active?.bonus_points ?? '0',
      years: active?.valid_years ?? 2,
      price: active ? yuan(active.price_cents) : '',
      original: active ? yuan(active.original_cents) : '',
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
      price_cents: cents(values.price),
      original_cents: cents(values.original),
      valid_years: values.years,
      renew_cents: null,
      period_points: '0',
      rank: 0,
      concurrency: 0,
      storage_gb: 0,
      models: [],
      tag: '',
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
      <div className='grid gap-4 sm:grid-cols-2'>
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
          label={t('Current price (CNY)')}
          inputMode='decimal'
          error={
            errors.price &&
            t('Enter a positive price with up to two decimal places.')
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
  const id = useWatch({ control, name: 'id' })
  const titles = {
    year: t('Annual plan'),
    quarter: t('Quarterly plan'),
    month: t('Monthly plan'),
  }
  const validPrice = t('Enter a positive price with up to two decimal places.')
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
    const tier = cycles.map((cycle): Product => {
      const entry = values[cycle]
      return {
        id: values.id,
        name: values.name,
        rank: values.rank,
        kind: 'plan',
        cycle,
        tag: entry.tag,
        price_cents: cents(entry.price),
        original_cents: cents(entry.original),
        renew_cents:
          values.id === 'supreme' && cycle === 'year'
            ? null
            : cents(entry.renew),
        period_points: entry.points,
        concurrency: entry.concurrency,
        storage_gb: entry.storage,
        models: modelList(entry.models),
        paid_points: '0',
        bonus_points: '0',
        valid_years: 0,
      }
    })
    props.confirm(
      { ...props.data, items: replaceTier(items, tier) },
      tierReview(t, tier, rows)
    )
  })
  return (
    <EditorDialog
      title={active ? t('Edit membership tier') : t('Add membership tier')}
      close={props.close}
      onSubmit={submit}
    >
      <div className='grid gap-3 sm:grid-cols-3'>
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
      <p className='text-muted-foreground text-xs'>
        {t(
          'Enter one model ID per line. An empty list adds no limits. Model access still requires authorization.'
        )}
      </p>
      <div className='grid gap-4 border-t pt-4 md:grid-cols-3'>
        {cycles.map((cycle) => {
          const once = cycle === 'year' && id === 'supreme'
          const e = errors[cycle]
          return (
            <fieldset key={cycle} className='min-w-0 space-y-3'>
              <legend className='mb-2 font-semibold'>{titles[cycle]}</legend>
              <Field
                label={t('Tier tagline')}
                error={e?.tag && t('Enter a label up to 128 bytes.')}
                {...register(`${cycle}.tag`)}
              />
              <Field
                label={t('Current price (CNY)')}
                inputMode='decimal'
                error={e?.price && validPrice}
                {...register(`${cycle}.price`)}
              />
              <Field
                label={t('Original price (CNY)')}
                inputMode='decimal'
                error={
                  e?.original &&
                  t('Original price must cover the current price.')
                }
                {...register(`${cycle}.original`)}
              />
              {once ? (
                <Field
                  label={t('Renewal price (CNY)')}
                  disabled
                  value={t('One-time purchase')}
                />
              ) : (
                <Field
                  label={t('Renewal price (CNY)')}
                  inputMode='decimal'
                  error={e?.renew && validPrice}
                  {...register(`${cycle}.renew`)}
                />
              )}
              <Field
                label={t('Points per period')}
                inputMode='numeric'
                error={
                  e?.points &&
                  t('Enter a positive integer within the total points limit.')
                }
                {...register(`${cycle}.points`)}
              />
              <div className='grid gap-2 sm:grid-cols-2'>
                <Field
                  label={t('Concurrency')}
                  type='number'
                  min={id === 'standard' ? 5 : 1}
                  error={
                    e?.concurrency &&
                    (id === 'standard'
                      ? t(
                          'The Standard plan requires at least 5 concurrent tasks.'
                        )
                      : positive)
                  }
                  {...register(`${cycle}.concurrency`, { valueAsNumber: true })}
                />
                <Field
                  label={t('Storage (GB)')}
                  type='number'
                  min={1}
                  error={e?.storage && positive}
                  {...register(`${cycle}.storage`, { valueAsNumber: true })}
                />
              </div>
              <label className='block space-y-1.5 font-medium'>
                {t('Eligible models')}
                <Textarea
                  className='mt-1.5 font-normal'
                  rows={2}
                  aria-invalid={!!e?.models}
                  {...register(`${cycle}.models`)}
                />
              </label>
              {e?.models && (
                <p role='alert' className='text-destructive text-xs'>
                  {t('Model IDs must be 1–191 characters each.')}
                </p>
              )}
            </fieldset>
          )
        })}
      </div>
    </EditorDialog>
  )
}
