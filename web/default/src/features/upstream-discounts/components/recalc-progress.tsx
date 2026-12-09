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
  controlChannelDiscountRecalc,
  listChannelDiscountRecalcJobs,
} from '../api'
import {
  isRecalcTaskActive,
  recalcJobsPollIntervalMs,
  shouldToastQueryError,
} from '../lib'
import { RecalcJobCard } from './recalc-job-card'

// 面板内联重算进度：只轮询任务状态（活动时 2.5s，终态/出错即停），
// 展示进度条与 processed/total，可暂停/取消/续跑。查询出错（如后端未部署
// 返回 404）只提示一次并停止轮询，绝不循环重试刷屏。
export function RecalcProgress(props: { channelId: number }) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [controlling, setControlling] = useState(false)
  const prevActiveRef = useRef(false)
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
    retry: false,
    refetchInterval: (query) =>
      recalcJobsPollIntervalMs(query.state.data, query.state.error != null),
  })

  // 错误只在「正常→出错」跳变时提示一次；恢复后重置，再次出错可再提示。
  useEffect(() => {
    const nowErrored = error != null
    if (shouldToastQueryError(prevErroredRef.current, nowErrored)) {
      toast.error(t('Failed to load recalculation jobs'))
    }
    prevErroredRef.current = nowErrored
  }, [error, t])

  const activeJobs = (jobs ?? []).filter(isRecalcTaskActive)

  // 活动任务全部结束后刷新优惠余额与日志金额（重算写回已生效）。
  useEffect(() => {
    const nowActive = activeJobs.length > 0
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
  }, [activeJobs.length, props.channelId, queryClient])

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

  if (activeJobs.length === 0) return null

  return (
    <div className='space-y-2'>
      <h4 className='text-sm font-medium'>{t('Recalculation in progress')}</h4>
      <ul className='space-y-2'>
        {activeJobs.map((task) => (
          <RecalcJobCard
            key={task.task_id}
            task={task}
            onControl={(taskId, action) => void control(taskId, action)}
            busy={controlling}
          />
        ))}
      </ul>
    </div>
  )
}
