/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useQueryClient } from '@tanstack/react-query'
import { ChevronDown, ChevronRight, Pencil, Plus } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import {
  formatQuotaWithCurrency,
  getCurrencyDisplay,
  getCurrencyLabel,
} from '@/lib/currency'
import { formatTimestamp } from '@/lib/format'

import { saveUpstreamRebate } from '../api'
import {
  datetimeLocalToTimestamp,
  displayAmountToQuota,
  quotaToDisplayAmount,
  timestampToDatetimeLocal,
} from '../lib'
import type { UpstreamRebate } from '../types'

// 上游优惠/返利：金额 + 适用时间段，读时按窗口内上游实付占比分摊抵扣
// 「上游实收」净值，绝不改写已落库的调用日志金额。修改走调整链追加。

function formatRebateValue(json: string): string {
  try {
    const value = JSON.parse(json) as {
      amount_quota?: number
      start_at?: number
      end_at?: number
    }
    if (typeof value.amount_quota !== 'number') return json
    const amount = formatQuotaWithCurrency(value.amount_quota)
    if (
      typeof value.start_at === 'number' &&
      typeof value.end_at === 'number'
    ) {
      return `${amount} · ${formatTimestamp(value.start_at)} ~ ${formatTimestamp(value.end_at)}`
    }
    return amount
  } catch {
    return json
  }
}

