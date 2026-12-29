import { zodResolver } from '@hookform/resolvers/zod'
import { useBlocker } from '@tanstack/react-router'
import { useId, useState } from 'react'
import { Controller, useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'

import type { OperationRow } from '../OperationDialog'
import { ConfigHistory } from './ConfigHistory'
import { Field } from './Fields'
import { benefits, type EditorProps, qrLink } from './schema'

// 二维码只加载合法的 HTTPS 地址，失效时保留邮箱和地址输入。
function Preview(props: { url: string }) {
  const { t } = useTranslation()
  const [failed, setFailed] = useState(false)
  if (!props.url || !qrLink.safeParse(props.url).success) return null
  if (failed) {
    return (
      <p role='alert' className='text-destructive text-sm'>
        {t('QR image unavailable')}
      </p>
    )
  }
  return (
    <img
      className='size-28 rounded-md border object-contain'
      alt={t('Support QR code')}
      src={props.url}
      referrerPolicy='no-referrer'
      onError={() => setFailed(true)}
    />
  )
}

// 注册礼、每日首登和客服同组发布，关闭开关仍保留金额和期限。
export function Benefits(props: EditorProps<'benefits'>) {
  const { t } = useTranslation()
  const hintId = useId()
  const {
    register,
    control,
    handleSubmit,
    formState: { errors, isDirty },
  } = useForm({
    defaultValues: props.data,
    resolver: zodResolver(benefits),
  })
  useBlocker({
    shouldBlockFn: () =>
      isDirty && !window.confirm(t('Discard unsaved changes?')),
    enableBeforeUnload: isDirty,
  })
  const [url, setUrl] = useState(props.data.support.qr_url)
  const email = useWatch({ control, name: 'support.email' })
  const pointsHint = t('Enter a positive whole number up to 9007199254740991.')
  const row =
    'grid min-w-0 gap-3 p-4 @xl:p-5 @3xl:grid-cols-[minmax(0,1fr)_minmax(0,2fr)] @3xl:gap-8'
  const grid = 'grid min-w-0 items-start gap-3 @xl:grid-cols-2 @xl:gap-4'
  const gifts = [
    {
      kind: 'register',
      title: t('Registration gift'),
      points: t('Registration points'),
    },
    {
      kind: 'login',
      title: t('Daily sign-in gift'),
      points: t('Daily points'),
    },
  ] as const
  // 只核对改动的配置组。赠分同时显示开关，避免把停发期间保留的金额当作实际发放量。
  const submit = handleSubmit((next) => {
    const current = props.data
    const rows: OperationRow[] = []
    const notes: string[] = []
    for (const { kind, title, points } of gifts) {
      const enabled = `${kind}_enabled` as const
      const key = `${kind}_points` as const
      const daysChanged =
        kind === 'register' && current.register_days !== next.register_days
      if (
        !daysChanged &&
        current[enabled] === next[enabled] &&
        current[key] === next[key]
      ) {
        continue
      }
      rows.push(
        {
          label: title,
          before: current[enabled] ? t('On') : t('Off'),
          value: next[enabled] ? t('On') : t('Off'),
        },
        { label: points, before: current[key], value: next[key] }
      )
      if (kind === 'register') {
        rows.push({
          label: t('Validity in days'),
          before: current.register_days,
          value: next.register_days,
        })
      }
    }
    if (rows.length) {
      notes.push(
        t(
          'New gift rules apply to future registrations and sign-ins. Existing points keep their original expiry.'
        )
      )
    }
    if (current.non_member_concurrency !== next.non_member_concurrency) {
      rows.push({
        label: t('Concurrent tasks for non-members and expired members'),
        before: current.non_member_concurrency,
        value: next.non_member_concurrency,
      })
    }
    if (current.non_member_storage_gb !== next.non_member_storage_gb) {
      rows.push({
        label: t('Storage (GB)'),
        before: current.non_member_storage_gb,
        value: next.non_member_storage_gb,
      })
    }
    const contacts = (
      [
        { key: 'email', label: t('Support email') },
        { key: 'qr_url', label: t('QR image URL') },
      ] as const
    ).filter(({ key }) => current.support[key] !== next.support[key])
    for (const { key, label } of contacts) {
      rows.push({
        label,
        before: current.support[key] || t('Hidden'),
        value: next.support[key] || t('Hidden'),
      })
    }
    if (contacts.length) {
      notes.push(
        t('Users will see the updated contact details after refreshing.')
      )
    }
    props.confirm(next, { rows, description: notes.join(' ') })
  })
  return (
    <form noValidate onSubmit={submit} className='divide-y'>
      <header className='flex flex-wrap items-center gap-2 p-4 @xl:px-5'>
        <h2 className='font-semibold'>{t('Gifts and support')}</h2>
        <span className='text-muted-foreground text-xs'>
          v{props.data.revision}
        </span>
        <ConfigHistory uid={props.uid} kind='benefits' />
        <Button
          className='max-sm:min-h-11'
          size='lg'
          type='submit'
          disabled={!props.writable || !isDirty}
        >
          {t('Save changes')}
        </Button>
      </header>
      <fieldset
        disabled={!props.writable}
        className='min-w-0 divide-y wrap-anywhere'
      >
        {gifts.map(({ kind, title, points }) => {
          const key = `${kind}_points` as const
          return (
            <div className={row} key={kind}>
              <div className='space-y-1.5'>
                <div className='flex items-center justify-between gap-4 @xl:justify-start'>
                  <h3 className='text-sm font-semibold'>{title}</h3>
                  <Controller
                    control={control}
                    name={`${kind}_enabled`}
                    render={({ field }) => (
                      <Switch
                        aria-label={title}
                        aria-describedby={`${hintId}-${kind}`}
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    )}
                  />
                </div>
                <div
                  id={`${hintId}-${kind}`}
                  className='text-muted-foreground space-y-1.5 text-sm leading-relaxed'
                >
                  <p>
                    {kind === 'register'
                      ? t('Granted once per new account.')
                      : t(
                          'Granted on first sign-in each day. Expires at midnight Beijing time.'
                        )}
                  </p>
                  {kind === 'login' && (
                    <p>
                      {t(
                        'This gift is independent of daily login campaigns. Users can receive both rewards.'
                      )}
                    </p>
                  )}
                </div>
              </div>
              <div className={grid}>
                <Field
                  label={points}
                  inputMode='numeric'
                  error={errors[key] && pointsHint}
                  {...register(key)}
                />
                {kind === 'register' && (
                  <Field
                    label={t('Validity in days')}
                    type='number'
                    min={1}
                    max={36500}
                    error={errors.register_days && t('Enter 1 to 36500 days.')}
                    {...register('register_days', { valueAsNumber: true })}
                  />
                )}
              </div>
            </div>
          )
        })}
        <div className={row}>
          <div>
            <h3 className='text-sm font-semibold'>{t('Non-member limits')}</h3>
          </div>
          <div className={grid}>
            <Field
              label={t('Concurrent tasks')}
              type='number'
              min={1}
              max={4}
              error={
                errors.non_member_concurrency &&
                t('Enter an integer from 1 to 4.')
              }
              {...register('non_member_concurrency', { valueAsNumber: true })}
            />
            <Field
              label={t('Storage (GB)')}
              type='number'
              min={0}
              error={
                errors.non_member_storage_gb &&
                t('Enter a non-negative integer.')
              }
              {...register('non_member_storage_gb', { valueAsNumber: true })}
            />
          </div>
        </div>
        <div className={row}>
          <div>
            <h3 className='text-sm font-semibold'>{t('Contact support')}</h3>
            <p className='text-muted-foreground mt-1.5 text-sm leading-relaxed'>
              {t('Leave a contact method blank to hide it.')}
            </p>
          </div>
          <div className={grid}>
            <div className='min-w-0 space-y-3'>
              <Field
                label={t('QR image URL')}
                type='url'
                placeholder='https://'
                error={
                  errors.support?.qr_url &&
                  t('Use an HTTPS URL without credentials or spaces.')
                }
                {...register('support.qr_url', {
                  onBlur: (event) => setUrl(event.target.value),
                })}
              />
              <Preview key={url} url={url} />
            </div>
            <div className='min-w-0 space-y-3'>
              <Field
                label={t('Support email')}
                type='email'
                error={
                  errors.support?.email && t('Enter one valid email address.')
                }
                {...register('support.email')}
              />
              {email && !errors.support?.email && (
                <span className='text-muted-foreground block text-sm break-all'>
                  {email}
                </span>
              )}
            </div>
          </div>
        </div>
      </fieldset>
    </form>
  )
}
