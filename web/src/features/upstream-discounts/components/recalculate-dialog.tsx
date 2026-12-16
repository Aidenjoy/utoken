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
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

import { startChannelDiscountRecalc } from '../api'
import { datetimeLocalToTimestamp } from '../lib'

// 渠道重算发起弹窗：只创建后台任务（POST 立即返回 202 + 任务 id），
// 成功后关闭弹窗；进度在面板内联展示，历史在「重算历史」弹窗查看。
// 累计始终从渠道第一条日志起，时间范围只限制写回。
export function RecalculateDialog(props: {
  channelId: number
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [startAt, setStartAt] = useState('')
  const [endAt, setEndAt] = useState('')
  const [starting, setStarting] = useState(false)

  // 受控打开由父组件翻转 open 触发，不经过 Dialog 的 onOpenChange，
  // 写回范围清空必须在 open 置真的 effect 里完成。
  useEffect(() => {
    if (props.open) {
      setStartAt('')
      setEndAt('')
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [props.open])

  const startTs = datetimeLocalToTimestamp(startAt)
  const endTs = datetimeLocalToTimestamp(endAt)
  const rangeValid =
    (startAt === '') === (endAt === '') && (startTs === 0 || endTs >= startTs)

  const start = async (restart: boolean) => {
    if (!rangeValid || starting) return
    setStarting(true)
    try {
      const result = await startChannelDiscountRecalc({
        channel_id: props.channelId,
        start_at: startTs,
        end_at: endTs,
        restart,
      })
      if (!result.success) {
        toast.error(result.message || t('Failed to start recalculation'))
        return
      }
      toast.success(t('Recalculation started'))
      void queryClient.invalidateQueries({
        queryKey: ['channel-recalc-jobs', props.channelId],
      })
      props.onOpenChange(false)
    } catch (e: unknown) {
      toast.error(
        e instanceof Error ? e.message : t('Failed to start recalculation')
      )
    } finally {
      setStarting(false)
    }
  }

  return (
    <Dialog open={props.open} onOpenChange={props.onOpenChange}>
      <DialogContent className='sm:max-w-[640px]'>
        <DialogHeader>
          <DialogTitle>{t('Channel Recalculation')}</DialogTitle>
          <DialogDescription>
            {t(
              'Accumulation always starts from the first log of the channel; the time range only limits which rows are written back. Runs in the background and can be paused or resumed.'
            )}
          </DialogDescription>
        </DialogHeader>
        <div className='space-y-4'>
          <div className='grid grid-cols-2 gap-2'>
            <div className='space-y-2'>
              <Label htmlFor='channel-recalc-start'>
                {t('Write-back Start')}
              </Label>
              <Input
                id='channel-recalc-start'
                type='datetime-local'
                value={startAt}
                onChange={(e) => setStartAt(e.target.value)}
              />
            </div>
            <div className='space-y-2'>
              <Label htmlFor='channel-recalc-end'>{t('Write-back End')}</Label>
              <Input
                id='channel-recalc-end'
                type='datetime-local'
                value={endAt}
                onChange={(e) => setEndAt(e.target.value)}
              />
            </div>
          </div>
          {!rangeValid && (
            <p className='text-destructive text-xs'>
              {t('Range must be paired and end must not be earlier than start')}
            </p>
          )}
          <div className='flex flex-wrap items-center gap-2'>
            <Button
              disabled={!rangeValid || starting}
              onClick={() => void start(false)}
            >
              {starting ? t('Starting...') : t('Start Recalculation')}
            </Button>
            <Button
              variant='outline'
              disabled={!rangeValid || starting}
              onClick={() => void start(true)}
            >
              {t('Full Restart')}
            </Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}
