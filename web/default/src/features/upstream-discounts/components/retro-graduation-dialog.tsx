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
import { getCurrencyDisplay, getCurrencyLabel } from '@/lib/currency'

import { createRetroGraduation } from '../api'
import { datetimeLocalToTimestamp, displayAmountToQuota } from '../lib'

// 手工补录（渠道级）：给已转商的渠道补录历史优惠窗口（生效时间→结束时间），
// 窗口内该渠道全部模型上游成本按 0 计。优惠金额仅存档备查（可选，不参与
// 计费）；不触碰渠道折扣 map。历史日志如需按新口径修正走「重新计算」。

export function RetroGraduationDialog({
  channelId,
  open,
  onOpenChange,
}: {
  channelId: number
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const display = getCurrencyDisplay()
  const [creditAmount, setCreditAmount] = useState('')
  const [effectiveAt, setEffectiveAt] = useState('')
  const [creditEndAt, setCreditEndAt] = useState('')
  const [submitting, setSubmitting] = useState(false)

  const openWithDefaults = (next: boolean) => {
    if (next) {
      setCreditAmount('')
      setEffectiveAt('')
      setCreditEndAt('')
    }
    onOpenChange(next)
  }

  const creditValue = Number(creditAmount)
  const effectiveTs = datetimeLocalToTimestamp(effectiveAt)
  const endTs = datetimeLocalToTimestamp(creditEndAt)
  const now = Math.floor(Date.now() / 1000)
  const creditValid =
    creditAmount === '' || (Number.isFinite(creditValue) && creditValue >= 0)
  const effectiveValid = effectiveTs <= now
  const windowStart = effectiveTs > 0 ? effectiveTs : now
  const endValid = endTs === 0 || endTs >= windowStart
  const canSubmit = creditValid && effectiveValid && endValid && !submitting

  const submit = async () => {
    if (!canSubmit) return
    setSubmitting(true)
    try {
      const result = await createRetroGraduation({
        channel_id: channelId,
        credit_quota:
          creditAmount === '' ? 0 : displayAmountToQuota(creditValue, display),
        effective_at: effectiveTs,
        credit_end_at: endTs,
      })
      if (!result.success) {
        toast.error(result.message || t('Failed to save retro credit'))
        return
      }
      toast.success(t('Retro credit saved'))
      onOpenChange(false)
      void queryClient.invalidateQueries({
        queryKey: ['upstream-trial', channelId],
      })
    } catch (e: unknown) {
      toast.error(
        e instanceof Error ? e.message : t('Failed to save retro credit')
      )
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={openWithDefaults}>
      <DialogContent className='sm:max-w-[460px]'>
        <DialogHeader>
          <DialogTitle>{t('Add Retro Credit')}</DialogTitle>
          <DialogDescription>
            {t(
              'Retro credit records a historical upstream coupon window for this channel. Upstream cost is 0 for all models inside the window; channel discounts and logged call amounts are never changed. Use Recalculate on the channel list to apply the window to historical logs.'
            )}
          </DialogDescription>
        </DialogHeader>
        <div className='space-y-4'>
          <div className='space-y-2'>
            <Label htmlFor='retro-credit'>
              {t('Credit Amount')} ({getCurrencyLabel()})
            </Label>
            <Input
              id='retro-credit'
              type='number'
              min={0}
              step='any'
              value={creditAmount}
              onChange={(e) => setCreditAmount(e.target.value)}
            />
            <p className='text-muted-foreground text-xs'>
              {t('Optional; for reference only')}
            </p>
          </div>
          <div className='grid grid-cols-2 gap-2'>
            <div className='space-y-2'>
              <Label htmlFor='retro-effective'>{t('Effective At')}</Label>
              <Input
                id='retro-effective'
                type='datetime-local'
                value={effectiveAt}
                onChange={(e) => setEffectiveAt(e.target.value)}
              />
              <p className='text-muted-foreground text-xs'>
                {t('Leave empty to start from now')}
              </p>
            </div>
            <div className='space-y-2'>
              <Label htmlFor='retro-credit-end'>{t('End At')}</Label>
              <Input
                id='retro-credit-end'
                type='datetime-local'
                value={creditEndAt}
                onChange={(e) => setCreditEndAt(e.target.value)}
              />
              <p className='text-muted-foreground text-xs'>
                {t('Leave empty to keep the credit open-ended')}
              </p>
            </div>
          </div>
          {!effectiveValid && (
            <p className='text-destructive text-xs'>
              {t('Effective time must not be later than now')}
            </p>
          )}
          {!endValid && (
            <p className='text-destructive text-xs'>
              {t('End time must not be earlier than start time')}
            </p>
          )}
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
