import { useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Monitor } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useOperation, write, type Row } from '@/features/operation/lib/api'

type Grant = {
  ID: string
  UserID: number
  Username: string
  Status: 'active' | 'pending' | 'expired' | 'revoked'
  AuthorizedAt: number
  LastUsedAt: number
  ExpiresAt: number
}
type Authorizations = {
  Policy: { Revision: number; Enabled: boolean; Hours: number }
  Usage?: { Days: number; Users: number; NewUsers: number; ActiveUsers: number }
  Rows: Grant[]
  Total: number
}
const desktop = '/api/desktop-auth'
const management = '/api/operation/clients'

// The browser never receives an access token. Only a signed, server-validated loopback target may be opened.
export function ClientApproval({
  request,
  username,
}: {
  request: string
  username: string
}) {
  const { t } = useTranslation()
  const [busy, setBusy] = useState(false)
  async function approve() {
    if (busy) return
    setBusy(true)
    try {
      const result = await write(`${desktop}/approve`, {
        Request: request,
        Confirm: true,
      })
      const target = new URL(result.Redirect)
      if (
        target.protocol !== 'http:' ||
        target.hostname !== '127.0.0.1' ||
        !target.port ||
        target.pathname !== '/desktop-auth/callback' ||
        target.username ||
        target.password ||
        !target.searchParams.get('code') ||
        !target.searchParams.get('state')
      ) {
        throw new Error(t('Invalid desktop callback'))
      }
      window.location.assign(target.href)
    } catch (e) {
      setBusy(false)
      if (e instanceof Error) toast.error(e.message)
    }
  }
  return (
    <section
      className='bg-card border-primary/50 grid gap-3 rounded-xl border p-5'
      aria-labelledby='desktop-consent'
    >
      <h2
        id='desktop-consent'
        className='flex items-center gap-2 text-lg font-semibold'
      >
        <Monitor aria-hidden size={20} />
        {t('Connect YunCanvas desktop')}
      </h2>
      <p className='text-sm'>
        {t('Allow the desktop app to use this account?')}{' '}
        <strong>{username}</strong>
      </p>
      <p className='text-muted-foreground text-sm'>
        {t(
          'The app can read your profile, points and membership and submit creative requests. Requests may spend points.'
        )}
      </p>
      <p className='text-sm'>
        {t(
          'Continue only if you started this request on this device. Signing out of this browser ends access.'
        )}
      </p>
      <div className='flex flex-wrap items-center gap-4'>
        <Button disabled={busy || !username} onClick={() => void approve()}>
          {t('Authorize desktop')}
        </Button>
        <Link
          className='text-sm underline underline-offset-4'
          to='/profile'
          search={{}}
        >
          {t('Cancel')}
        </Link>
      </div>
    </section>
  )
}

