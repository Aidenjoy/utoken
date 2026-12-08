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
import { ChevronDown, ChevronRight, Pencil } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { StatusBadge } from '@/components/status-badge'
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

import { adjustUpstreamGraduation } from '../api'
import {
  displayAmountToQuota,
  formatUpstreamDiscountPercent,
  quotaToDisplayAmount,
} from '../lib'
import type { UpstreamGraduationRecord } from '../types'

// 转正记录列表：展示生效值（原始值叠加调整链最新值），可展开修改链、
// 可编辑（追加调整记录，不覆写原始行）。修改原因必填。

function triggerLabel(trigger: string, t: (key: string) => string): string {
  switch (trigger) {
    case 'manual':
      return t('Manual')
    case 'expire':
      return t('Expiry')
    case 'quota':
      return t('Quota Exhausted')
    default:
      return trigger
  }
}

// 调整链原值/新值是人类可读快照（折扣% / 额度金额），脏 JSON 原样兜底。
function formatGraduationValue(json: string): string {
  try {
    const value = JSON.parse(json) as {
      discount_after?: number
      quota_used?: number
    }
    const parts: string[] = []
    if (typeof value.discount_after === 'number') {
      parts.push(formatUpstreamDiscountPercent(value.discount_after))
    }
    if (typeof value.quota_used === 'number') {
      parts.push(formatQuotaWithCurrency(value.quota_used))
    }
    return parts.length > 0 ? parts.join(' / ') : json
  } catch {
    return json
  }
}

function GraduationAdjustmentDialog({
  record,
  open,
  onOpenChange,
}: {
  record: UpstreamGraduationRecord
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const display = getCurrencyDisplay()
  const [percent, setPercent] = useState('')
  const [quotaAmount, setQuotaAmount] = useState('')
  const [reason, setReason] = useState('')
  const [submitting, setSubmitting] = useState(false)

  const openWithDefaults = (next: boolean) => {
    if (next) {
      setPercent(
        String(Math.round(record.effective_discount_after * 10000) / 100)
      )
      setQuotaAmount(
        String(
          Math.round(
            quotaToDisplayAmount(record.effective_quota_used, display) * 100
          ) / 100
        )
      )
      setReason('')
    }
    onOpenChange(next)
  }

  const percentValue = Number(percent)
  const quotaValue = Number(quotaAmount)
  const percentValid =
    percent !== '' &&
    Number.isFinite(percentValue) &&
    percentValue > 0 &&
    percentValue <= 100
  const quotaValid =
    quotaAmount !== '' && Number.isFinite(quotaValue) && quotaValue >= 0
  const canSubmit =
    percentValid && quotaValid && reason.trim() !== '' && !submitting

  const submit = async () => {
    if (!canSubmit) return
    setSubmitting(true)
    try {
      const result = await adjustUpstreamGraduation({
        record_id: record.id,
        discount_after: percentValue / 100,
        quota_used: displayAmountToQuota(quotaValue, display),
        reason: reason.trim(),
      })
      if (!result.success) {
        toast.error(result.message || t('Failed to save adjustment'))
        return
      }
      toast.success(t('Adjustment saved'))
      onOpenChange(false)
      void queryClient.invalidateQueries({
        queryKey: ['upstream-trial', record.channel_id],
      })
      void queryClient.invalidateQueries({
        queryKey: ['upstream-discounts', record.channel_id],
      })
    } catch (e: unknown) {
      toast.error(
        e instanceof Error ? e.message : t('Failed to save adjustment')
      )
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={openWithDefaults}>
      <DialogContent className='sm:max-w-[460px]'>
        <DialogHeader>
          <DialogTitle>{t('Edit Graduation Record')}</DialogTitle>
          <DialogDescription>
            {t(
              'Edits append an adjustment record (old → new) and never overwrite the original. Logged call amounts are never rewritten.'
            )}
          </DialogDescription>
        </DialogHeader>
        <div className='space-y-4'>
          <div className='space-y-2'>
            <Label htmlFor='graduation-adjust-percent'>
              {t('Discount After')}
            </Label>
            <div className='flex items-center gap-2'>
              <Input
                id='graduation-adjust-percent'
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
          </div>
          <div className='space-y-2'>
            <Label htmlFor='graduation-adjust-quota'>
              {t('Quota Used')} ({getCurrencyLabel()})
            </Label>
            <Input
              id='graduation-adjust-quota'
              type='number'
              min={0}
              step='any'
              value={quotaAmount}
              onChange={(e) => setQuotaAmount(e.target.value)}
            />
          </div>
          <div className='space-y-2'>
            <Label htmlFor='graduation-adjust-reason'>
              {t('Adjust Reason')}
            </Label>
            <Textarea
              id='graduation-adjust-reason'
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

export function UpstreamGraduationRecords({
  records,
}: {
  records: UpstreamGraduationRecord[]
}) {
  const { t } = useTranslation()
  const [expandedId, setExpandedId] = useState<number | null>(null)
  const [editing, setEditing] = useState<UpstreamGraduationRecord | null>(null)

  if (records.length === 0) {
    return (
      <p className='text-muted-foreground text-xs'>
        {t('No graduation records')}
      </p>
    )
  }

  return (
    <div className='space-y-2'>
      <ul className='space-y-2'>
        {records.map((record) => {
          const expanded = expandedId === record.id
          const chain = record.adjustments ?? []
          return (
            <li key={record.id} className='rounded-lg border p-3 text-sm'>
              <div className='flex flex-wrap items-center gap-2'>
                <span className='font-mono text-xs'>{record.model_name}</span>
                <StatusBadge
                  label={triggerLabel(record.trigger, t)}
                  variant={record.trigger === 'manual' ? 'info' : 'warning'}
                  size='sm'
                  copyable={false}
                />
                <span className='text-muted-foreground text-xs'>
                  {formatTimestamp(record.created_at)}
                </span>
                {record.operator_name && (
                  <span className='text-muted-foreground text-xs'>
                    {record.operator_name}
                  </span>
                )}
                <div className='ml-auto flex items-center gap-1'>
                  {chain.length > 0 && (
                    <Button
                      variant='ghost'
                      size='sm'
                      className='h-7 px-2 text-xs'
                      onClick={() => setExpandedId(expanded ? null : record.id)}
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
                    onClick={() => setEditing(record)}
                  >
                    <Pencil className='size-3.5' />
                    {t('Edit')}
                  </Button>
                </div>
              </div>
              <div className='text-muted-foreground mt-1 flex flex-wrap gap-x-4 gap-y-1 text-xs'>
                <span>
                  {t('Quota Used')}:{' '}
                  {formatQuotaWithCurrency(record.effective_quota_used)}
                </span>
                <span>
                  {t('Discount After')}:{' '}
                  {formatUpstreamDiscountPercent(
                    record.effective_discount_after
                  )}
                </span>
              </div>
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
                        {formatGraduationValue(adjustment.old_value)} →{' '}
                        {formatGraduationValue(adjustment.new_value)}
                      </span>
                    </li>
                  ))}
                </ul>
              )}
            </li>
          )
        })}
      </ul>
      {editing && (
        <GraduationAdjustmentDialog
          record={editing}
          open={editing !== null}
          onOpenChange={(open) => {
            if (!open) setEditing(null)
          }}
        />
      )}
    </div>
  )
}
