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

import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'

import { deleteChannelDiscount } from '../api'
import type { ChannelDiscountView } from '../types'

// 删除渠道优惠：追加墓碑调整记录（原因必填），档案与变更痕迹保留，
// 生效值即刻失效；历史日志金额如需修正走显式「重算」。
export function ChannelDiscountDeleteDialog(props: {
  record: ChannelDiscountView
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [reason, setReason] = useState('')
  const [submitting, setSubmitting] = useState(false)

  // 受控打开由父组件翻转 open 触发，不经过 AlertDialog 的 onOpenChange，
  // 原因清空必须在 open 置真的 effect 里完成。
  useEffect(() => {
    if (props.open) setReason('')
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [props.open])

  const submit = async () => {
    if (reason.trim() === '' || submitting) return
    setSubmitting(true)
    try {
      const result = await deleteChannelDiscount({
        record_id: props.record.id,
        reason: reason.trim(),
      })
      if (!result.success) {
        toast.error(result.message || t('Failed to delete offer'))
        return
      }
      toast.success(t('Offer deleted'))
      props.onOpenChange(false)
      void queryClient.invalidateQueries({
        queryKey: ['channel-discounts', props.record.channel_id],
      })
    } catch (e: unknown) {
      toast.error(e instanceof Error ? e.message : t('Failed to delete offer'))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <AlertDialog open={props.open} onOpenChange={props.onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{t('Delete Offer')}</AlertDialogTitle>
          <AlertDialogDescription>
            {t(
              'Deletion appends a tombstone adjustment; the offer stays archived but stops applying immediately. Historical log amounts are corrected only by an explicit recalculation.'
            )}
          </AlertDialogDescription>
        </AlertDialogHeader>
        <div className='space-y-2'>
          <Label htmlFor='channel-discount-delete-reason'>
            {t('Delete Reason')}
          </Label>
          <Textarea
            id='channel-discount-delete-reason'
            value={reason}
            onChange={(e) => setReason(e.target.value)}
            rows={2}
          />
        </div>
        <AlertDialogFooter>
          <Button
            variant='outline'
            onClick={() => props.onOpenChange(false)}
            disabled={submitting}
          >
            {t('Cancel')}
          </Button>
          <Button
            variant='destructive'
            onClick={() => void submit()}
            disabled={reason.trim() === '' || submitting}
          >
            {submitting ? t('Deleting...') : t('Delete')}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
