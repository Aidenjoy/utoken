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
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { getCurrencyDisplay, getCurrencyLabel } from '@/lib/currency'

import { createRetroGraduation } from '../api'
import { datetimeLocalToTimestamp, displayAmountToQuota } from '../lib'
import type { UpstreamDiscountMap } from '../types'

// 手工补录：已转商（折扣非 0、无生效测试计划）的渠道×模型补录历史优惠
// （金额 + 可选历史转商时间 + 转正折扣）。补录优惠与返利同口径在读时抵扣
// 「上游实收」净值；不触碰渠道折扣 map，不影响之后的请求计费。

export function RetroGraduationDialog({
  channelId,
  models,
  discounts,
  open,
  onOpenChange,
}: {
  channelId: number
  models: string[]
  discounts: UpstreamDiscountMap
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const display = getCurrencyDisplay()
  const [model, setModel] = useState('')
  const [creditAmount, setCreditAmount] = useState('')
  const [effectiveAt, setEffectiveAt] = useState('')
  const [creditEndAt, setCreditEndAt] = useState('')
  const [percent, setPercent] = useState('100')
  const [submitting, setSubmitting] = useState(false)

  const openWithDefaults = (next: boolean) => {
    if (next) {
      const first = models[0] ?? ''
      setModel(first)
      setCreditAmount('')
      setEffectiveAt('')
      setCreditEndAt('')
      setPercent(String(Math.round((discounts[first] ?? 1) * 10000) / 100))
    }
    onOpenChange(next)
  }

  const creditValue = Number(creditAmount)
  const percentValue = Number(percent)
  const effectiveTs = datetimeLocalToTimestamp(effectiveAt)
  const endTs = datetimeLocalToTimestamp(creditEndAt)
  const now = Math.floor(Date.now() / 1000)
  const creditValid =
    creditAmount !== '' && Number.isFinite(creditValue) && creditValue > 0
  const percentValid =
    percent !== '' &&
    Number.isFinite(percentValue) &&
    percentValue > 0 &&
    percentValue <= 100
  const effectiveValid = effectiveTs <= now
  const windowStart = effectiveTs > 0 ? effectiveTs : now
  const endValid = endTs === 0 || endTs >= windowStart
  const canSubmit =
    model !== '' &&
    creditValid &&
    percentValid &&
    effectiveValid &&
    endValid &&
    !submitting

  const submit = async () => {
    if (!canSubmit) return
    setSubmitting(true)
    try {
      const result = await createRetroGraduation({
        channel_id: channelId,
        model_name: model,
        credit_quota: displayAmountToQuota(creditValue, display),
        effective_at: effectiveTs,
        credit_end_at: endTs,
        discount: percentValue / 100,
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
              'Retro credit records a historical upstream coupon for an already-commercial model. It offsets upstream received in the period at read time; channel discounts and logged call amounts are never changed.'
            )}
          </DialogDescription>
        </DialogHeader>
        <div className='space-y-4'>
          <div className='space-y-2'>
            <Label htmlFor='retro-model'>{t('Model')}</Label>
            <NativeSelect
              id='retro-model'
              className='w-full'
              value={model}
              onChange={(e) => {
                const next = e.target.value
                setModel(next)
                setPercent(
                  String(Math.round((discounts[next] ?? 1) * 10000) / 100)
                )
              }}
            >
              {models.map((name) => (
                <NativeSelectOption key={name} value={name}>
                  {name}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          </div>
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
          <div className='space-y-2'>
            <Label htmlFor='retro-percent'>{t('Graduate Discount')}</Label>
            <div className='flex items-center gap-2'>
              <Input
                id='retro-percent'
                type='number'
                min={0}
                max={100}
                step='any'
                value={percent}
                onChange={(e) => setPercent(e.target.value)}
              />
              <span className='text-muted-foreground text-sm'>%</span>
            </div>
            {!percentValid && percent !== '' && (
              <p className='text-destructive text-xs'>
                {t('Discount must be between 0% (exclusive) and 100%')}
              </p>
            )}
            <p className='text-muted-foreground text-xs'>
              {t(
                'For retro entries the discount is archival only; the channel keeps its current commercial discount.'
              )}
            </p>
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
