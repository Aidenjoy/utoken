import { useQueryClient } from '@tanstack/react-query'
import { type FormEvent, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useOperation, write } from '@/features/operation/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { useAuthRedirect } from './hooks/use-auth-redirect'

export type AccountPolicy = {
  Legacy: boolean
  Local: boolean
  Register: boolean
  Public: boolean
  MailReady: boolean
  Terms: string
  Privacy: string
  Rate: number
  TTL: number
  Attempts: number
  Revision: number
  Welcome: string
}

export type AccountView = {
  UserID: number
  Username: string
  Status: number
  Local: boolean
  Legacy: boolean
  Verified: boolean
  Sessions: { ID: string; Device: string; Method: string; CreateTime: string }[]
  Events: { ID: string; Action: string; Success: boolean; CreateTime: string }[]
}

type Mode = 'login' | 'register' | 'bind' | 'change' | 'reset'

export function AccountForm({
  mode,
  policy,
  redirectTo,
}: {
  mode: Mode
  policy: AccountPolicy
  redirectTo?: string
}) {
  const { t } = useTranslation()
  const [busy, setBusy] = useState(false)
  const { handleLoginSuccess } = useAuthRedirect()
  const bind = mode === 'bind',
    signup = mode === 'register',
    login = mode === 'login',
    change = mode === 'change'
  const names = {
    login: t('Sign in locally'),
    register: t('Register by email'),
    bind: t('Bind local credentials'),
    change: t('Change password'),
    reset: t('Reset password'),
  }
  async function run(form: HTMLFormElement, code: boolean) {
    if (busy) return
    const data = Object.fromEntries(new FormData(form))
    setBusy(true)
    try {
      if (code) {
        await write('/api/account/code', { Email: data.Email, Purpose: mode })
        toast.success(t('Check your inbox for the verification code'))
        return
      }
      const result = await write(`/api/account/${mode}`, {
        ...data,
        Accept: data.Accept === 'on',
      })
      if (signup || login) {
        if (signup) sessionStorage.removeItem('yh-invite')
        await handleLoginSuccess(result, redirectTo)
      } else {
        toast.success(t('Saved. Please sign in again.'))
        useAuthStore.getState().auth.reset()
        window.location.assign('/sign-in')
      }
    } catch (e) {
      toast.error(e instanceof Error ? e.message : t('Operation failed'))
    } finally {
      setBusy(false)
    }
  }
  return (
    <form
      className='grid gap-4 text-sm'
      onSubmit={(e: FormEvent<HTMLFormElement>) => {
        e.preventDefault()
        void run(e.currentTarget, false)
      }}
    >
      {bind && (
        <>
          <label>
            {t('Original username')}
            <Input name='Original' autoComplete='off' required />
          </label>
          <label>
            {t('Original password')}
            <Input
              name='OriginalPassword'
              type='password'
              autoComplete='off'
              required
            />
          </label>
          <p className='text-muted-foreground'>
            {t(
              'Binding preserves your projects and points. Conflicting accounts require manual review.'
            )}
          </p>
        </>
      )}
      {change && (
        <label>
          {t('Current password')}
          <Input
            name='Current'
            type='password'
            autoComplete='current-password'
            required
          />
        </label>
      )}
      {(signup || login || bind) && (
        <label>
          {login
            ? t('Local username or email')
            : t(
                'Local username (3–32 letters, digits, dot, underscore or dash)'
              )}
          <Input
            name='Username'
            autoComplete='username'
            required
            maxLength={login ? 128 : 32}
          />
        </label>
      )}
      {!login && !change && (
        <>
          <label>
            {t('Email')}
            <Input
              name='Email'
              type='email'
              autoComplete='email'
              required
              maxLength={128}
            />
          </label>
          <div className='flex items-end gap-2'>
            <label className='min-w-0 flex-1'>
              {t('Verification code')}
              <Input
                name='Code'
                inputMode='numeric'
                autoComplete='one-time-code'
                required
                maxLength={6}
              />
            </label>
            <Button
              type='button'
              variant='outline'
              disabled={busy}
              onClick={(e) => {
                if (e.currentTarget.form) void run(e.currentTarget.form, true)
              }}
            >
              {t('Send code')}
            </Button>
          </div>
        </>
      )}
      <label>
        {login ? t('Local password') : t('New password (12–72 bytes)')}
        <Input
          name='Password'
          type='password'
          autoComplete={login ? 'current-password' : 'new-password'}
          required
          minLength={login ? 1 : 12}
          maxLength={72}
        />
      </label>
      {signup && (
        <>
          <label>
            {policy.Public
              ? t('Invitation code (optional)')
              : t('Invitation code required')}
            <Input
              name='Invite'
              defaultValue={sessionStorage.getItem('yh-invite') || ''}
              required={!policy.Public}
            />
          </label>
          <div className='max-h-36 overflow-auto rounded-md border p-3 whitespace-pre-wrap'>
            {policy.Terms}
            {'\n'}
            {policy.Privacy}
          </div>
          <label>
            <input name='Accept' type='checkbox' required />{' '}
            {t('I accept the registration terms and privacy policy')}
          </label>
        </>
      )}
      <Button type='submit' disabled={busy}>
        {names[mode]}
      </Button>
    </form>
  )
}

