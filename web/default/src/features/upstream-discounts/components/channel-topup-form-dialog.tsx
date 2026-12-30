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

import { createChannelTopup, updateChannelTopup } from '../api'
import {
  datetimeLocalToTimestamp,
  quotaToDisplayAmount,
  timestampToDatetimeLocal,
  topupAmountInputError,
  topupTimeInputError,
} from '../lib'
import type { ChannelTopup } from '../types'

// 新增/编辑上游充值记录：金额（站点展示币种，最多两位小数）、充值时间、
// 备注三项。记录仅作档案，不参与任何计费。

export function ChannelTopupFormDialog(props: {
  channelId: number
  // null = 新增；非 null = 编辑（回显当前值）。
  record: ChannelTopup | null
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const display = getCurrencyDisplay()
  const isEdit = props.record !== null
  const [amount, setAmount] = useState('')
  const [toppedUpAt, setToppedUpAt] = useState('')
  const [note, setNote] = useState('')
  const [submitting, setSubmitting] = useState(false)

  // 受控打开由父组件翻转 open 触发，不经过 Dialog 的 onOpenChange，
  // 回显必须在 open 置真的 effect 里完成。
  useEffect(() => {
    if (!props.open) return
    const record = props.record
    setAmount(
      record
        ? String(
            Math.round(
              quotaToDisplayAmount(record.amount_quota, display) * 100
            ) / 100
          )
        : ''
    )
    setToppedUpAt(timestampToDatetimeLocal(record?.topped_up_at ?? 0))
    setNote(record?.note ?? '')
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [props.open])

  const toppedUpAtTs = datetimeLocalToTimestamp(toppedUpAt)
  const amountError = topupAmountInputError(amount)
  const timeError = topupTimeInputError(toppedUpAtTs)
  const canSubmit = amountError === null && timeError === null && !submitting

  const submit = async () => {
    if (!canSubmit) return
    setSubmitting(true)
    try {
      const record = props.record
      const result =
        record !== null
          ? await updateChannelTopup({
              id: record.id,
              amount: Number(amount),
              topped_up_at: toppedUpAtTs,
              note,
            })
          : await createChannelTopup({
              channel_id: props.channelId,
              amount: Number(amount),
              topped_up_at: toppedUpAtTs,
              note,
            })
      if (!result.success) {
        toast.error(result.message || t('Failed to save top-up'))
        return
      }
      toast.success(t('Top-up saved'))
      props.onOpenChange(false)
      void queryClient.invalidateQueries({
        queryKey: ['channel-topups', props.channelId],
      })
      // 列表页的累计充值列依赖渠道汇总，保存后同步失效。
      void queryClient.invalidateQueries({
        queryKey: ['channel-topups-summary'],
      })
    } catch (e: unknown) {
      toast.error(e instanceof Error ? e.message : t('Failed to save top-up'))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open={props.open} onOpenChange={props.onOpenChange}>
      <DialogContent className='sm:max-w-[460px]'>
        <DialogHeader>
          <DialogTitle>
            {isEdit ? t('Edit Top-up') : t('Add Top-up')}
          </DialogTitle>
          <DialogDescription>
            {t(
              'Top-up records are for reference only and are not used in any billing calculation.'
            )}
          </DialogDescription>
        </DialogHeader>
        <div className='space-y-4'>
          <div className='space-y-2'>
            <Label htmlFor='channel-topup-amount'>
              {t('Top-up Amount')} ({getCurrencyLabel()})
            </Label>
            <Input
              id='channel-topup-amount'
              type='number'
              step='0.01'
              value={amount}
              onChange={(e) => setAmount(e.target.value)}
            />
            <p className='text-muted-foreground text-xs'>
              {t(
                'Enter the amount in the current system display currency, with at most two decimals.'
              )}
            </p>
            {amountError !== null && (
              <p className='text-destructive text-xs'>{t(amountError)}</p>
            )}
          </div>
          <div className='space-y-2'>
            <Label htmlFor='channel-topup-time'>{t('Top-up Time')}</Label>
            <Input
              id='channel-topup-time'
              type='datetime-local'
              value={toppedUpAt}
              onChange={(e) => setToppedUpAt(e.target.value)}
            />
            {timeError !== null && (
              <p className='text-destructive text-xs'>{t(timeError)}</p>
            )}
          </div>
          <div className='space-y-2'>
            <Label htmlFor='channel-topup-note'>{t('Note')}</Label>
            <Textarea
              id='channel-topup-note'
              value={note}
              onChange={(e) => setNote(e.target.value)}
              rows={3}
            />
          </div>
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