function RebateDialog({
  channelId,
  rebate,
  open,
  onOpenChange,
}: {
  channelId: number
  rebate: UpstreamRebate | null
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [amount, setAmount] = useState('')
  const [startAt, setStartAt] = useState('')
  const [endAt, setEndAt] = useState('')
  const [reason, setReason] = useState('')
  const [submitting, setSubmitting] = useState(false)

  const openWithDefaults = (next: boolean) => {
    if (next) {
      if (rebate) {
        setAmount(
          String(
            Math.round(
              quotaToDisplayAmount(rebate.amount_quota, getCurrencyDisplay()) *
                100
            ) / 100
          )
        )
        setStartAt(timestampToDatetimeLocal(rebate.start_at))
        setEndAt(timestampToDatetimeLocal(rebate.end_at))
      } else {
        setAmount('')
        setStartAt('')
        setEndAt('')
      }
      setReason('')
    }
    onOpenChange(next)
  }

  const amountValue = Number(amount)
  const startTs = datetimeLocalToTimestamp(startAt)
  const endTs = datetimeLocalToTimestamp(endAt)
  const amountValid =
    amount !== '' && Number.isFinite(amountValue) && amountValue > 0
  const periodValid = startTs > 0 && endTs >= startTs
  // 新建时备注可选；修改必须填原因（追加调整链）。
  const canSubmit =
    amountValid &&
    periodValid &&
    (rebate === null || reason.trim() !== '') &&
    !submitting

  const submit = async () => {
    if (!canSubmit) return
    setSubmitting(true)
    try {
      const result = await saveUpstreamRebate({
        channel_id: channelId,
        record_id: rebate?.id ?? 0,
        amount_quota: displayAmountToQuota(amountValue, getCurrencyDisplay()),
        start_at: startTs,
        end_at: endTs,
        reason: reason.trim(),
      })
      if (!result.success) {
        toast.error(result.message || t('Failed to save rebate'))
        return
      }
      toast.success(t('Rebate saved'))
      onOpenChange(false)
      void queryClient.invalidateQueries({
        queryKey: ['upstream-trial', channelId],
      })
    } catch (e: unknown) {
      toast.error(e instanceof Error ? e.message : t('Failed to save rebate'))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={openWithDefaults}>
      <DialogContent className='sm:max-w-[460px]'>
        <DialogHeader>
          <DialogTitle>
            {rebate ? t('Edit Rebate') : t('Add Rebate')}
          </DialogTitle>
          <DialogDescription>
            {t(
              'Rebates offset upstream cost in the period proportionally; logged call amounts are never rewritten.'
            )}
          </DialogDescription>
        </DialogHeader>
        <div className='space-y-4'>
          <div className='space-y-2'>
            <Label htmlFor='rebate-amount'>
              {t('Rebate Amount')} ({getCurrencyLabel()})
            </Label>
            <Input
              id='rebate-amount'
              type='number'
              min={0}
              step='any'
              value={amount}
              onChange={(e) => setAmount(e.target.value)}
            />
          </div>
          <div className='grid grid-cols-2 gap-2'>
            <div className='space-y-2'>
              <Label htmlFor='rebate-start'>{t('Start At')}</Label>
              <Input
                id='rebate-start'
                type='datetime-local'
                value={startAt}
                onChange={(e) => setStartAt(e.target.value)}
              />
            </div>
            <div className='space-y-2'>
              <Label htmlFor='rebate-end'>{t('End At')}</Label>
              <Input
                id='rebate-end'
                type='datetime-local'
                value={endAt}
                onChange={(e) => setEndAt(e.target.value)}
              />
            </div>
          </div>
          {!periodValid && (startAt !== '' || endAt !== '') && (
            <p className='text-destructive text-xs'>
              {t('End time must not be earlier than start time')}
            </p>
          )}
          <div className='space-y-2'>
            <Label htmlFor='rebate-reason'>
              {rebate ? t('Adjust Reason') : t('Reason')}
            </Label>
            <Textarea
              id='rebate-reason'
              value={reason}
              onChange={(e) => setReason(e.target.value)}
              rows={2}
            />
          </div>
        </div>
        <DialogFooter>
          <Button
            variant='outline'
            onClick={() => onOpenChange(false)}
            disabled={submitting}
          >
            {t('Cancel')}
          </Button>
          <Button onClick={() => void submit()} disabled={!canSubmit}>
            {submitting ? t('Saving...') : t('Save')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function UpstreamRebates({
  channelId,
  rebates,
}: {
  channelId: number
  rebates: UpstreamRebate[]
}) {
  const { t } = useTranslation()
  const [expandedId, setExpandedId] = useState<number | null>(null)
  const [dialogOpen, setDialogOpen] = useState(false)
  const [editing, setEditing] = useState<UpstreamRebate | null>(null)

  return (
    <div className='space-y-2'>
      <div className='flex items-center justify-between'>
        <p className='text-muted-foreground text-xs'>
          {t(
            'Rebates offset upstream cost in the period proportionally; logged call amounts are never rewritten.'
          )}
        </p>
        <Button
          variant='outline'
          size='sm'
          className='h-7 shrink-0 px-2 text-xs'
          onClick={() => {
            setEditing(null)
            setDialogOpen(true)
          }}
        >
          <Plus className='size-3.5' />
          {t('Add Rebate')}
        </Button>
      </div>
      {rebates.length === 0 ? (
        <p className='text-muted-foreground text-xs'>{t('No rebates')}</p>
      ) : (
        <ul className='space-y-2'>
          {rebates.map((rebate) => {
            const expanded = expandedId === rebate.id
            const chain = rebate.adjustments ?? []
            return (
              <li key={rebate.id} className='rounded-lg border p-3 text-sm'>
                <div className='flex flex-wrap items-center gap-2'>
                  <span className='font-mono text-xs font-medium tabular-nums'>
                    {formatQuotaWithCurrency(rebate.amount_quota)}
                  </span>
                  <span className='text-muted-foreground text-xs'>
                    {formatTimestamp(rebate.start_at)} ~{' '}
                    {formatTimestamp(rebate.end_at)}
                  </span>
                  {rebate.operator_name && (
                    <span className='text-muted-foreground text-xs'>
                      {rebate.operator_name}
                    </span>
                  )}
                  <div className='ml-auto flex items-center gap-1'>
                    {chain.length > 0 && (
                      <Button
                        variant='ghost'
                        size='sm'
                        className='h-7 px-2 text-xs'
                        onClick={() =>
                          setExpandedId(expanded ? null : rebate.id)
                        }
                      >
                        {expanded ? (
                          <ChevronDown className='size-3.5' />
                        ) : (
                          <ChevronRight className='size-3.5' />
                        )}
                        {t('Adjustment History')} ({chain.length})
                      </Button>
                    )}
                    <Button
                      variant='ghost'
                      size='sm'
                      className='h-7 px-2 text-xs'
                      onClick={() => {
                        setEditing(rebate)
                        setDialogOpen(true)
                      }}
                    >
                      <Pencil className='size-3.5' />
                      {t('Edit')}
                    </Button>
                  </div>
                </div>
                {rebate.reason && (
                  <p className='text-muted-foreground mt-1 text-xs'>
                    {rebate.reason}
                  </p>
                )}
                {expanded && chain.length > 0 && (
                  <ul className='mt-2 space-y-1 border-t pt-2'>
                    {chain.map((adjustment) => (
                      <li
                        key={adjustment.id}
                        className='text-muted-foreground text-xs'
                      >
                        <span className='font-medium'>
                          {formatTimestamp(adjustment.created_at)}
                        </span>
                        {adjustment.operator_name && (
                          <span> · {adjustment.operator_name}</span>
                        )}
                        <span> · {adjustment.reason}</span>
                        <span className='block font-mono'>
                          {formatRebateValue(adjustment.old_value)} →{' '}
                          {formatRebateValue(adjustment.new_value)}
                        </span>
                      </li>
                    ))}
                  </ul>
                )}
              </li>
            )
          })}
        </ul>
      )}
      <RebateDialog
        channelId={channelId}
        rebate={editing}
        open={dialogOpen}
        onOpenChange={setDialogOpen}
      />
    </div>
  )
}
