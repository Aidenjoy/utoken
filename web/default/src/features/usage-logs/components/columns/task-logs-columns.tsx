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
import type { ColumnDef } from '@tanstack/react-table'
import { Info, Music, RefreshCw } from 'lucide-react'
/* eslint-disable react-refresh/only-export-components */
import { useState, useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { StatusBadge } from '@/components/status-badge'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { getUserAvatarFallback, getUserAvatarStyle } from '@/lib/avatar'
import { formatTimestampToDate, formatLogQuota } from '@/lib/format'
import { cn } from '@/lib/utils'

import { refetchTaskLog } from '../../api'
import {
  REFETCH_RESULT_TOAST,
  TASK_ACTIONS,
  TASK_STATUS,
} from '../../constants'
import { getTaskUpstreamProfit } from '../../lib/format'
import { taskActionMapper, taskStatusMapper } from '../../lib/mappers'
import type { TaskLog, LogsScope } from '../../types'
import {
  AudioPreviewDialog,
  type AudioClip,
} from '../dialogs/audio-preview-dialog'
import { FailReasonDialog } from '../dialogs/fail-reason-dialog'
import { TaskDetailsDialog } from '../dialogs/task-details-dialog'
import { ModelBadge } from '../model-badge'
import { useUsageLogsContext } from '../usage-logs-provider'
import {
  createDurationColumn,
  createChannelColumn,
  createProgressColumn,
  createRequestIdColumn,
} from './column-helpers'

// Video-generation actions / formatTime 已随弹窗本体迁至 dialogs/task-details-dialog.tsx。

function parseTaskData(data: unknown): unknown[] {
  if (Array.isArray(data)) return data
  if (typeof data === 'string') {
    try {
      const parsed = JSON.parse(data)
      return Array.isArray(parsed) ? parsed : []
    } catch {
      return []
    }
  }
  return []
}

function AudioPreviewCell({ log }: { log: TaskLog }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const clips = useMemo(() => {
    const data = parseTaskData(log.data)
    return data.filter(
      (c) =>
        c && typeof c === 'object' && (c as Record<string, unknown>).audio_url
    )
  }, [log.data])

  if (clips.length === 0) return null

  return (
    <>
      <button
        type='button'
        className='group flex items-center gap-1 text-left text-xs'
        onClick={() => setOpen(true)}
      >
        <Music className='text-muted-foreground size-3' />
        <span className='text-foreground leading-snug group-hover:underline'>
          {t('Click to preview audio')}
        </span>
      </button>
      <AudioPreviewDialog
        open={open}
        onOpenChange={setOpen}
        clips={clips as AudioClip[]}
      />
    </>
  )
}

// 管理员手动补录：重新回源上游并结算单个任务（找回被超时清扫丢弃的结果）。
function TaskRefetchCell({ log }: { log: TaskLog }) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [loading, setLoading] = useState(false)

  if (!log.task_id) {
    return <span className='text-muted-foreground/60 text-xs'>-</span>
  }

  const handleRefetch = async () => {
    setLoading(true)
    try {
      const res = await refetchTaskLog(log.task_id)
      if (res?.success) {
        const summary = res.data?.result
        const toastKey =
          (summary && REFETCH_RESULT_TOAST[summary]) ||
          'Task re-queried and settled'
        toast.success(t(toastKey))
        await queryClient.invalidateQueries({ queryKey: ['logs'] })
      } else {
        toast.error(res?.message || t('Re-query failed'))
      }
    } catch {
      toast.error(t('Re-query failed'))
    } finally {
      setLoading(false)
    }
  }

  return (
    <button
      type='button'
      disabled={loading}
      onClick={handleRefetch}
      title={t('Re-query upstream and settle billing')}
      className='text-foreground flex items-center gap-1 text-xs hover:underline disabled:opacity-50'
    >
      <RefreshCw className={cn('size-3.5', loading && 'animate-spin')} />
      <span>{t('Retry')}</span>
    </button>
  )
}

