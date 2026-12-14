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

import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'

import {
  controlChannelDiscountRecalc,
  listChannelDiscountRecalcJobs,
} from '../api'
import { recalcJobsPollIntervalMs, shouldToastQueryError } from '../lib'
import { RecalcJobCard } from './recalc-job-card'

// 重算任务历史：最近任务逐条展示（状态/进度/计数/失败原因/跳过清单），
// 活动时 2.5s 轮询，终态/出错即停；paused/incomplete 可从断点续跑。
export function RecalcHistoryDialog(props: {
  channelId: number
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [controlling, setControlling] = useState(false)
  const prevErroredRef = useRef(false)

  const { data: jobs, error } = useQuery({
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
    retry: false,
    refetchInterval: (query) =>
      recalcJobsPollIntervalMs(query.state.data, query.state.error != null),
  })

  useEffect(() => {
    const nowErrored = error != null
    if (shouldToastQueryError(prevErroredRef.current, nowErrored)) {
      toast.error(t('Failed to load recalculation jobs'))
    }
    prevErroredRef.current = nowErrored
  }, [error, t])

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
    <Dialog open={props.open} onOpenChange={props.onOpenChange}>
      <DialogContent className='sm:max-w-[640px]'>
        <DialogHeader>
          <DialogTitle>{t('Recalculation History')}</DialogTitle>
          <DialogDescription>
            {t(
              'Recent recalculation jobs with progress, counters and failure reasons. Paused or incomplete jobs can be resumed from their checkpoint.'
            )}
          </DialogDescription>
        </DialogHeader>
        <div className='max-h-[480px] space-y-2 overflow-y-auto'>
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
      </DialogContent>
    </Dialog>
  )
}