export function AccountHistory({
  account,
  revoke,
}: {
  account: AccountView
  revoke?: (id: string) => void
}) {
  const { t } = useTranslation()
  return (
    <div className='grid min-w-0 gap-2 text-sm'>
      <h4 className='font-medium'>{t('Active sessions')}</h4>
      {account.Sessions.map((s) => (
        <div
          key={s.ID}
          className='grid gap-2 rounded-lg border p-3 sm:flex sm:items-center sm:justify-between'
        >
          <p className='min-w-0 wrap-anywhere'>
            {s.Method === 'local' ? t('Local login') : t('Original login')} ·{' '}
            {new Date(s.CreateTime).toLocaleString()}
            <br />
            {s.Device}
          </p>
          {revoke && (
            <Button
              type='button'
              variant='outline'
              onClick={() => revoke(s.ID)}
            >
              {t('Revoke session')}
            </Button>
          )}
        </div>
      ))}
      <details>
        <summary className='cursor-pointer'>
          {t('Recent security events')}
        </summary>
        {account.Events.map((e) => (
          <p key={e.ID}>
            {new Date(e.CreateTime).toLocaleString()} · {e.Action} ·{' '}
            {e.Success ? t('Success') : t('Failed')}
          </p>
        ))}
      </details>
    </div>
  )
}

export function AccountSecurity() {
  const { t } = useTranslation()
  const uid = useAuthStore((s) => s.auth.user?.id) ?? 0
  const policy = useOperation<AccountPolicy>('/api/account/config', uid)
  const view = useOperation<AccountView>('/api/account/security', uid)
  const client = useQueryClient()
  if (!policy.data || !view.data) return null
  const account = view.data
  async function revoke(id: string) {
    if (!window.confirm(t('Revoke this session?'))) return
    try {
      await write('/api/account/revoke', { SessionID: id })
      await client.invalidateQueries({
        queryKey: ['operation', uid, '/api/account/security'],
      })
    } catch (e) {
      if (e instanceof Error) toast.error(e.message)
    }
  }
  return (
    <section className='grid gap-4 rounded-xl border p-5'>
      <h3 className='text-lg font-semibold'>{t('Account security')}</h3>
      {policy.data.Local &&
        (account.Local || (account.Legacy && policy.data.MailReady)) && (
          <details>
            <summary className='cursor-pointer'>
              {account.Local
                ? t('Change password')
                : t('Bind local credentials')}
            </summary>
            <div className='mt-3'>
              <AccountForm
                mode={account.Local ? 'change' : 'bind'}
                policy={policy.data}
              />
            </div>
          </details>
        )}
      <AccountHistory account={account} revoke={revoke} />
    </section>
  )
}
