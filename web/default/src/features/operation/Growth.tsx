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
import type { OperationRow } from './OperationDialog'
import { useOperationConfirm } from './use-operation-confirm'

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
  const { confirm, dialog } = useOperationConfirm()
  const [activity, choose] = useState('')
  const [page, go] = useState(1)
  const [filters, filter] = useState('')
  const [busy, lock] = useState(false)
  const list = useOperation<Campaign[]>('activities', uid)
  const kind = tab === 'invites' ? 'invitation' : 'voucher'
  const items = list.data?.filter((x) => x.Rule.Data.Kind === kind) ?? []
  const current = items.find((x) => x.ID === activity)
  const stats = tab === 'growth'
  const query = useOperation<Page>(
    stats ? 'growth' : `${tab}?page=${page}&activity=${activity}&${filters}`,
    uid
  )
  // 生成前核对活动和数量，启停时只展示编号与尾号，完整兑换码仅供一次性下载。
  async function act(action: 'issue' | 'block' | 'allow', data: Row) {
    if (busy) return
    const issuing = action === 'issue'
    const blocking = action === 'block'
    const campaign =
      current ?? items.find((item) => item.ID === data.ActivityID)
    const rows: OperationRow[] = []
    if (campaign) {
      rows.push(
        { label: t('Ops Name'), value: String(campaign.Rule.Data.Name ?? '—') },
        { label: t('Ops Code'), value: campaign.Code }
      )
    }
    if (issuing) {
      rows.push(
        { label: t('Code count'), value: Number(data.Count) },
        { label: t('Code prefix'), value: String(data.Prefix || t('None')) }
      )
    } else {
      rows.push(
        { label: t('Growth VoucherID'), value: String(data.ID) },
        { label: t('Growth Hint'), value: String(data.Hint || '—') }
      )
    }
    const toggleLabel = blocking ? t('Disable voucher') : t('Enable voucher')
    const form = await confirm({
      title: issuing ? t('Generate vouchers') : toggleLabel,
      description: issuing
        ? t('You can only download these codes once. Keep the file safe.')
        : undefined,
      confirmLabel: issuing ? t('Generate and download once') : toggleLabel,
      destructive: blocking,
      rows,
      fields: [{ name: 'Reason', label: t('Reason'), type: 'textarea' }],
    })
    if (!form) return
    lock(true)
    try {
      const result = await write(`growth/${action}`, {
        ID: issuing ? activity : data.ID,
        Revision: current?.Revision,
        Reason: form.get('Reason'),
        Confirm: true,
        ...(issuing && { Count: data.Count, Prefix: data.Prefix }),
      })
      if (issuing) {
        const link = document.createElement('a')
        link.href = URL.createObjectURL(
          new Blob([result.join('\n')], { type: 'text/plain' })
        )
        link.download = `codes-${activity}.txt`
        link.click()
        setTimeout(() => URL.revokeObjectURL(link.href), 1000)
      }
      await refresh()
      toast.success(t('Saved'))
    } catch (e) {
      toast.error((e as Error).message)
    } finally {
      lock(false)
    }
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
      {dialog}
      <div className='flex flex-wrap gap-3'>
        <Button onClick={edit}>{t('Configure campaign rules')}</Button>
        <select
          aria-label={t('Campaign filter')}
          className='bg-card max-w-full rounded-md border p-2'
          value={activity}
          onChange={(e) => {
            choose(e.target.value)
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
          className='flex min-w-0 flex-wrap gap-2'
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
              aria-label={t('Growth UserID')}
              placeholder={t('Growth UserID')}
              className='w-36'
            />
          )}
          {tab !== 'redeemed' && (
            <Input
              name='status'
              aria-label={t('Growth Status')}
              placeholder={t('Growth Status')}
              className='w-40'
            />
          )}
          <Button type='submit' variant='outline'>
            {t('Search')}
          </Button>
        </form>
      </div>
      {current?.Status === 'published' && role >= 10 && tab === 'vouchers' && (
        <form
          className='bg-card grid items-end gap-3 rounded-xl border p-4 text-sm sm:grid-cols-2 lg:grid-cols-[1fr_1fr_auto]'
          onSubmit={(e) => {
            e.preventDefault()
            const f = new FormData(e.currentTarget)
            void act('issue', {
              Count: Number(f.get('Count')),
              Prefix: f.get('Prefix'),
            })
          }}
        >
          <label className='grid min-w-0 gap-1'>
            {t('Code prefix')}
            <Input name='Prefix' maxLength={12} />
          </label>
          <label className='grid min-w-0 gap-1'>
            {t('Code count')}
            <Input name='Count' type='number' min={1} max={1000} required />
          </label>
          <Button
            type='submit'
            disabled={busy}
            className='h-auto min-h-8 max-w-full whitespace-normal'
          >
            {t('Generate and download once')}
          </Button>
        </form>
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
          className='bg-card flex flex-wrap gap-4 rounded-xl border p-4 wrap-anywhere'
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
                void act(row.Status === 'enabled' ? 'block' : 'allow', row)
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
