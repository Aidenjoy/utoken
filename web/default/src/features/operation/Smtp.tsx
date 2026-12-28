import { useQueryClient } from '@tanstack/react-query'
import { LoaderCircle } from 'lucide-react'
import { useRef, useState } from 'react'
import { useForm, useWatch, type UseFormReturn } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { isValidEmail } from '@/features/auth/lib/validation'

import { useOperation, write } from './lib/api'
import { selectClass } from './lib/schema'
import { useOperationConfirm } from './use-operation-confirm'

// 查询缓存只保存服务端返回的脱敏配置，表单也不注册密码字段。
type MailFields = {
  Server: string
  Port: number
  From: string
  Account: string
  ForceLogin: boolean
  PublicURL: string
}
type MailConfig = MailFields & {
  Revision: number
  SSL: boolean
  HasPassword: boolean
  Source: 'database' | 'environment' | 'legacy' | 'none'
  Configured: boolean
}
type MailDraft = MailFields & { Encryption: 'TLS' | 'STARTTLS' }

// 超管切换账号或配置版本时丢弃旧草稿和密码。
export function Smtp({ uid }: { uid: number }) {
  const { t } = useTranslation()
  const { data, error } = useOperation<MailConfig>('smtp', uid)
  const test = useForm<{ Email: string }>()
  if (error) return <p role='alert'>{error.message}</p>
  if (!data) return <p role='status'>{t('Loading...')}</p>
  return <MailEditor key={data.Revision} current={data} uid={uid} test={test} />
}

