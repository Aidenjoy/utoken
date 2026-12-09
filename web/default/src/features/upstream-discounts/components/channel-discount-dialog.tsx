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
import { getCurrencyDisplay, getCurrencyLabel } from '@/lib/currency'

import { adjustChannelDiscount, createChannelDiscount } from '../api'
import {
  datetimeLocalToTimestamp,
  quotaToDisplayAmount,
  timestampToDatetimeLocal,
} from '../lib'
import type { ChannelDiscountAdjustInput, ChannelDiscountView } from '../types'

// 添加/编辑渠道优惠：未优惠时间成对可选（过去/未来均可），优惠金额可选
// （站点展示币种，后端换算 quota），备注可选。编辑追加调整记录（原因必填），
// 只提交实际变化的字段（指针叠加语义）；历史日志金额修正只走显式「重算」。

function round2(value: number): number {
  return Math.round(value * 100) / 100
}

export function ChannelDiscountDialog(props: {
  channelId: number
  // null = 添加；非 null = 编辑（回显生效值）。
  record: ChannelDiscountView | null
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const display = getCurrencyDisplay()
  const isEdit = props.record !== null
  const [startAt, setStartAt] = useState('')
  const [endAt, setEndAt] = useState('')
  const [amount, setAmount] = useState('')
  const [note, setNote] = useState('')
  const [reason, setReason] = useState('')
  const [submitting, setSubmitting] = useState(false)

  const openWithDefaults = (next: boolean) => {
    if (next) {
      const record = props.record
      setStartAt(timestampToDatetimeLocal(record?.effective_start_at ?? 0))
      setEndAt(timestampToDatetimeLocal(record?.effective_end_at ?? 0))
      setAmount(
        record && record.effective_amount_quota > 0
          ? String(
              round2(
                quotaToDisplayAmount(record.effective_amount_quota, display)
              )
            )
          : ''
      )
      setNote(record?.effective_note ?? '')
      setReason('')
    }
    props.onOpenChange(next)
  }

  const startTs = datetimeLocalToTimestamp(startAt)
  const endTs = datetimeLocalToTimestamp(endAt)
  const amountValue = Number(amount)
  const windowPaired = (startAt === '') === (endAt === '')
  const windowOrdered = startTs === 0 || endTs >= startTs
  const amountValid =
    amount === '' || (Number.isFinite(amountValue) && amountValue >= 0)
  const hasWindowOrAmount = startTs > 0 || (amount !== '' && amountValue > 0)

  // 编辑时按回显字符串比对变化（datetime-local 分钟精度，避免秒级截断误判）。
  const record = props.record
  const windowChanged =
    isEdit &&
    (startAt !== timestampToDatetimeLocal(record?.effective_start_at ?? 0) ||
      endAt !== timestampToDatetimeLocal(record?.effective_end_at ?? 0))
  const amountEcho =
    record && record.effective_amount_quota > 0
      ? String(
          round2(quotaToDisplayAmount(record.effective_amount_quota, display))
        )
      : ''
  const amountChanged = isEdit && amount !== amountEcho
  const noteChanged = isEdit && note !== (record?.effective_note ?? '')
  const anyChange = windowChanged || amountChanged || noteChanged

  const canSubmit =
    windowPaired &&
    windowOrdered &&
    amountValid &&
    hasWindowOrAmount &&
    (!isEdit || (reason.trim() !== '' && anyChange)) &&
    !submitting

  const submit = async () => {
    if (!canSubmit) return
    setSubmitting(true)
    try {
      let result
      if (isEdit && record) {
        const input: ChannelDiscountAdjustInput = {
          record_id: record.id,
          reason: reason.trim(),
        }
        if (windowChanged) {
          input.start_at = startTs
          input.end_at = endTs
        }
        if (amountChanged) {
          input.amount = amount === '' ? 0 : amountValue
        }
        if (noteChanged) {
          input.note = note
        }
        result = await adjustChannelDiscount(input)
      } else {
        result = await createChannelDiscount({
          channel_id: props.channelId,
          start_at: startTs,
          end_at: endTs,
          ...(amount !== '' ? { amount: amountValue } : {}),
          note,
        })
      }
      if (!result.success) {
        toast.error(result.message || t('Failed to save offer'))
        return
      }
      toast.success(t('Offer saved'))
      props.onOpenChange(false)
      void queryClient.invalidateQueries({
        queryKey: ['channel-discounts', props.channelId],
      })
      void queryClient.invalidateQueries({
        queryKey: ['channel-discount-credit', props.channelId],
      })
    } catch (e: unknown) {
      toast.error(e instanceof Error ? e.message : t('Failed to save offer'))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open={props.open} onOpenChange={openWithDefaults}>
      <DialogContent className='sm:max-w-[460px]'>
        <DialogHeader>
          <DialogTitle>{isEdit ? t('Edit Offer') : t('Add Offer')}</DialogTitle>
          <DialogDescription>
            {isEdit
              ? t(
                  'Edits append an adjustment record (old → new) and never overwrite the original. Historical log amounts are corrected only by an explicit recalculation.'
                )
              : t(
                  'Requests inside the no-discount window are receivable at 100% of the official price. The offer amount adds to the channel credit balance, deducted from receivables in log order; the balance never expires.'
                )}
          </DialogDescription>
        </DialogHeader>
        <div className='space-y-4'>
          <div className='grid grid-cols-2 gap-2'>
            <div className='space-y-2'>
              <Label htmlFor='channel-discount-start'>
                {t('No-Discount Window Start')}
              </Label>
              <Input
                id='channel-discount-start'
                type='datetime-local'
                value={startAt}
                onChange={(e) => setStartAt(e.target.value)}
              />
            </div>
            <div className='space-y-2'>
              <Label htmlFor='channel-discount-end'>
                {t('No-Discount Window End')}
              </Label>
              <Input
                id='channel-discount-end'
                type='datetime-local'
                value={endAt}
                onChange={(e) => setEndAt(e.target.value)}
              />
            </div>
          </div>
          {!windowPaired && (
            <p className='text-destructive text-xs'>
              {t('Window start and end must be filled in pairs')}
            </p>
          )}
          {!windowOrdered && (
            <p className='text-destructive text-xs'>
              {t('End time must not be earlier than start time')}
            </p>
          )}
          <div className='space-y-2'>
            <Label htmlFor='channel-discount-amount'>
              {t('Offer Amount')} ({getCurrencyLabel()})
            </Label>
            <Input
              id='channel-discount-amount'
              type='number'
              min={0}
              step='any'
              value={amount}
              onChange={(e) => setAmount(e.target.value)}
            />
            <p className='text-muted-foreground text-xs'>
              {t('Optional; adds to the channel credit balance')}
            </p>
          </div>
          <div className='space-y-2'>
            <Label htmlFor='channel-discount-note'>{t('Note')}</Label>
            <Textarea
              id='channel-discount-note'
              value={note}
              onChange={(e) => setNote(e.target.value)}
              rows={2}
            />
          </div>
          {isEdit && (
            <div className='space-y-2'>
              <Label htmlFor='channel-discount-reason'>
                {t('Adjust Reason')}
              </Label>
              <Textarea
                id='channel-discount-reason'
                value={reason}
                onChange={(e) => setReason(e.target.value)}
                rows={2}
              />
            </div>
          )}
          {!hasWindowOrAmount && (
            <p className='text-muted-foreground text-xs'>
              {t('Fill in a no-discount window or an offer amount')}
            </p>
          )}
          {isEdit && !anyChange && (
            <p className='text-muted-foreground text-xs'>
              {t('No fields changed')}
            </p>
          )}
        </div>
        <DialogFooter>
          <Button
            variant='outline'
            onClick={() => props.onOpenChange(false)}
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
