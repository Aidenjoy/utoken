import { zodResolver } from '@hookform/resolvers/zod'
import { useQueryClient } from '@tanstack/react-query'
import { useRef } from 'react'
import { useFieldArray, useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'

import { useOperation, write } from './lib/api'
import {
  baseAddress,
  epaySchema,
  type EpayForm,
  type EpaySettings,
} from './lib/epay'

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

  // Validate against the loaded merchant before confirming. Never stringify a secret in the prompt.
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
    if (
      !window.confirm(
        `${t('Confirm this operation?')}\n${t('Epay gateway')} · ${values.Enabled ? t('On') : t('Off')}\n${values.Reason}`
      )
    ) {
      return
    }
    try {
      const saved: EpaySettings = await write(endpoint, {
        ...values,
        Revision: current.Revision,
        Confirm: true,
        Key: input.value,
        Address: baseAddress(values.Address),
        PublicURL: baseAddress(values.PublicURL),
        CallbackURL: baseAddress(values.CallbackURL),
        Methods: [
          ...new Set(
            values.Methods.split(',')
              .map((method) => method.trim())
              .filter(Boolean)
          ),
        ],
        Prices: Object.fromEntries(
          values.Prices.map((tier) => [tier.points, Number(tier.fen)])
        ),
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

  return (
    <form
      className='bg-card rounded-xl border p-5'
      onSubmit={handleSubmit(submit)}
      autoComplete='off'
    >
      <fieldset className='min-w-0 space-y-5' disabled={isSubmitting}>
        <legend className='font-semibold'>
          {t('Epay gateway')} · v{current.Revision}
        </legend>
        <p className='text-muted-foreground text-sm'>
          {t(
            'Use only test credentials in test environments. Enter HTTPS base URLs without credentials, query strings or fragments.'
          )}
        </p>
        <FieldGroup className='grid gap-4 md:grid-cols-2'>
          {fields.map(([name, label]) => (
            <Field key={name} data-invalid={!!errors[name]}>
              <FieldLabel htmlFor={name}>{label}</FieldLabel>
              <Input
                id={name}
                {...register(name)}
                aria-invalid={!!errors[name]}
                required={enabled && name !== 'CallbackURL'}
              />
            </Field>
          ))}
          <Field>
            <FieldLabel htmlFor='epay-key'>
              {t('Epay secret key')} ·{' '}
              {current.HasKey ? t('Key configured') : t('No key set')}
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
        <div className='bg-muted/50 space-y-1 rounded-lg p-3 text-sm break-all'>
          <p>
            notify_url · {notifyURL ? `${notifyURL}/api/user/epay/notify` : '—'}
          </p>
          <p>
            return_url ·{' '}
            {publicURL ? `${publicURL}/wallet?show_history=true` : '—'}
          </p>
        </div>
        <FieldGroup className='gap-3'>
          {prices.fields.map((tier, index) => (
            <div
              key={tier.id}
              className='grid grid-cols-[1fr_1fr_auto] items-end gap-3'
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
                variant='outline'
                type='button'
                onClick={() => prices.remove(index)}
              >
                {t('Remove')}
              </Button>
            </div>
          ))}
          <Button
            className='w-fit'
            type='button'
            variant='outline'
            onClick={() => prices.append({ points: '', fen: '' })}
          >
            {t('Add price tier')}
          </Button>
          {errors.Prices && (
            <p role='alert' className='text-destructive text-sm'>
              {t(
                'Use positive integers for points and prices. Each point amount must be unique.'
              )}
            </p>
          )}
        </FieldGroup>
        <div className='flex flex-wrap gap-4 text-sm'>
          <label className='flex items-center gap-2'>
            <input type='checkbox' {...register('Enabled')} />
            {t('Enable Epay payments')}
          </label>
          <label className='flex items-center gap-2'>
            <input
              type='checkbox'
              required={enabled}
              {...register('Compliance')}
            />
            {t(
              'I confirm that this payment setup meets the compliance requirements (v1).'
            )}
          </label>
        </div>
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
        <Button type='submit' disabled={isSubmitting}>
          {t('Save changes')}
        </Button>
      </fieldset>
    </form>
  )
}
