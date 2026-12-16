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
import { ChevronDown, ChevronRight } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { formatQuotaWithCurrency } from '@/lib/currency'
import { formatTimestamp } from '@/lib/format'

import {
  CREDIT_AMOUNT_FORMAT_OPTIONS,
  isRecalcTaskActive,
  recalcDisplayStatus,
} from '../lib'
import type { ChannelRecalcTask } from '../types'

// 单个重算任务卡片：状态/阶段、进度与计数（processed/total）、累计应收/抵扣、
// 跳过清单、发起人与完成时间；活动任务可暂停/取消，paused/incomplete 可续跑。

export function RecalcJobCard(props: {
  task: ChannelRecalcTask
  onControl: (taskId: string, action: 'pause' | 'cancel' | 'resume') => void
  busy: boolean
}) {
  const { t } = useTranslation()
  const [showSkipped, setShowSkipped] = useState(false)
  const task = props.task
  const active = isRecalcTaskActive(task)
  const phase = task.result?.phase ?? task.state?.phase ?? ''
  const stats = task.result ?? task.state
  const progress = task.state?.progress ?? (phase === 'completed' ? 100 : 0)
  const skipped = stats?.skipped ?? []
  const skippedTotal = stats?.skipped_total ?? 0
  const total = stats?.total ?? 0
  const createdBy = task.payload?.created_by ?? stats?.created_by ?? ''
  const finishedAt = task.result?.finished_at ?? task.state?.finished_at ?? 0
  const startAt = task.payload?.start_at ?? 0
  const endAt = task.payload?.end_at ?? 0
  const canResume = !active && (phase === 'paused' || phase === 'incomplete')
  const badge = recalcDisplayStatus(task)

  return (
    <li className='rounded-lg border p-3 text-sm'>
      <div className='flex flex-wrap items-center gap-2'>
        <StatusBadge
          label={t(badge.labelKey)}
          variant={badge.variant}
          size='sm'
          copyable={false}
        />
        <span className='text-muted-foreground text-xs'>
          {formatTimestamp(task.created_at)}
        </span>
        <span className='text-muted-foreground text-xs'>
          {t('Write-back Range')}:{' '}
          {startAt > 0
            ? `${formatTimestamp(startAt)} ~ ${endAt > 0 ? formatTimestamp(endAt) : t('Present')}`
            : t('Full history')}
        </span>
        {createdBy && (
          <span className='text-muted-foreground text-xs'>
            {t('Created By')}: {createdBy}
          </span>
        )}
        {finishedAt > 0 && (
          <span className='text-muted-foreground text-xs'>
            {t('Finished At')}: {formatTimestamp(finishedAt)}
          </span>
        )}
        <div className='ml-auto flex items-center gap-1'>
          {active && phase !== 'paused' && (
            <>
              <Button
                variant='ghost'
                size='sm'
                className='h-7 px-2 text-xs'
                disabled={props.busy || task.status === 'pending'}
                onClick={() => props.onControl(task.task_id, 'pause')}
              >
                {t('Pause')}
              </Button>
              <Button
                variant='ghost'
                size='sm'
                className='text-destructive h-7 px-2 text-xs'
                disabled={props.busy}
                onClick={() => props.onControl(task.task_id, 'cancel')}
              >
                {t('Cancel')}
              </Button>
            </>
          )}
          {canResume && (
            <Button
              variant='outline'
              size='sm'
              className='h-7 px-2 text-xs'
              disabled={props.busy}
              onClick={() => props.onControl(task.task_id, 'resume')}
            >
              {t('Resume')}
            </Button>
          )}
        </div>
      </div>
      <div className='mt-2'>
        <div className='bg-muted h-1.5 overflow-hidden rounded'>
          <div
            className='bg-primary h-full rounded transition-all'
            style={{ width: `${Math.min(100, Math.max(0, progress))}%` }}
          />
        </div>
        <div className='text-muted-foreground mt-1 flex flex-wrap gap-x-4 gap-y-1 text-xs'>
          <span>
            {t('Progress')}: {progress}%
          </span>
          <span>
            {t('Processed')}: {stats?.processed ?? 0}
            {total > 0 ? ` / ${total}` : ''}
          </span>
          <span>
            {t('Updated')}: {stats?.updated ?? 0}
          </span>
          <span>
            {t('Tasks Updated')}: {stats?.tasks_updated ?? 0}
          </span>
          <span>
            {t('Stats Updated')}: {stats?.stats_updated ?? 0}
          </span>
          <span>
            {t('Cumulative Receivable')}:{' '}
            {formatQuotaWithCurrency(
              stats?.receivable_cum ?? 0,
              CREDIT_AMOUNT_FORMAT_OPTIONS
            )}
          </span>
          <span>
            {t('Cumulative Deducted')}:{' '}
            {formatQuotaWithCurrency(
              stats?.deducted_cum ?? 0,
              CREDIT_AMOUNT_FORMAT_OPTIONS
            )}
          </span>
        </div>
      </div>
      {(task.error || stats?.last_error) && (
        <p className='text-destructive mt-1 text-xs'>
          {task.error || stats?.last_error}
        </p>
      )}
      {skippedTotal > 0 && (
        <div className='mt-1'>
          <Button
            variant='ghost'
            size='sm'
            className='h-7 px-2 text-xs'
            onClick={() => setShowSkipped(!showSkipped)}
          >
            {showSkipped ? (
              <ChevronDown className='size-3.5' />
            ) : (
              <ChevronRight className='size-3.5' />
            )}
            {t('Skipped Rows')} ({skippedTotal})
          </Button>
          {showSkipped && (
            <ul className='mt-1 max-h-40 space-y-1 overflow-y-auto border-t pt-2'>
              {skipped.map((row) => (
                <li
                  key={row.log_id}
                  className='text-muted-foreground font-mono text-xs'
                >
                  #{row.log_id}
                  {row.request_id ? ` · ${row.request_id}` : ''}
                  {row.task_id ? ` · ${row.task_id}` : ''}
                  {row.model_name ? ` · ${row.model_name}` : ''} · {row.reason}
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </li>
  )
}
