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

import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'

import { deleteChannelTopup } from '../api'
import type { ChannelTopup } from '../types'

// 删除上游充值记录：物理删除，不留调整链；记录仅作档案，不影响任何计费口径。
export function ChannelTopupDeleteDialog(props: {
  record: ChannelTopup
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [submitting, setSubmitting] = useState(false)

  const submit = async () => {
    if (submitting) return
    setSubmitting(true)
    try {
      const result = await deleteChannelTopup(props.record.id)
      if (!result.success) {
        toast.error(result.message || t('Failed to delete top-up'))
        return
      }
      toast.success(t('Top-up deleted'))
      props.onOpenChange(false)
      void queryClient.invalidateQueries({
        queryKey: ['channel-topups', props.record.channel_id],
      })
      void queryClient.invalidateQueries({
        queryKey: ['channel-topups-summary'],
      })
    } catch (e: unknown) {
      toast.error(e instanceof Error ? e.message : t('Failed to delete top-up'))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <AlertDialog open={props.open} onOpenChange={props.onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{t('Delete Top-up')}</AlertDialogTitle>
          <AlertDialogDescription>
            {t(
              'This top-up record will be permanently deleted and cannot be undone.'
            )}
          </AlertDialogDescription>
        </AlertDialogHeader>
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
            disabled={submitting}
          >
            {submitting ? t('Deleting...') : t('Delete')}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
