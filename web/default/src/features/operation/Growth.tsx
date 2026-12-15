import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

import {
  type Campaign,
  type Page,
  type Row,
  useOperation,
  write,
} from './lib/api'

// Keep reporting separate from the versioned campaign editor.
export function Growth({
  tab,
  uid,
  role,
  refresh,
  edit,
}: {
  tab: string
  uid: number
  role: number
  refresh: () => Promise<void>
  edit: () => void
}) {
  const { t } = useTranslation()
  const [activity, choose] = useState('')
  const [page, go] = useState(1)
  const [filters, filter] = useState('')
  const [busy, lock] = useState(false)
  const [preview, show] = useState<{
    Users: number[]
    Snapshot: string
    Amount: number
    Total: number
    Budget: number
  } | null>(null)
  const list = useOperation<Campaign[]>('activities', uid)
  const kind =
    ({ invites: 'invitation', deliveries: 'bulk' } as Record<string, string>)[
      tab
    ] ?? 'voucher'
  const items = list.data?.filter((x) => x.Rule.Data.Kind === kind) ?? []
  const current = items.find((x) => x.ID === activity)
  const stats = tab === 'growth' || tab === 'promotion'
  const query = useOperation<Page>(
    stats ? 'growth' : `${tab}?page=${page}&activity=${activity}&${filters}`,
    uid
  )
  async function act(action: string, body: Row = {}) {
    if (busy) return
    const reason = action === 'preview' ? '' : window.prompt(t('Reason'))
    if (
      action !== 'preview' &&
      (!reason ||
        !window.confirm(
          `${t('Confirm this operation?')} ${current?.Code ?? body.ID} ${
            reason
          }`
        ))
    ) {
      return
    }
    lock(true)
    try {
      const result = await write(`growth/${action}`, {
        ID: activity,
        Revision: current?.Revision,
        Reason: reason,
        Confirm: true,
        ...body,
      })
      if (action === 'preview') {
        show(result)
        return
      }
      if (action === 'issue') {
        const link = document.createElement('a')
        link.href = URL.createObjectURL(
          new Blob([result.join('\n')], { type: 'text/plain' })
        )
        link.download = `codes-${activity}.txt`
        link.click()
        setTimeout(() => URL.revokeObjectURL(link.href), 1000)
      }
      show(null)
      await refresh()
      toast.success(t('Saved'))
    } catch (e) {
      toast.error((e as Error).message)
    } finally {
      lock(false)
    }
  }
  if (tab === 'promotion') {
    return <p>{t('Client identity is unverified. Publishing is disabled.')}</p>
  }
  if (query.error || list.error) {
    return <p role='alert'>{t('Records unavailable')}</p>
  }
  if (!query.data) return <p>{t('Loading...')}</p>
  if (stats) {
    const values: Row = { ...query.data }
    const valid = Number(values.Valid),
      used = Number(values.Used),
      attempts = used + Number(values.Rejected)
    if (Number(values.Invited)) {
      values.Conversion = new Intl.NumberFormat(undefined, {
        style: 'percent',
        maximumFractionDigits: 2,
      }).format(valid / Number(values.Invited))
    }
    if (attempts) {
      values.SuccessRate = new Intl.NumberFormat(undefined, {
        style: 'percent',
        maximumFractionDigits: 2,
      }).format(used / attempts)
    }
    return (
      <div className='grid gap-4 sm:grid-cols-3'>
        {Object.entries(values).map(([k, v]) => (
          <div key={k} className='bg-card rounded-xl border p-5'>
            <p>{t(`Growth ${k}`)}</p>
            <strong className='text-2xl'>{String(v ?? t('Unknown'))}</strong>
          </div>
        ))}
      </div>
    )
  }
  return (
    <div className='space-y-4'>
      <div className='flex flex-wrap gap-3'>
        <Button onClick={edit}>{t('Configure campaign rules')}</Button>
        <select
          aria-label={t('Campaign filter')}
          className='bg-card max-w-full rounded-md border p-2'
          value={activity}
          onChange={(e) => {
            choose(e.target.value)
            show(null)
            go(1)
          }}
        >
          <option value=''>{t('All campaigns')}</option>
          {items.map((a) => (
            <option key={a.ID} value={a.ID}>
              {a.Code} · {a.Rule.Data.Name} · {t(`Ops ${a.Runtime}`)}
            </option>
          ))}
        </select>
        <form
          className='flex flex-wrap gap-2'
          onSubmit={(e) => {
            e.preventDefault()
            const params = new URLSearchParams()
            new FormData(e.currentTarget).forEach((v, k) =>
              params.set(k, String(v))
            )
            filter(params.toString())
            go(1)
          }}
        >
          {tab !== 'vouchers' && (
            <Input
              name='user'
              type='number'
              placeholder={t('Growth UserID')}
              className='w-36'
            />
          )}
          {tab !== 'redeemed' && (
            <Input
              name='status'
              placeholder={t('Growth Status')}
              className='w-40'
            />
          )}
          <Button type='submit' variant='outline'>
            {t('Search')}
          </Button>
        </form>
      </div>
      {current && role >= 10 && tab === 'vouchers' && (
        <form
          className='bg-card flex flex-wrap items-center gap-3 rounded-xl border p-4'
          onSubmit={(e) => {
            e.preventDefault()
            const f = new FormData(e.currentTarget)
            void act('issue', {
              Count: Number(f.get('Count')),
              Prefix: f.get('Prefix'),
            })
          }}
        >
          <label>
            {t('Code prefix')}
            <Input name='Prefix' maxLength={12} />
          </label>
          <label>
            {t('Code count')}
            <Input name='Count' type='number' min={1} max={1000} required />
          </label>
          <Button type='submit' disabled={busy}>
            {t('Generate and download once')}
          </Button>
        </form>
      )}
      {current && role >= 10 && tab === 'deliveries' && (
        <div className='space-y-2'>
          <Button disabled={busy} onClick={() => void act('preview')}>
            {t('Preview recipients')}
          </Button>{' '}
          <Button
            disabled={busy}
            variant='outline'
            onClick={() => void act('retry')}
          >
            {t('Retry failed deliveries')}
          </Button>
          {preview && (
            <div className='bg-card space-y-3 rounded-xl border p-4'>
              <p>
                {preview.Users.length} × {preview.Amount} = {preview.Total} /{' '}
                {preview.Budget}
              </p>
              <p className='max-h-40 overflow-auto'>
                {preview.Users.join(', ')}
              </p>
              <Button
                disabled={busy}
                onClick={() =>
                  void act('queue', { Snapshot: preview.Snapshot })
                }
              >
                {t('Confirm recipients and queue')}
              </Button>
            </div>
          )}
        </div>
      )}
      <p>
        {query.data.Total} · {page}{' '}
        <Button
          variant='outline'
          disabled={page <= 1}
          onClick={() => go(page - 1)}
        >
          {t('Previous')}
        </Button>{' '}
        <Button
          variant='outline'
          disabled={page * 50 >= query.data.Total}
          onClick={() => go(page + 1)}
        >
          {t('Next')}
        </Button>
      </p>
      {query.data.Rows?.map((row) => (
        <article
          key={String(row.ID)}
          className='bg-card flex flex-wrap gap-4 rounded-xl border p-4'
        >
          {Object.entries(row)
            .filter(
              ([k]) =>
                ![
                  'Deleted',
                  'UpdateBy',
                  'CreateBy',
                  'NextCheck',
                  'UpdateTime',
                ].includes(k)
            )
            .map(([k, v]) => (
              <div key={k}>
                <small>{t(`Growth ${k}`)}</small>
                <p>{String(v ?? '—')}</p>
              </div>
            ))}
          {role >= 10 && tab === 'vouchers' && (
            <Button
              disabled={busy}
              onClick={() =>
                void act(row.Status === 'enabled' ? 'block' : 'allow', {
                  ID: row.ID,
                })
              }
            >
              {t(row.Status === 'enabled' ? 'Ops disable' : 'Ops enable')}
            </Button>
          )}
        </article>
      ))}
    </div>
  )
}
