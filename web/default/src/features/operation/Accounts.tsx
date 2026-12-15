import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  AccountHistory,
  type AccountPolicy,
  type AccountView,
} from '@/features/auth/Account'
import { ClientDevices } from '@/features/auth/ClientAccess'

import { useOperation, write, type Row } from './lib/api'

const base = '/api/operation/accounts'

export function Accounts({ uid, role }: { uid: number; role: number }) {
  const { t } = useTranslation()
  const [user, setUser] = useState(uid)
  const [busy, setBusy] = useState(false)
  const client = useQueryClient()
  const config = useOperation<AccountPolicy>('/api/account/config', uid)
  const p = config.data
  const view = useOperation<AccountView>(`${base}?user=${user}`, uid)
  const points = useOperation<{ Balance: string }>(`account?user=${user}`, uid)
  const members = useOperation<{
    Rows: { Status: string; Start: number; End: number; Level: string }[]
  }>(`/api/operation/shop/members?user=${user}`, uid)
  const now = Date.now() / 1000
  const member = members.data?.Rows.find(
    (m) => m.Status === 'active' && m.Start <= now && m.End > now
  )
  async function save(action: string, body: Row) {
    const reason = window.prompt(t('Reason'))
    if (
      !reason?.trim() ||
      busy ||
      !window.confirm(`${t('Confirm this operation?')} ${action} · ${reason}`)
    ) {
      return
    }
    setBusy(true)
    try {
      await write(`${base}/${action}`, {
        ...body,
        Confirm: true,
        Reason: reason,
      })
      await client.invalidateQueries({ queryKey: ['operation'] })
      toast.success(t('Saved'))
    } catch (e) {
      if (e instanceof Error) toast.error(e.message)
    } finally {
      setBusy(false)
    }
  }
  const a = view.data
  return (
    <div className='grid gap-5'>
      {role === 100 && p && (
        <form
          key={p.Revision}
          className='grid gap-4 rounded-xl border p-5 text-sm'
          onSubmit={(e) => {
            e.preventDefault()
            const f = new FormData(e.currentTarget)
            void save('policy', {
              Revision: p.Revision,
              Legacy: f.has('Legacy'),
              Local: f.has('Local'),
              Public: f.has('Public'),
              Register: f.has('Register'),
              Terms: f.get('Terms'),
              Privacy: f.get('Privacy'),
              Rate: Number(f.get('Rate')),
              TTL: Number(f.get('TTL')),
              Attempts: Number(f.get('Attempts')),
              Welcome: f.get('Welcome'),
            })
          }}
        >
          <h3 className='font-semibold'>
            {t('Login and registration settings')}
          </h3>
          <p>
            {p.MailReady
              ? t('Mail service ready. Email verification is required.')
              : t(
                  'Mail service unavailable. Registration and recovery are closed.'
                )}
          </p>
          <div className='flex flex-wrap gap-5'>
            <label>
              <input type='checkbox' name='Legacy' defaultChecked={p.Legacy} />{' '}
              {t('Original login')}
            </label>
            <label>
              <input type='checkbox' name='Local' defaultChecked={p.Local} />{' '}
              {t('Local login')}
            </label>
            <label>
              <input
                type='checkbox'
                name='Register'
                defaultChecked={p.Register}
              />{' '}
              {t('Email registration')}
            </label>
            <label>
              <input type='checkbox' name='Public' defaultChecked={p.Public} />{' '}
              {t('Public registration (otherwise invitation only)')}
            </label>
          </div>
          <div className='grid gap-3 md:grid-cols-2'>
            <label>
              {t('Requests per minute')}
              <Input
                name='Rate'
                type='number'
                min={1}
                max={60}
                defaultValue={p.Rate}
                required
              />
            </label>
            <label>
              {t('Code lifetime in seconds')}
              <Input
                name='TTL'
                type='number'
                min={60}
                max={1800}
                defaultValue={p.TTL}
                required
              />
            </label>
            <label>
              {t('Code attempts')}
              <Input
                name='Attempts'
                type='number'
                min={1}
                max={10}
                defaultValue={p.Attempts}
                required
              />
            </label>
            <label>
              {t('Welcome activity ID (optional)')}
              <Input name='Welcome' defaultValue={p.Welcome} />
            </label>
            <label>
              {t('Registration terms')}
              <textarea
                className='block w-full rounded-md border p-2'
                name='Terms'
                defaultValue={p.Terms}
              />
            </label>
            <label>
              {t('Registration privacy notice')}
              <textarea
                className='block w-full rounded-md border p-2'
                name='Privacy'
                defaultValue={p.Privacy}
              />
            </label>
          </div>
          <Button className='justify-self-start' type='submit' disabled={busy}>
            {t('Save login settings')}
          </Button>
        </form>
      )}
      <ClientDevices uid={uid} role={role} />
      <section className='grid min-w-0 gap-3 rounded-xl border p-5 text-sm'>
        <form
          className='flex items-end gap-2'
          onSubmit={(e) => {
            e.preventDefault()
            setUser(Number(new FormData(e.currentTarget).get('id')))
          }}
        >
          <label>
            {t('Local user ID')}
            <Input
              type='number'
              min={1}
              name='id'
              required
              defaultValue={uid}
            />
          </label>
          <Button type='submit'>{t('Search')}</Button>
        </form>
        {a ? (
          <>
            <strong>
              #{a.UserID} {a.Username} ·{' '}
              {a.Status === 1 ? t('Enabled') : t('Disabled')}
            </strong>
            <p>
              {t('Original login')} · {a.Legacy ? t('Yes') : t('No')} /{' '}
              {t('Local login')} · {a.Local ? t('Yes') : t('No')} /{' '}
              {t('Email verified')} · {a.Verified ? t('Yes') : t('No')}
            </p>
            <p>
              {t('Points')} · {points.data?.Balance ?? '—'} / {t('Membership')}{' '}
              · {member?.Level ?? '—'}
            </p>
            {role === 100 && user !== uid && (
              <div className='flex flex-wrap gap-2'>
                <Button
                  disabled={busy}
                  variant='outline'
                  onClick={() =>
                    save(a.Status === 1 ? 'disable' : 'enable', {
                      UserID: user,
                    })
                  }
                >
                  {a.Status === 1 ? t('Disable account') : t('Enable account')}
                </Button>
                <Button
                  disabled={busy}
                  variant='outline'
                  onClick={() => save('revoke', { UserID: user })}
                >
                  {t('Revoke all sessions')}
                </Button>
              </div>
            )}
            <AccountHistory
              account={a}
              revoke={
                role === 100 && user !== uid
                  ? (id) => void save('revoke', { UserID: user, SessionID: id })
                  : undefined
              }
            />
          </>
        ) : (
          view.error?.message
        )}
      </section>
    </div>
  )
}
