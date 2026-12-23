import { zodResolver } from '@hookform/resolvers/zod'
import { useQueryClient } from '@tanstack/react-query'
import { KeyRound, Plus, Save, Trash2 } from 'lucide-react'
import { useRef } from 'react'
import { useFieldArray, useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'

import { yuan } from './canvas/product-form'
import { useOperation, write } from './lib/api'
import {
  baseAddress,
  epaySchema,
  type EpayForm,
  type EpaySettings,
} from './lib/epay'
import { useOperationConfirm } from './use-operation-confirm'

const endpoint = '/api/operation/billing/epay'

// The console only mounts this query for a root operator.
export function Epay(props: { uid: number }) {
  const { t } = useTranslation()
  const query = useOperation<EpaySettings>(endpoint, props.uid)
  if (query.error) return <p role='alert'>{query.error.message}</p>
  if (!query.data) return <p>{t('Loading...')}</p>
  return (
    <EpayEditor
      key={`${props.uid}:${query.data.Revision}`}
      uid={props.uid}
      config={query.data}
    />
  )
}

// A new revision resets the draft. The write-only key stays out of query and mutation caches.
function EpayEditor(props: { uid: number; config: EpaySettings }) {
  const { t } = useTranslation()
  const { confirm, dialog } = useOperationConfirm()
  const client = useQueryClient()
  const key = useRef<HTMLInputElement>(null)
  const current = props.config
  const {
    register,
    control,
    handleSubmit,
    setError,
    formState: { errors, isSubmitting },
  } = useForm<EpayForm>({
    resolver: zodResolver(epaySchema),
    defaultValues: {
      Enabled: current.Enabled,
      Compliance: current.Compliance,
      Address: current.Address ?? '',
      Merchant: current.Merchant ?? '',
      PublicURL: current.PublicURL ?? '',
      CallbackURL: current.CallbackURL ?? '',
      Methods: (current.Methods ?? []).join(', '),
      Prices: Object.entries(current.Prices ?? {}).map(([points, fen]) => ({
        points,
        fen: String(fen),
      })),
      Reason: '',
    },
  })
  const prices = useFieldArray({ control, name: 'Prices' })
  const [enabled, site, callback] = useWatch({
    control,
    name: ['Enabled', 'PublicURL', 'CallbackURL'],
  })
  const publicURL = baseAddress(site)
  const notifyURL = baseAddress(callback) || publicURL
  const fields = [
    ['Address', t('Epay endpoint')],
    ['Merchant', t('Epay merchant ID')],
    ['PublicURL', t('Public site URL')],
    ['CallbackURL', t('Callback base URL (optional)')],
    ['Methods', t('Payment methods (comma-separated)')],
  ] as const

  // 核对商户、密钥和档位后展示支付摘要，密码框的值仅在确认后写入请求。
  async function submit(values: EpayForm) {
    const input = key.current
    if (!input) return
    const changed =
      baseAddress(values.Address) !== baseAddress(current.Address) ||
      values.Merchant !== current.Merchant
    const needsKey =
      (current.HasKey && changed) || (values.Enabled && !current.HasKey)
    if (
      (needsKey && !input.value) ||
      (input.value &&
        (input.value.trim() !== input.value ||
          new TextEncoder().encode(input.value).length < 16))
    ) {
      input.focus()
      setError('root', {
        message: t(
          'Enter a key of at least 16 bytes without surrounding spaces.'
        ),
      })
      return
    }
    if (values.Enabled && !values.Prices.length) {
      setError('root', {
        message: t('Add at least one price tier before enabling payments.'),
      })
      return
    }
    const methods = [
      ...new Set(
        values.Methods.split(',')
          .map((method) => method.trim())
          .filter(Boolean)
      ),
    ]
    // 摘要和提交共用校验后的分值，按积分数比对新增、调价与移除的档位。
    const pricesByPoints = new Map(
      values.Prices.map((item) => [item.points, Number(item.fen)])
    )
    const tiers = new Set([
      ...Object.keys(current.Prices ?? {}),
      ...pricesByPoints.keys(),
    ])
    const changes = []
    for (const points of tiers) {
      const before = current.Prices?.[points]
      const after = pricesByPoints.get(points)
      if (before === after) continue
      changes.push({
        label: `${points} ${t('Points')}`,
        before: before === undefined ? '—' : `¥${yuan(before)}`,
        value: after === undefined ? t('Remove') : `¥${yuan(after)}`,
      })
    }
    const accepted = await confirm({
      title: t('Save Epay settings?'),
      confirmLabel: t('Save changes'),
      rows: [
        {
          label: t('Status'),
          value: values.Enabled ? t('On') : t('Off'),
          before: current.Enabled ? t('On') : t('Off'),
        },
        {
          label: t('Payment methods'),
          value: methods.join(', ') || '—',
          before: current.Methods?.join(', ') || '—',
        },
        {
          label: t('Price tiers'),
          value: t('{{count}} items', { count: values.Prices.length }),
          before: t('{{count}} items', {
            count: Object.keys(current.Prices ?? {}).length,
          }),
        },
        ...changes,
        { label: t('Reason'), value: values.Reason },
        ...(input.value
          ? [{ label: t('Epay secret key'), value: t('Set new key') }]
          : []),
      ],
    })
    if (!accepted) return
    try {
      const saved: EpaySettings = await write(endpoint, {
        ...values,
        Revision: current.Revision,
        Confirm: true,
        Key: input.value,
        Address: baseAddress(values.Address),
        PublicURL: baseAddress(values.PublicURL),
        CallbackURL: baseAddress(values.CallbackURL),
        Methods: methods,
        Prices: Object.fromEntries(pricesByPoints),
      })
      client.setQueryData(['operation', props.uid, endpoint], saved)
      void client.invalidateQueries({ queryKey: ['operation', props.uid] })
      toast.success(t('Saved'))
    } catch {
      // Do not keep the HTTP error object, which may contain the original request.
      setError('root', { message: t('Request failed') })
    } finally {
      input.value = ''
    }
  }

  const form = (
    <form
      className='bg-card @container rounded-xl border p-4 wrap-anywhere sm:p-5'
      onSubmit={handleSubmit(submit)}
      autoComplete='off'
    >
      <fieldset className='min-w-0 space-y-5' disabled={isSubmitting}>
        <legend className='sr-only'>{t('Epay gateway')}</legend>
        <div className='space-y-1'>
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <h2 className='flex items-center gap-2 text-base font-semibold'>
              {t('Basic information')}
              <span className='text-muted-foreground text-xs font-normal tabular-nums'>
                v{current.Revision}
              </span>
            </h2>
            <label className='flex min-h-8 cursor-pointer items-center gap-2 text-sm font-medium'>
              <input
                type='checkbox'
                className='accent-primary size-4'
                {...register('Enabled')}
              />
              {t('Enable Epay payments')}
            </label>
          </div>
          <p className='text-muted-foreground text-sm'>
            {t(
              'Use only test credentials in test environments. Enter HTTPS base URLs without credentials, query strings or fragments.'
            )}
          </p>
        </div>
        <FieldGroup className='grid gap-4 @xl:grid-cols-2'>
          {fields.map(([name, label]) => (
            <Field key={name} className='min-w-0' data-invalid={!!errors[name]}>
              <FieldLabel htmlFor={name}>{label}</FieldLabel>
              <Input
                id={name}
                {...register(name)}
                aria-invalid={!!errors[name]}
                required={enabled && name !== 'CallbackURL'}
              />
            </Field>
          ))}
          <Field className='min-w-0'>
            <FieldLabel
              htmlFor='epay-key'
              className='flex flex-wrap items-center gap-1.5'
            >
              <KeyRound aria-hidden className='text-muted-foreground size-4' />
              {t('Epay secret key')}
              <span className='bg-muted rounded-md px-2 text-xs leading-5 font-normal'>
                {current.HasKey ? t('Key configured') : t('No key set')}
              </span>
            </FieldLabel>
            <Input
              id='epay-key'
              ref={key}
              type='password'
              autoComplete='new-password'
              aria-describedby='epay-key-hint'
            />
            <p id='epay-key-hint' className='text-muted-foreground text-xs'>
              {t(
                'Leave blank to keep the key. Re-enter it when changing the gateway or merchant.'
              )}
            </p>
          </Field>
        </FieldGroup>
        <dl className='bg-muted/50 grid gap-x-4 gap-y-1 rounded-lg p-3 font-mono text-xs leading-5 @sm:grid-cols-[auto_1fr]'>
          <dt className='text-muted-foreground'>notify_url</dt>
          <dd className='select-all'>
            {notifyURL ? `${notifyURL}/api/user/epay/notify` : '—'}
          </dd>
          <dt className='text-muted-foreground'>return_url</dt>
          <dd className='select-all'>
            {publicURL ? `${publicURL}/wallet?show_history=true` : '—'}
          </dd>
        </dl>
        <section className='space-y-3 border-y py-5'>
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <h2 className='flex items-baseline gap-2 font-semibold'>
              {t('Price tiers')}
              <span className='text-muted-foreground text-xs font-normal'>
                {t('{{count}} items', { count: prices.fields.length })}
              </span>
            </h2>
            <Button
              type='button'
              variant='outline'
              onClick={() => prices.append({ points: '', fen: '' })}
            >
              <Plus aria-hidden />
              {t('Add price tier')}
            </Button>
          </div>
          <FieldGroup className='grid gap-x-8 gap-y-3 @3xl:grid-cols-2'>
            {prices.fields.map((tier, index) => (
              <div
                key={tier.id}
                className='grid min-w-0 grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto] items-end gap-2 tabular-nums'
              >
                <Field>
                  <FieldLabel htmlFor={`points-${tier.id}`}>
                    {t('Points')}
                  </FieldLabel>
                  <Input
                    id={`points-${tier.id}`}
                    inputMode='numeric'
                    required
                    {...register(`Prices.${index}.points`)}
                    aria-invalid={!!errors.Prices?.[index]?.points}
                  />
                </Field>
                <Field>
                  <FieldLabel htmlFor={`fen-${tier.id}`}>
                    {t('Price (CNY fen)')}
                  </FieldLabel>
                  <Input
                    id={`fen-${tier.id}`}
                    inputMode='numeric'
                    required
                    {...register(`Prices.${index}.fen`)}
                    aria-invalid={!!errors.Prices?.[index]?.fen}
                  />
                </Field>
                <Button
                  variant='ghost'
                  className='text-muted-foreground hover:text-destructive'
                  type='button'
                  size='icon'
                  title={t('Remove')}
                  aria-label={`${t('Remove')} · ${t('Price tiers')} ${index + 1}`}
                  onClick={() => prices.remove(index)}
                >
                  <Trash2 aria-hidden />
                </Button>
              </div>
            ))}
          </FieldGroup>
          {errors.Prices && (
            <p role='alert' className='text-destructive text-sm'>
              {t(
                'Use positive integers for points and prices. Each point amount must be unique.'
              )}
            </p>
          )}
        </section>
        <label className='flex min-h-8 cursor-pointer items-center gap-2 text-sm'>
          <input
            className='accent-primary size-4 shrink-0'
            type='checkbox'
            required={enabled}
            {...register('Compliance')}
          />
          {t(
            'I confirm that this payment setup meets the compliance requirements (v1).'
          )}
        </label>
        <Field>
          <FieldLabel htmlFor='epay-reason'>{t('Reason')}</FieldLabel>
          <Input
            id='epay-reason'
            required
            {...register('Reason')}
            aria-invalid={!!errors.Reason}
          />
        </Field>
        {Object.keys(errors).length > 0 && (
          <p role='alert' className='text-destructive text-sm'>
            {errors.root?.message ||
              t(
                'Check the highlighted fields. Use a reason of up to 500 bytes.'
              )}
          </p>
        )}
        <div className='flex justify-end'>
          <Button type='submit' disabled={isSubmitting}>
            <Save aria-hidden />
            {t('Save changes')}
          </Button>
        </div>
      </fieldset>
    </form>
  )
  return (
    <>
      {form}
      {dialog}
    </>
  )
}