// 仅运营工作台（admin 视角）可见：查看单个任务的完整请求/响应数据（含提示词、
// 分辨率、上游返回、视频地址与 token 消耗），对所有获准进入工作台的角色一致；
// 常规个人页（self/agent）对所有人都不渲染该按钮。
// 弹窗本体复用共享 TaskDetailsDialog（与使用日志关联任务的详情同一份代码）。
function TaskDetailsCell({ log }: { log: TaskLog }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)

  return (
    <>
      <button
        type='button'
        onClick={() => setOpen(true)}
        title={t('View the full request and response data for this task')}
        className='text-foreground flex items-center gap-1 text-xs hover:underline'
      >
        <Info className='size-3.5' />
        <span>{t('Protocol Details')}</span>
      </button>
      <TaskDetailsDialog task={log} open={open} onOpenChange={setOpen} />
    </>
  )
}

export function useTaskLogsColumns(scope: LogsScope): ColumnDef<TaskLog>[] {
  const isAdmin = scope === 'admin'
  const isAgent = scope === 'agent'
  const { t } = useTranslation()
  const columns: ColumnDef<TaskLog>[] = [
    {
      accessorKey: 'submit_time',
      header: t('Submit Time'),
      cell: ({ row }) => {
        const log = row.original
        const submitTime = row.getValue('submit_time') as number

        return (
          <div className='flex min-w-0 flex-col gap-0.5'>
            <span className='truncate font-mono text-xs tabular-nums'>
              {formatTimestampToDate(submitTime, 'seconds')}
            </span>
            {log.finish_time ? (
              <span className='text-muted-foreground/60 truncate font-mono text-[11px] tabular-nums'>
                {formatTimestampToDate(log.finish_time, 'seconds')}
              </span>
            ) : (
              <span className='text-muted-foreground/50 text-[11px]'>-</span>
            )}
          </div>
        )
      },
      size: 180,
    },
  ]

  if (isAdmin) {
    columns.push(createChannelColumn<TaskLog>({ headerLabel: t('Channel') }))
  }

  // Member/user column: admins get a clickable cell (opens the user info
  // dialog), agents get plain text only so they never hit the admin-only
  // /api/user/:id endpoint.
  if (isAdmin || isAgent) {
    columns.push({
      id: 'user',
      header: t('User'),
      accessorFn: (row) => row.username || row.user_id,
      cell: function UserCell({ row }) {
        const { sensitiveVisible, setSelectedUserId, setUserInfoDialogOpen } =
          useUsageLogsContext()
        const log = row.original
        const displayName = log.username || String(log.user_id || '?')

        if (isAgent) {
          return (
            <span className='text-muted-foreground max-w-[120px] truncate text-sm'>
              {displayName}
            </span>
          )
        }

        return (
          <button
            type='button'
            className='flex items-center gap-1.5 text-left'
            onClick={(e) => {
              e.stopPropagation()
              setSelectedUserId(log.user_id)
              setUserInfoDialogOpen(true)
            }}
          >
            <Avatar className='ring-border/60 size-6 ring-1 max-sm:hidden'>
              <AvatarFallback
                className={cn(
                  'text-[11px] font-semibold',
                  !sensitiveVisible && 'bg-muted text-muted-foreground'
                )}
                style={
                  sensitiveVisible ? getUserAvatarStyle(displayName) : undefined
                }
              >
                {sensitiveVisible ? getUserAvatarFallback(displayName) : '•'}
              </AvatarFallback>
            </Avatar>
            <span className='text-muted-foreground truncate text-sm hover:underline'>
              {sensitiveVisible ? displayName : '••••'}
            </span>
          </button>
        )
      },
    })
  }

  columns.push(
    {
      accessorKey: 'task_id',
      header: t('Task ID'),
      cell: ({ row }) => {
        const log = row.original
        const taskId = row.getValue('task_id') as string
        const platformLabel = log.platform ? `${t(log.platform)} · ` : ''
        if (!taskId) {
          return <span className='text-muted-foreground/60 text-xs'>-</span>
        }
        return (
          <div className='flex max-w-[170px] flex-col gap-0.5'>
            <StatusBadge
              label={taskId}
              copyText={taskId}
              variant='neutral'
              size='sm'
              className='border-border/60 bg-muted/30 !text-foreground max-w-full truncate rounded-md border px-1.5 py-0.5 font-mono'
            />
            <span className='text-muted-foreground/60 truncate text-[11px]'>
              {platformLabel}
              {t(taskActionMapper.getLabel(log.action))}
            </span>
          </div>
        )
      },
      meta: { mobileTitle: true },
    },
    // 请求 ID（仅管理员日志页）：任务行没有 request_id，取 task_id 作为
    // 该行请求的唯一定位字段；长 ID 中间省略，复制按钮复制完整 ID。
    ...(isAdmin
      ? [
          createRequestIdColumn<TaskLog>({
            accessorFn: (row) => row.task_id,
            headerLabel: t('Request ID'),
          }),
        ]
      : []),
    {
      id: 'model',
      header: t('Model'),
      cell: ({ row }) => {
        const props = row.original.properties
        const modelName = props?.origin_model_name || props?.upstream_model_name
        if (!modelName) {
          return <span className='text-muted-foreground/60 text-xs'>-</span>
        }
        return (
          <div className='flex w-fit flex-col gap-0.5'>
            <ModelBadge modelName={modelName} />
          </div>
        )
      },
      meta: { mobileTitle: true },
    },
    createDurationColumn<TaskLog>({
      submitTimeKey: 'submit_time',
      finishTimeKey: 'finish_time',
      unit: 'seconds',
      headerLabel: t('Duration'),
      warningThresholdSec: 300,
    }),
    {
      accessorKey: 'status',
      header: t('Status'),
      cell: ({ row }) => {
        const status = row.getValue('status') as string
        return (
          <StatusBadge
            label={t(taskStatusMapper.getLabel(status, status || 'Submitting'))}
            variant={taskStatusMapper.getVariant(status)}
            size='sm'
            copyable={false}
            className='-ml-1.5'
          />
        )
      },
    },
    createProgressColumn<TaskLog>({ headerLabel: t('Progress') }),
    // 费用/渠道应收/实收/毛利仅管理员日志页展示；快照缺失（未配置折扣/历史任务）显示 —。
    // 任务毛利按行展示，同一 task_id 的预扣+结算需折叠后才是整单毛利。
    ...(isAdmin
      ? ([
          {
            id: 'quota',
            header: t('Cost'),
            meta: { mobileHidden: true },
            cell: ({ row }) => {
              const quota = row.original.quota ?? 0
              if (quota === 0) {
                return (
                  <span className='text-muted-foreground/60 text-xs'>—</span>
                )
              }
              return (
                <span className='font-mono text-xs tabular-nums'>
                  {formatLogQuota(quota)}
                </span>
              )
            },
            size: 110,
          },
          {
            id: 'channel_receivable',
            header: t('Channel Receivable'),
            meta: { mobileHidden: true },
            cell: ({ row }) => {
              // 历史任务缺应收键时回退实收快照。
              const receivable =
                row.original.upstream_receivable_quota ??
                row.original.upstream_paid_quota
              if (receivable == null || !Number.isFinite(receivable)) {
                return (
                  <span className='text-muted-foreground/60 text-xs'>—</span>
                )
              }
              return (
                <span
                  className={cn(
                    'font-mono text-xs tabular-nums',
                    receivable < 0
                      ? 'text-red-600 dark:text-red-400'
                      : 'text-muted-foreground'
                  )}
                >
                  {formatLogQuota(receivable)}
                </span>
              )
            },
            size: 110,
          },
          {
            id: 'upstream_paid',
            header: t('Channel Received'),
            meta: { mobileHidden: true },
            cell: ({ row }) => {
              const paid = row.original.upstream_paid_quota
              if (paid == null || !Number.isFinite(paid)) {
                return (
                  <span className='text-muted-foreground/60 text-xs'>—</span>
                )
              }
              return (
                <span
                  className={cn(
                    'font-mono text-xs tabular-nums',
                    paid < 0
                      ? 'text-red-600 dark:text-red-400'
                      : 'text-muted-foreground'
                  )}
                >
                  {formatLogQuota(paid)}
                </span>
              )
            },
            size: 110,
          },
          {
            id: 'profit',
            header: t('Profit'),
            meta: { mobileHidden: true },
            cell: ({ row }) => {
              const profit = getTaskUpstreamProfit(row.original)
              if (profit == null) {
                return (
                  <span className='text-muted-foreground/60 text-xs'>—</span>
                )
              }
              return (
                <span
                  className={cn(
                    'font-mono text-xs font-medium tabular-nums',
                    profit < 0
                      ? 'text-red-600 dark:text-red-400'
                      : 'text-emerald-600 dark:text-emerald-400'
                  )}
                >
                  {formatLogQuota(profit)}
                </span>
              )
            },
            size: 110,
          },
        ] as ColumnDef<TaskLog>[])
      : []),
    {
      accessorKey: 'fail_reason',
      header: t('Details'),
      cell: function DetailsCell({ row }) {
        const log = row.original
        const failReason = row.getValue('fail_reason') as string
        const status = log.status
        const [dialogOpen, setDialogOpen] = useState(false)

        const isSunoSuccess =
          log.platform === 'suno' && status === TASK_STATUS.SUCCESS
        if (isSunoSuccess) {
          const data = parseTaskData(log.data)
          if (
            data.some(
              (c) =>
                c &&
                typeof c === 'object' &&
                (c as Record<string, unknown>).audio_url
            )
          ) {
            return <AudioPreviewCell log={log} />
          }
        }

        const isVideoTask =
          log.action === TASK_ACTIONS.GENERATE ||
          log.action === TASK_ACTIONS.TEXT_GENERATE ||
          log.action === TASK_ACTIONS.FIRST_TAIL_GENERATE ||
          log.action === TASK_ACTIONS.REFERENCE_GENERATE ||
          log.action === TASK_ACTIONS.REMIX_GENERATE
        const isSuccess = status === TASK_STATUS.SUCCESS
        const isUrl = failReason?.startsWith('http')

        if (isSuccess && isVideoTask && isUrl) {
          const videoUrl = `/v1/videos/${log.task_id}/content`
          return (
            <a
              href={videoUrl}
              target='_blank'
              rel='noopener noreferrer'
              className='text-foreground text-xs hover:underline'
            >
              {t('Click to preview video')}
            </a>
          )
        }

        if (!failReason) {
          return <span className='text-muted-foreground/60 text-xs'>-</span>
        }

        return (
          <>
            <button
              type='button'
              className='group flex max-w-[200px] items-center gap-1 text-left text-xs'
              onClick={() => setDialogOpen(true)}
              title={t('Click to view full error message')}
            >
              <span className='truncate leading-snug text-red-600 group-hover:underline dark:text-red-400'>
                {failReason}
              </span>
            </button>
            <FailReasonDialog
              failReason={failReason}
              open={dialogOpen}
              onOpenChange={setDialogOpen}
            />
          </>
        )
      },
      size: 200,
      maxSize: 220,
    }
  )

  // Actions column: workbench-only (admin scope); every authorized viewer gets
  // the same Re-query + Protocol Details affordances as the super admin.
  if (isAdmin) {
    columns.push({
      id: 'actions',
      header: t('Actions'),
      cell: ({ row }) => {
        const log = row.original
        return (
          <div className='flex items-center gap-3'>
            <TaskRefetchCell log={log} />
            <TaskDetailsCell log={log} />
          </div>
        )
      },
      size: 190,
    })
  }

  return columns
}
