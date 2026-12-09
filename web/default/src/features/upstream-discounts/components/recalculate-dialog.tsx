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
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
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

import {
  controlChannelDiscountRecalc,
  listChannelDiscountRecalcJobs,
  startChannelDiscountRecalc,
} from '../api'
import { datetimeLocalToTimestamp } from '../lib'
import { RecalcJobCard } from './recalc-job-card'

const ACTIVE_POLL_INTERVAL_MS = 2000

// 渠道重算（异步后台任务）：发起（可选写回范围 / 全量重跑）+ 任务列表
// （进度/计数/跳过清单，活动时 2s 轮询）+ 暂停/取消/断点续跑。
// 累计始终从渠道第一条日志起，时间范围只限制写回；任务结束刷新余额与日志。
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
  const [controlling, setControlling] = useState(false)
  const prevActiveRef = useRef(false)

  const { data: jobs } = useQuery({
    queryKey: ['channel-recalc-jobs', props.channelId],
    queryFn: async () => {
      const result = await listChannelDiscountRecalcJobs(props.channelId)
      if (!result.success) {
        throw new Error(
          result.message || t('Failed to load recalculation jobs')
        )
      }
      return result.data ?? []
    },
    enabled: props.open,
    refetchInterval: (query) => {
      const data = query.state.data
      const hasActive = (data ?? []).some(
        (task) => task.status === 'pending' || task.status === 'running'
      )
      return hasActive ? ACTIVE_POLL_INTERVAL_MS : false
    },
  })

  // 活动任务全部结束后刷新优惠余额与日志金额（重算写回已生效）。
  useEffect(() => {
    const nowActive = (jobs ?? []).some(
      (task) => task.status === 'pending' || task.status === 'running'
    )
    if (prevActiveRef.current && !nowActive) {
      void queryClient.invalidateQueries({
        queryKey: ['channel-discounts', props.channelId],
      })
      void queryClient.invalidateQueries({
        queryKey: ['channel-discount-credit', props.channelId],
      })
      void queryClient.invalidateQueries({ queryKey: ['logs'] })
    }
    prevActiveRef.current = nowActive
  }, [jobs, props.channelId, queryClient])

  const openWithDefaults = (next: boolean) => {
    if (next) {
      setStartAt('')
      setEndAt('')
    }
    props.onOpenChange(next)
  }

  const startTs = datetimeLocalToTimestamp(startAt)
  const endTs = datetimeLocalToTimestamp(endAt)
  const rangeValid =
    (startAt === '') === (endAt === '') && (startTs === 0 || endTs >= startTs)
  const hasActive = (jobs ?? []).some(
    (task) => task.status === 'pending' || task.status === 'running'
  )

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
    } catch (e: unknown) {
      toast.error(
        e instanceof Error ? e.message : t('Failed to start recalculation')
      )
    } finally {
      setStarting(false)
    }
  }

  const control = async (
    taskId: string,
    action: 'pause' | 'cancel' | 'resume'
  ) => {
    if (controlling) return
    setControlling(true)
    try {
      const result = await controlChannelDiscountRecalc({
        task_id: taskId,
        action,
      })
      if (!result.success) {
        toast.error(result.message || t('Failed to control recalculation'))
        return
      }
      void queryClient.invalidateQueries({
        queryKey: ['channel-recalc-jobs', props.channelId],
      })
    } catch (e: unknown) {
      toast.error(
        e instanceof Error ? e.message : t('Failed to control recalculation')
      )
    } finally {
      setControlling(false)
    }
  }

  return (
    <Dialog open={props.open} onOpenChange={openWithDefaults}>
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
              disabled={!rangeValid || starting || hasActive}
              onClick={() => void start(false)}
            >
              {starting ? t('Starting...') : t('Start Recalculation')}
            </Button>
            <Button
              variant='outline'
              disabled={!rangeValid || starting || hasActive}
              onClick={() => void start(true)}
            >
              {t('Full Restart')}
            </Button>
            {hasActive && (
              <span className='text-muted-foreground text-xs'>
                {t('A recalculation is already running for this channel')}
              </span>
            )}
          </div>
          <div className='max-h-[400px] space-y-2 overflow-y-auto'>
            {(jobs ?? []).length === 0 ? (
              <p className='text-muted-foreground text-xs'>
                {t('No recalculation jobs yet')}
              </p>
            ) : (
              <ul className='space-y-2'>
                {(jobs ?? []).map((task) => (
                  <RecalcJobCard
                    key={task.task_id}
                    task={task}
                    onControl={(taskId, action) => void control(taskId, action)}
                    busy={controlling}
                  />
                ))}
              </ul>
            )}
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}
