import { Search, Settings2, Download } from 'lucide-react'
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
import { fieldValue } from './lib/review'
import { selectClass } from './lib/schema'
import type { OperationRow } from './OperationDialog'
import { OperationTable } from './Records'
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
    const accepted = await confirm({
      title: issuing ? t('Generate vouchers') : toggleLabel,
      description: issuing
        ? t('You can only download these codes once. Keep the file safe.')
        : undefined,
      confirmLabel: issuing ? t('Generate and download once') : toggleLabel,
      destructive: blocking,
      rows,
    })
    if (!accepted) return
    lock(true)
    try {
      const result = await write(`growth/${action}`, {
        ID: issuing ? activity : data.ID,
        Revision: current?.Revision,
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
    const groups = [
      [t('Ops invitation'), 'Invited', 'Valid', 'Conversion', 'Paid'],
      [t('Voucher redemption'), 'Generated', 'Used', 'Rejected', 'SuccessRate'],
      [t('Budget usage'), 'Budget', 'Reserved', 'Granted'],
    ]
    return (
      <div className='bg-card @container divide-y rounded-xl border'>
        {groups.map(([title, ...keys]) => (
          <section key={title} className='space-y-3 p-4 sm:p-5'>
            <h2 className='font-semibold'>{title}</h2>
            <dl className='grid grid-cols-2 gap-4 @2xl:grid-cols-4'>
              {keys.map((k) => (
                <div
                  key={k}
                  className='flex min-w-0 flex-col justify-between gap-1'
                >
                  <dt className='text-muted-foreground text-sm wrap-anywhere'>
                    {t(`Growth ${k}`)}
                  </dt>
                  <dd className='text-xl font-semibold wrap-anywhere tabular-nums'>
                    {values[k]?.toLocaleString() ?? '—'}
                  </dd>
                </div>
              ))}
            </dl>
          </section>
        ))}
      </div>
    )
  }
  const rows = query.data.Rows ?? []
  const fields = [...new Set(rows.flatMap((row) => Object.keys(row)))].filter(
    (k) =>
      !['Deleted', 'UpdateBy', 'CreateBy', 'NextCheck', 'UpdateTime'].includes(
        k
      )
  )
  return (
    <div className='bg-card @container min-w-0 overflow-hidden rounded-xl border'>
      {dialog}
      <div className='flex flex-wrap items-center gap-2 p-4'>
        <select
          aria-label={t('Campaign filter')}
          className={`${selectClass} min-w-0 max-sm:h-10 @2xl:w-52`}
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
          className='flex w-full min-w-0 flex-wrap items-center gap-2 @2xl:w-auto'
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
              name='username'
              type='search'
              aria-label={t('Username')}
              placeholder={t('Username')}
              maxLength={64}
              className='h-9 min-w-24 flex-1 max-sm:h-10 @2xl:w-32'
            />
          )}
          {tab !== 'redeemed' && (
            <>
              <Input
                name='status'
                list='growth-filter-status'
                aria-label={t('Growth Status')}
                placeholder={t('Growth Status')}
                className='h-9 min-w-24 flex-1 max-sm:h-10 @2xl:w-32'
              />
              <datalist id='growth-filter-status'>
                {tab === 'invites' ? (
                  ['pending', 'valid', 'expired'].map((status) => (
                    <option key={status} value={status}>
                      {t(`Growth ${status}`)}
                    </option>
                  ))
                ) : (
                  <>
                    <option value='enabled'>{t('On')}</option>
                    <option value='disabled'>{t('Off')}</option>
                  </>
                )}
              </datalist>
            </>
          )}
          <Button type='submit' className='h-9 max-sm:h-10'>
            <Search aria-hidden />
            {t('Search')}
          </Button>
        </form>
        <Button
          variant='outline'
          className='ms-auto h-auto min-h-9 max-w-full whitespace-normal max-sm:min-h-10'
          onClick={edit}
        >
          <Settings2 aria-hidden />
          {t('Configure campaign rules')}
        </Button>
      </div>
      {current?.Status === 'published' && role >= 10 && tab === 'vouchers' && (
        <form
          className='grid items-end gap-3 border-t p-4 text-sm @md:grid-cols-2 @2xl:grid-cols-[1fr_1fr_auto] [&_input]:h-9 max-sm:[&_input]:h-10'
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
            className='h-auto min-h-9 max-w-full whitespace-normal max-sm:min-h-10'
          >
            <Download aria-hidden />
            {t('Generate and download once')}
          </Button>
        </form>
      )}
      <OperationTable
        rows={rows}
        fields={fields}
        heading={(key) =>
          key === 'UserID'
            ? t('Username')
            : t(`Growth ${key}`, { defaultValue: key })
        }
        cell={(key, row) => {
          const value = row[key]
          if (key === 'Status' && tab === 'invites') {
            return t(`Growth ${value}`, { defaultValue: String(value) })
          }
          if (key === 'Status' && tab === 'vouchers') {
            return t(value === 'enabled' ? 'On' : 'Off')
          }
          return fieldValue(
            key === 'RewardStatus' ? 'Status' : key,
            value,
            undefined,
            query.data?.Usernames
          )
        }}
        page={page}
        turn={go}
        total={query.data.Total}
        actions={
          role >= 10 && tab === 'vouchers'
            ? (row) => (
                <Button
                  size='sm'
                  variant='outline'
                  disabled={busy}
                  onClick={() =>
                    void act(row.Status === 'enabled' ? 'block' : 'allow', row)
                  }
                >
                  {t(row.Status === 'enabled' ? 'Ops disable' : 'Ops enable')}
                </Button>
              )
            : undefined
        }
      />
    </div>
  )
}
