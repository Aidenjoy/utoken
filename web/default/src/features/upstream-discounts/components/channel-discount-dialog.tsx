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
import { useEffect, useState } from 'react'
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
  offerAmountInputError,
  offerWindowInputError,
  quotaToDisplayAmount,
  timestampToDatetimeLocal,
} from '../lib'
import type {
  ChannelDiscountAdjustInput,
  ChannelDiscountKind,
  ChannelDiscountView,
} from '../types'

// 添加/编辑渠道优惠：两种互斥类型二选一——未优惠时间（起止成对必填，
// 过去/未来均可）或充值/作废金额（必填、非 0、带符号，正=对方充值，
// 负=对方作废/扣回）。一条记录不能同时含两类字段（前端按类型只渲染对应
// 输入，后端同样强制校验）。编辑追加调整记录（原因必填），只提交实际
// 变化的字段；历史日志金额修正只走显式「重算」。

function round2(value: number): number {
  return Math.round(value * 100) / 100
}

export function ChannelDiscountDialog(props: {
  channelId: number
  // 记录类型（互斥）：添加时由入口决定，编辑时取记录自身类型。
  kind: ChannelDiscountKind
  // null = 添加；非 null = 编辑（回显生效值）。
  record: ChannelDiscountView | null
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const display = getCurrencyDisplay()
  const isEdit = props.record !== null
  const isWindow = props.kind === 'window'
  const [startAt, setStartAt] = useState('')
  const [endAt, setEndAt] = useState('')
  const [amount, setAmount] = useState('')
  const [note, setNote] = useState('')
  const [reason, setReason] = useState('')
  const [submitting, setSubmitting] = useState(false)

  const amountEchoOf = (record: ChannelDiscountView | null): string =>
    record && record.effective_amount_quota !== 0
      ? String(
          round2(quotaToDisplayAmount(record.effective_amount_quota, display))
        )
      : ''

  // 受控打开由父组件翻转 open 触发（编辑/添加入口），不经过 Dialog 的
  // onOpenChange，回显必须在 open 置真的 effect 里完成。
  useEffect(() => {
    if (!props.open) return
    const record = props.record
    setStartAt(timestampToDatetimeLocal(record?.effective_start_at ?? 0))
    setEndAt(timestampToDatetimeLocal(record?.effective_end_at ?? 0))
    setAmount(amountEchoOf(record))
    setNote(record?.effective_note ?? '')
    setReason('')
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [props.open])

  const startTs = datetimeLocalToTimestamp(startAt)
  const endTs = datetimeLocalToTimestamp(endAt)
  const windowError = isWindow ? offerWindowInputError(startTs, endTs) : null
  const amountError = !isWindow ? offerAmountInputError(amount) : null
  const inputValid = windowError === null && amountError === null

  // 编辑时按回显字符串比对变化（datetime-local 分钟精度，避免秒级截断误判）。
  const record = props.record
  const windowChanged =
    isEdit &&
    isWindow &&
    (startAt !== timestampToDatetimeLocal(record?.effective_start_at ?? 0) ||
      endAt !== timestampToDatetimeLocal(record?.effective_end_at ?? 0))
  const amountChanged = isEdit && !isWindow && amount !== amountEchoOf(record)
  const noteChanged = isEdit && note !== (record?.effective_note ?? '')
  const anyChange = windowChanged || amountChanged || noteChanged

  const canSubmit =
    inputValid &&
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
          input.amount = Number(amount)
        }
        if (noteChanged) {
          input.note = note
        }
        result = await adjustChannelDiscount(input)
      } else {
        result = await createChannelDiscount({
          channel_id: props.channelId,
          record_type: props.kind,
          ...(isWindow
            ? { start_at: startTs, end_at: endTs }
            : { amount: Number(amount) }),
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

  const addTitle = isWindow ? t('Add No-Discount Time') : t('Add Amount')

  let descriptionKey =
    'Signed amount: positive = upstream recharge, negative = void / clawback. Amounts sum into the channel credit balance (floored at 0), deducted from receivables in log order; the balance never expires.'
  if (isEdit) {
    descriptionKey =
      'Edits append an adjustment record (old → new) and never overwrite the original. Historical log amounts are corrected only by an explicit recalculation.'
  } else if (isWindow) {
    descriptionKey =
      'Requests inside the no-discount window are receivable at 100% of the official price; requests outside use the channel purchase discount.'
  }

  return (
    <Dialog open={props.open} onOpenChange={props.onOpenChange}>
      <DialogContent className='sm:max-w-[460px]'>
        <DialogHeader>
          <DialogTitle>{isEdit ? t('Edit Offer') : addTitle}</DialogTitle>
          <DialogDescription>{t(descriptionKey)}</DialogDescription>
        </DialogHeader>
        <div className='space-y-4'>
          {isWindow ? (
            <>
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
              {windowError !== null && (
                <p className='text-destructive text-xs'>{t(windowError)}</p>
              )}
            </>
          ) : (
            <div className='space-y-2'>
              <Label htmlFor='channel-discount-amount'>
                {t('Offer Amount')} ({getCurrencyLabel()})
              </Label>
              <Input
                id='channel-discount-amount'
                type='number'
                step='any'
                value={amount}
                onChange={(e) => setAmount(e.target.value)}
              />
              <p className='text-muted-foreground text-xs'>
                {t(
                  'Positive = upstream recharge; negative = void / clawback. Required and cannot be zero.'
                )}
              </p>
              {amountError !== null && (
                <p className='text-destructive text-xs'>{t(amountError)}</p>
              )}
            </div>
          )}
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
