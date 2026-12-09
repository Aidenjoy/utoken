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
import { RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'

import {
  cancelLogExport,
  deleteLogExport,
  listLogExports,
  retryLogExport,
} from '../api'
import { LogExportTaskCard } from './log-export-task-card'

const ACTIVE_POLL_INTERVAL_MS = 2000

// 「导出任务」抽屉：排队/生成中/完成/失败清单（活动时 2s 轮询），
// 下载（24h 有效）/失败重试/活动取消/终态删除。
export function LogExportDrawer(props: {
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [busy, setBusy] = useState(false)

  const {
    data: tasks,
    isFetching,
    refetch,
  } = useQuery({
    queryKey: ['log-export-tasks'],
    queryFn: async () => {
      const result = await listLogExports(50)
      if (!result.success) {
        throw new Error(result.message || t('Failed to load export tasks'))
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

  const invalidate = () =>
    void queryClient.invalidateQueries({ queryKey: ['log-export-tasks'] })

  const run = async (
    action: () => Promise<{ success: boolean; message?: string }>,
    fallbackError: string
  ) => {
    if (busy) return
    setBusy(true)
    try {
      const result = await action()
      if (!result.success) {
        toast.error(result.message || fallbackError)
        return
      }
      invalidate()
    } catch (e: unknown) {
      toast.error(e instanceof Error ? e.message : fallbackError)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Sheet open={props.open} onOpenChange={props.onOpenChange}>
      <SheetContent side='right' className='w-full sm:max-w-md'>
        <SheetHeader>
          <SheetTitle>{t('Export Tasks')}</SheetTitle>
          <SheetDescription>
            {t(
              'CSV exports follow the filters at creation time. Download links are valid for 24 hours.'
            )}
          </SheetDescription>
        </SheetHeader>
        <div className='flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto px-4 pb-4'>
          <div className='flex items-center justify-between'>
            <span className='text-muted-foreground text-xs'>
              {t('Total')}: {(tasks ?? []).length}
            </span>
            <Button
              variant='ghost'
              size='sm'
              className='h-7 px-2 text-xs'
              onClick={() => void refetch()}
            >
              <RefreshCw
                className={`size-3.5 ${isFetching ? 'animate-spin' : ''}`}
              />
              {t('Refresh')}
            </Button>
          </div>
          {(tasks ?? []).length === 0 ? (
            <p className='text-muted-foreground text-xs'>
              {t('No export tasks yet')}
            </p>
          ) : (
            <ul className='space-y-2'>
              {(tasks ?? []).map((task) => (
                <LogExportTaskCard
                  key={task.task_id}
                  task={task}
                  busy={busy}
                  onRetry={(taskId) =>
                    void run(
                      () => retryLogExport(taskId),
                      t('Failed to retry export')
                    )
                  }
                  onCancel={(taskId) =>
                    void run(
                      () => cancelLogExport(taskId),
                      t('Failed to cancel export')
                    )
                  }
                  onDelete={(taskId) =>
                    void run(
                      () => deleteLogExport(taskId),
                      t('Failed to delete export')
                    )
                  }
                />
              ))}
            </ul>
          )}
        </div>
      </SheetContent>
    </Sheet>
  )
}