// Personal and management pages share the same device view. Their server endpoints enforce independent permissions.
export function ClientDevices({ uid, role }: { uid: number; role?: number }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [page, setPage] = useState(1)
  const [days, setDays] = useState('7')
  const [user, setUser] = useState('')
  const [busy, setBusy] = useState(false)
  const admin = role !== undefined
  const resource = admin
    ? `${management}?days=${days}&user=${user || '0'}&page=${page}`
    : `${desktop}/authorizations?page=${page}`
  const { data, error } = useOperation<Authorizations>(resource, uid)
  async function change(action: 'policy' | 'revoke' | 'disconnect', body: Row) {
    if (!data || busy) return
    const reason = admin ? window.prompt(t('Reason'))?.trim() : ''
    if (admin && !reason) return
    const question =
      action === 'policy'
        ? t(
            'Saving this policy ends all existing desktop authorizations. Continue?'
          )
        : t('End this desktop authorization?')
    if (!window.confirm(question)) return
    setBusy(true)
    try {
      await write(`${admin ? management : desktop}/${action}`, {
        ...body,
        Reason: reason,
        Confirm: true,
        Revision: data.Policy.Revision,
      })
      await client.invalidateQueries({ queryKey: ['operation', uid] })
      toast.success(t('Saved'))
    } catch (e) {
      if (e instanceof Error) toast.error(e.message)
    } finally {
      setBusy(false)
    }
  }
  if (!data) return admin && error ? <p role='alert'>{error.message}</p> : null
  if (!admin && !data.Policy.Enabled && !data.Total) return null
  const statuses = {
    pending: t('Waiting for desktop'),
    active: t('Connected'),
    revoked: t('Access revoked'),
    expired: t('Expired'),
  }
  return (
    <section className='bg-card grid min-w-0 gap-4 rounded-xl border p-5 text-sm'>
      <h3 className='flex items-center gap-2 text-lg font-semibold'>
        <Monitor size={20} aria-hidden />
        {t('Desktop authorizations')}
      </h3>
      {role === 100 && (
        <form
          key={data.Policy.Revision}
          className='flex flex-wrap items-end gap-4'
          onSubmit={(e) => {
            e.preventDefault()
            const form = new FormData(e.currentTarget)
            void change('policy', {
              Enabled: form.has('desktopEnabled'),
              Hours: Number(form.get('desktopHours')),
            })
          }}
        >
          <label className='flex h-9 items-center gap-2'>
            <input
              type='checkbox'
              name='desktopEnabled'
              defaultChecked={data.Policy.Enabled}
            />
            {t('Enable desktop authorization')}
          </label>
          <label>
            {t('Access duration in hours')}
            <Input
              name='desktopHours'
              type='number'
              required
              min={1}
              max={24}
              defaultValue={data.Policy.Hours}
            />
          </label>
          <Button type='submit' disabled={busy}>
            {t('Save desktop policy')}
          </Button>
        </form>
      )}
      {data.Usage && (
        <>
          <div className='flex flex-wrap items-center justify-between gap-3'>
            <h4 className='font-medium'>
              {t('Desktop users across all accounts')}
            </h4>
            <select
              aria-label={t('Reporting period')}
              className='bg-background rounded-md border p-2'
              value={days}
              onChange={(e) => {
                setDays(e.target.value)
                setPage(1)
              }}
            >
              <option value='1'>{t('Last 24 hours')}</option>
              <option value='7'>{t('Last 7 days')}</option>
              <option value='30'>{t('Last 30 days')}</option>
            </select>
          </div>
          <dl className='grid gap-3 sm:grid-cols-3'>
            {[
              [t('All connected users'), data.Usage.Users],
              [t('First desktop login'), data.Usage.NewUsers],
              [t('Active desktop users'), data.Usage.ActiveUsers],
            ].map(([label, value]) => (
              <div className='bg-muted/50 rounded-lg p-3' key={label}>
                <dt className='text-muted-foreground'>{label}</dt>
                <dd className='text-xl font-semibold'>{value}</dd>
              </div>
            ))}
          </dl>
          <p className='text-muted-foreground'>
            {t(
              'New users connected for the first time in this period. Active users connected or used a valid desktop authorization. Each account counts once.'
            )}
          </p>
          <form
            className='flex flex-wrap items-end gap-2'
            onSubmit={(e) => {
              e.preventDefault()
              setUser(
                String(new FormData(e.currentTarget).get('clientUser') || '')
              )
              setPage(1)
            }}
          >
            <label>
              {t('Filter desktop records by user ID')}
              <Input
                name='clientUser'
                type='number'
                min='1'
                defaultValue={user}
              />
            </label>
            <Button variant='outline' type='submit'>
              {t('Search')}
            </Button>
          </form>
        </>
      )}
      {!data.Rows.length && (
        <p className='text-muted-foreground'>
          {t('No desktop authorizations')}
        </p>
      )}
      {data.Rows.map((row) => (
        <div
          key={row.ID}
          className='flex min-w-0 flex-wrap items-center justify-between gap-3 border-t pt-3'
        >
          <div className='min-w-0 space-y-1 wrap-anywhere'>
            <p className='font-medium'>
              YunCanvas · {row.Username} #{row.UserID} · {statuses[row.Status]}
            </p>
            <p className='text-muted-foreground'>
              {t('Access expires')} ·{' '}
              {new Date(row.ExpiresAt * 1000).toLocaleString()}
            </p>
            {row.LastUsedAt > 0 && (
              <p className='text-muted-foreground'>
                {t('Last used')} ·{' '}
                {new Date(row.LastUsedAt * 1000).toLocaleString()}
              </p>
            )}
          </div>
          {(!admin || role === 100) &&
            ['pending', 'active'].includes(row.Status) && (
              <Button
                type='button'
                variant='outline'
                disabled={busy}
                onClick={() =>
                  void change(admin ? 'revoke' : 'disconnect', { ID: row.ID })
                }
              >
                {t('Disconnect desktop')}
              </Button>
            )}
        </div>
      ))}
      {(page > 1 || data.Total > 20) && (
        <div className='flex items-center gap-3'>
          <Button
            variant='outline'
            disabled={page <= 1}
            onClick={() => setPage(page - 1)}
          >
            {t('Previous')}
          </Button>
          <span>
            {page} / {Math.max(1, Math.ceil(data.Total / 20))}
          </span>
          <Button
            variant='outline'
            disabled={page * 20 >= data.Total}
            onClick={() => setPage(page + 1)}
          >
            {t('Next')}
          </Button>
        </div>
      )}
    </section>
  )
}
