import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

import { RewardStatus } from './Actions'
import { type Receipt, instant, useRewards } from './api'
import { useParticipation } from './use-participation'

type Line = {
  ID: string
  Name: string
  Source?: string
  PaidFen?: string
  CreateTime: string
  Action: string
  Delta: string
  Quantity: string
  Balance: string
  ExpiresAt: number
  Remaining: string
  Progress: number
  Target: number
  Status: string
  Reward: Receipt | null
}

// Local date bounds are inclusive in the form and exclusive at the next midnight in the API.
function boundary(date: string, next = false) {
  if (!date) return 0
  const d = new Date(`${date}T00:00:00`)
  if (next) d.setDate(d.getDate() + 1)
  return d.getTime() / 1000
}

// 账单按服务端批次来源展示，保留未知来源，缺少核验凭据时不推算实付金额。
function GrantDetails({ row }: { row: Line }) {
  const { t } = useTranslation()
  const sources = new Map([
    ['login', t('Daily login')],
    ['register', t('Registration gift')],
    ['member', t('Membership')],
    ['recharge', t('Points top-up')],
    ['topup', t('Legacy top-up')],
    ['activity', t('Activity reward')],
    ['manual', t('Manual adjustment')],
    ['voucher', t('Voucher redemption')],
  ])
  const source = row.Source || t('Unknown')
  const paid = row.PaidFen?.padStart(3, '0')
  return (
    <>
      <p className='break-words'>
        {t('Source')} {sources.get(source) ?? source}
        {paid && (
          <span className='tabular-nums'>
            {' · '}
            {t('Amount paid')} ¥{paid.slice(0, -2)}.{paid.slice(-2)}
          </span>
        )}
      </p>
      <p>
        {t('Ops Remaining')} {row.Remaining} ·{' '}
        {row.ExpiresAt ? instant(row.ExpiresAt) : t('Ops permanent')}{' '}
        {row.ExpiresAt > 0 &&
          row.ExpiresAt * 1000 <= Date.now() &&
          t('Ops expired')}
      </p>
    </>
  )
}

// History and batches share server-side filters, with no user identifier in the request.
export function Statement({ history }: { history: boolean }) {
  const { t } = useTranslation()
  const [page, setPage] = useState(1)
  const [action, setAction] = useState('')
  const [from, start] = useState('')
  const [until, end] = useState('')
  const mutation = useParticipation()
  const params = new URLSearchParams({
    page: String(page),
    from: String(boundary(from)),
    until: String(boundary(until, true)),
    action: action === 'batches' ? '' : action,
    batches: action === 'batches' ? '1' : '0',
  })
  const path = history ? 'participations' : 'ledger'
  const { data, isError } = useRewards<{ Rows: Line[]; Total: number }>(
    `${path}?${params}`,
    15000
  )
  return (
    <section className='space-y-4'>
      <div className='flex flex-wrap items-end gap-3 text-sm'>
        {!history && (
          <select
            aria-label={t('Record type')}
            value={action}
            className='bg-background h-9 rounded-lg border px-3'
            onChange={(e) => {
              setAction(e.target.value)
              setPage(1)
            }}
          >
            <option value=''>{t('All transactions')}</option>
            <option value='batches'>{t('Point batches')}</option>
            {[
              'grant',
              'debit',
              'refund',
              'expire',
              'freeze',
              'settle',
              'release',
              'upgrade',
            ].map((x) => (
              <option key={x} value={x}>
                {t(`Ops ${x}`)}
              </option>
            ))}
          </select>
        )}
        <label>
          {t('From')}
          <Input
            type='date'
            value={from}
            max={until}
            onChange={(e) => {
              start(e.target.value)
              setPage(1)
            }}
          />
        </label>
        <label>
          {t('Until')}
          <Input
            type='date'
            value={until}
            min={from}
            onChange={(e) => {
              end(e.target.value)
              setPage(1)
            }}
          />
        </label>
      </div>
      {isError && <p role='alert'>{t('Records unavailable')}</p>}
      {!data && !isError && <p>{t('Loading...')}</p>}
      {data && !data.Rows.length && (
        <p className='text-muted-foreground py-12 text-center'>
          {t('No records')}
        </p>
      )}
      <div className='divide-y'>
        {data?.Rows.map((row) => (
          <article
            key={row.ID}
            className='flex flex-wrap items-center justify-between gap-2 py-4 text-sm'
          >
            <div className='min-w-0 space-y-1'>
              <h3 className='font-semibold break-all'>
                {row.Name || t(`Ops ${row.Action}`)}
              </h3>
              <p className='text-muted-foreground text-xs'>
                {new Date(row.CreateTime).toLocaleString()} · #{row.ID}
              </p>
              {row.Action === 'grant' && <GrantDetails row={row} />}
              {history && (
                <p>
                  {t('Task progress')} {row.Progress} / {row.Target}
                </p>
              )}
            </div>
            {row.Reward && (
              <RewardStatus reward={row.Reward} mutation={mutation} />
            )}
            {history && !row.Reward && (
              <span>
                {row.Status === 'limited'
                  ? t('Limit reached')
                  : t('Ops running')}
              </span>
            )}
            {!history && (
              <div className='text-right'>
                <strong className='text-lg tabular-nums'>
                  {row.Action === 'grant' && '+'}
                  {row.Action === 'settle' ? row.Quantity : row.Delta}
                </strong>
                <p className='text-muted-foreground'>
                  {t('Ops Balance')} {row.Balance}
                </p>
              </div>
            )}
          </article>
        ))}
      </div>
      <div className='flex items-center justify-end gap-3 text-sm'>
        <Button
          size='sm'
          variant='outline'
          disabled={page <= 1}
          onClick={() => setPage(page - 1)}
        >
          {t('Previous')}
        </Button>
        {page} / {Math.max(1, Math.ceil((data?.Total ?? 0) / 20))}
        <Button
          size='sm'
          variant='outline'
          disabled={!data || page * 20 >= data.Total}
          onClick={() => setPage(page + 1)}
        >
          {t('Next')}
        </Button>
      </div>
    </section>
  )
}