// 保存和试发各自校验输入，试发始终引用已保存的配置版本。
function MailEditor({
  current,
  uid,
  test,
}: {
  current: MailConfig
  uid: number
  test: UseFormReturn<{ Email: string }>
}) {
  const { t } = useTranslation()
  const { confirm, dialog } = useOperationConfirm()
  const client = useQueryClient()
  const password = useRef<HTMLInputElement>(null)
  const [hasInput, setHasInput] = useState(false)
  const {
    register,
    control,
    handleSubmit,
    formState: { isDirty, dirtyFields, isSubmitting },
  } = useForm<MailDraft>({
    defaultValues: {
      Server: current.Server,
      Port: current.Port || (current.SSL ? 465 : 587),
      Encryption: current.SSL ? 'TLS' : 'STARTTLS',
      From: current.From,
      Account: current.Account,
      ForceLogin: current.ForceLogin,
      PublicURL: current.PublicURL,
    },
  })
  const [account, forceLogin] = useWatch({
    control,
    name: ['Account', 'ForceLogin'],
  })
  const sender = isValidEmail(account) ? account : ''
  const sending = test.formState.isSubmitting
  const busy = isSubmitting || sending
  const changed = isDirty || hasInput
  const canTest = current.Configured && !changed
  const canSave = changed || current.Source !== 'database'
  const needsPassword =
    !!account &&
    (!current.HasPassword ||
      dirtyFields.Server ||
      dirtyFields.Port ||
      dirtyFields.Encryption ||
      dirtyFields.Account)
  const source = {
    database: t('Database'),
    environment: t('Environment variables'),
    legacy: t('Legacy settings'),
    none: '',
  }[current.Source]

  // 只核对非敏感字段，密码仅在提交时传递，保存成功后清空。
  async function save({ Encryption, ...fields }: MailDraft) {
    const input = password.current
    if (!input || busy || !canSave) return
    if (!fields.From) fields.From = sender
    const clearPassword = current.HasPassword && !fields.Account && !input.value
    const accepted = await confirm({
      title: t('Save SMTP settings?'),
      description:
        current.Source !== 'database'
          ? t(
              'Saved settings take priority over environment variables and legacy settings.'
            )
          : undefined,
      confirmLabel: t('Save changes'),
      rows: [
        { label: t('SMTP server'), value: `${fields.Server}:${fields.Port}` },
        { label: t('Encryption'), value: Encryption },
        { label: t('Sender email'), value: fields.From },
        { label: t('SMTP username'), value: fields.Account || '—' },
        ...(clearPassword || input.value
          ? [
              {
                label: t('Password'),
                value: clearPassword ? t('Clear') : t('Use new password'),
              },
            ]
          : []),
        {
          label: t('Use LOGIN authentication'),
          value: fields.ForceLogin ? t('On') : t('Off'),
        },
        {
          label: t('Public site URL'),
          value: fields.PublicURL || '—',
        },
      ],
    })
    if (!accepted) return
    try {
      const saved: MailConfig = await write(
        'smtp',
        {
          ...fields,
          SSL: Encryption === 'TLS',
          Revision: current.Revision,
          Confirm: true,
          ClearPassword: clearPassword,
          Password: input.value,
        },
        true
      )
      input.value = ''
      setHasInput(false)
      client.setQueryData(['operation', uid, 'smtp'], saved)
      toast.success(t('Saved'))
    } catch (error) {
      toast.error(error instanceof Error ? error.message : t('Request failed'))
    }
  }

  // 试发请求只携带收件人和版本，防止未保存的草稿被误用。
  async function send({ Email }: { Email: string }) {
    if (busy || !canTest || password.current?.value) return
    try {
      await write(
        'smtp/test',
        { Email, Revision: current.Revision, Confirm: true },
        true
      )
      toast.success(t('Test email sent.'))
    } catch (error) {
      toast.error(error instanceof Error ? error.message : t('Request failed'))
    }
  }

  return (
    <section className='bg-card @container mb-5 space-y-4 rounded-xl border p-4 wrap-anywhere @lg:px-6 @lg:py-5'>
      <div className='flex flex-wrap items-baseline justify-between gap-2'>
        <h2 className='text-base font-semibold'>{t('Outgoing mail (SMTP)')}</h2>
        <span className='text-muted-foreground text-sm'>
          {source && `${source} · `}
          {current.Configured ? t('Configured') : t('Not configured')}
        </span>
      </div>
      <form onSubmit={handleSubmit(save)} autoComplete='off'>
        <fieldset className='min-w-0 space-y-4' disabled={busy}>
          <FieldGroup className='grid gap-4 @xl:grid-cols-2 [&_input]:h-9'>
            <Field>
              <FieldLabel htmlFor='smtp-host'>{t('SMTP server')}</FieldLabel>
              <Input
                id='smtp-host'
                required
                pattern='[^\s\/?#@]+'
                placeholder='smtp.example.com'
                {...register('Server')}
              />
            </Field>
            <div className='grid min-w-0 grid-cols-2 gap-4'>
              <Field>
                <FieldLabel htmlFor='smtp-port'>{t('Port')}</FieldLabel>
                <Input
                  id='smtp-port'
                  required
                  type='number'
                  min={1}
                  max={65535}
                  {...register('Port', { valueAsNumber: true })}
                />
              </Field>
              <Field>
                <FieldLabel htmlFor='smtp-encryption'>
                  {t('Encryption')}
                </FieldLabel>
                <select
                  id='smtp-encryption'
                  className={selectClass}
                  {...register('Encryption')}
                >
                  <option value='TLS'>TLS</option>
                  <option value='STARTTLS'>STARTTLS</option>
                </select>
              </Field>
            </div>
            <Field>
              <FieldLabel htmlFor='smtp-from'>{t('Sender email')}</FieldLabel>
              <Input
                id='smtp-from'
                type='email'
                required={!sender}
                maxLength={128}
                placeholder={sender || 'noreply@example.com'}
                {...register('From')}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor='smtp-public'>
                {t('Password reset site URL (optional)')}
              </FieldLabel>
              <Input
                id='smtp-public'
                type='url'
                pattern='https://[^\/\s?#@]+/?'
                placeholder='https://example.com'
                {...register('PublicURL')}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor='smtp-account'>
                {t('SMTP username')}
              </FieldLabel>
              <Input
                id='smtp-account'
                required={hasInput || forceLogin}
                aria-describedby='smtp-hint'
                {...register('Account')}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor='smtp-password'>
                {t('SMTP password or app password')}
              </FieldLabel>
              <Input
                id='smtp-password'
                type='password'
                autoComplete='new-password'
                aria-describedby='smtp-hint'
                ref={password}
                required={needsPassword}
                onChange={(e) => setHasInput(!!e.target.value)}
              />
            </Field>
          </FieldGroup>
          <p id='smtp-hint' className='text-muted-foreground text-sm'>
            {current.HasPassword && account
              ? t(
                  'Leave blank to keep the password. Re-enter it if you change the server, port, encryption or username.'
                )
              : t(
                  'Leave both username and password blank for unauthenticated SMTP.'
                )}
          </p>
          <div className='flex flex-wrap items-center justify-between gap-3'>
            <label className='flex min-h-9 cursor-pointer items-center gap-2 text-sm'>
              <input
                className='accent-primary size-4'
                type='checkbox'
                {...register('ForceLogin')}
              />
              {t('Use LOGIN authentication')}
            </label>
            <Button type='submit' className='h-9' disabled={busy || !canSave}>
              {isSubmitting && !dialog && (
                <LoaderCircle
                  aria-hidden
                  className='motion-safe:animate-spin'
                />
              )}
              {t('Save configuration')}
            </Button>
          </div>
        </fieldset>
      </form>
      <form
        onSubmit={test.handleSubmit(send)}
        className='space-y-2 border-t pt-4'
      >
        <fieldset
          className='grid min-w-0 items-center gap-3 @lg:grid-cols-[auto_minmax(0,28rem)_auto] @lg:justify-start'
          disabled={busy || !canTest}
        >
          <FieldLabel htmlFor='smtp-recipient'>
            {t('Test recipient')}
          </FieldLabel>
          <Input
            id='smtp-recipient'
            className='h-9'
            required
            type='email'
            maxLength={128}
            {...test.register('Email')}
          />
          <Button
            type='submit'
            variant='outline'
            className='h-9'
            disabled={busy || !canTest}
          >
            {sending && (
              <LoaderCircle aria-hidden className='motion-safe:animate-spin' />
            )}
            {t('Send test email')}
          </Button>
        </fieldset>
        {!canTest && (
          <p role='status' className='text-muted-foreground text-sm'>
            {t('Save the SMTP settings before sending a test email.')}
          </p>
        )}
      </form>
      {dialog}
    </section>
  )
}
