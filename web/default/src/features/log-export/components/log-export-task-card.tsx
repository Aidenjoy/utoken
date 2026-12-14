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
import { Download, RotateCcw, Trash2, X } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { formatTimestamp } from '@/lib/format'

import { downloadLogExport } from '../api'
import type { LogExportTask } from '../types'

// 单个导出任务卡片：排队/生成中/完成/失败、行数、文件大小、24h 下载入口、
// 失败重试、活动取消、终态删除。取消在后端表现为失败终态（error 说明原因）。

function formatFileSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B'
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`
}

export function LogExportTaskCard(props: {
  task: LogExportTask
  busy: boolean
  onRetry: (taskId: string) => void
  onCancel: (taskId: string) => void
  onDelete: (taskId: string) => void
}) {
  const { t } = useTranslation()
  const task = props.task
  const [downloading, setDownloading] = useState(false)
  const active = task.status === 'pending' || task.status === 'running'
  const result = task.result
  const expired = result != null && result.expires_at * 1000 <= Date.now()
  const filename = result?.filename || task.payload?.filename || task.task_id

  // 直链 window.open 带不上 New-Api-User 头会被后端 401，改走鉴权 axios 拉 blob。
  const handleDownload = async () => {
    setDownloading(true)
    try {
      await downloadLogExport(
        task.task_id,
        result?.filename || `${task.task_id}.csv`
      )
    } catch (e) {
      toast.error(
        e instanceof Error && e.message ? e.message : t('Download failed')
      )
    } finally {
      setDownloading(false)
    }
  }

  return (
    <li className='rounded-lg border p-3 text-sm'>
      <div className='flex flex-wrap items-center gap-2'>
        {task.status === 'pending' && (
          <StatusBadge
            label={t('Queued')}
            variant='info'
            size='sm'
            copyable={false}
          />
        )}
        {task.status === 'running' && (
          <StatusBadge
            label={t('Generating')}
            variant='info'
            size='sm'
            copyable={false}
          />
        )}
        {task.status === 'succeeded' && (
          <StatusBadge
            label={t('Completed')}
            variant='success'
            size='sm'
            copyable={false}
          />
        )}
        {task.status === 'failed' && (
          <StatusBadge
            label={t('Failed')}
            variant='danger'
            size='sm'
            copyable={false}
          />
        )}
        <span className='text-muted-foreground text-xs'>
          {task.payload?.kind === 'task' ? t('Task Logs') : t('Usage Logs')}
        </span>
        <span className='text-muted-foreground text-xs'>
          {formatTimestamp(task.created_at)}
        </span>
        {task.payload?.requested_by_name && (
          <span className='text-muted-foreground text-xs'>
            {task.payload.requested_by_name}
          </span>
        )}
      </div>
      <p className='mt-1 truncate font-mono text-xs' title={filename}>
        {filename}
      </p>
      <div className='text-muted-foreground mt-1 flex flex-wrap gap-x-4 gap-y-1 text-xs'>
        {task.status === 'running' && (
          <span>
            {t('Processed')}: {task.state?.processed ?? 0}
          </span>
        )}
        {result && (
          <>
            <span>
              {t('Rows')}: {result.rows}
            </span>
            <span>
              {t('File Size')}: {formatFileSize(result.size)}
            </span>
            <span>
              {t('Link Expires At')}: {formatTimestamp(result.expires_at)}
            </span>
          </>
        )}
      </div>
      {task.error && (
        <p className='text-destructive mt-1 text-xs'>{task.error}</p>
      )}
      <div className='mt-2 flex flex-wrap items-center gap-1'>
        {task.status === 'succeeded' && (
          <Button
            variant='outline'
            size='sm'
            className='h-7 px-2 text-xs'
            disabled={expired || downloading}
            onClick={handleDownload}
          >
            <Download className='size-3.5' />
            {expired ? t('Link Expired') : t('Download')}
          </Button>
        )}
        {task.status === 'failed' && (
          <Button
            variant='outline'
            size='sm'
            className='h-7 px-2 text-xs'
            disabled={props.busy}
            onClick={() => props.onRetry(task.task_id)}
          >
            <RotateCcw className='size-3.5' />
            {t('Retry')}
          </Button>
        )}
        {active && (
          <Button
            variant='ghost'
            size='sm'
            className='h-7 px-2 text-xs'
            disabled={props.busy}
            onClick={() => props.onCancel(task.task_id)}
          >
            <X className='size-3.5' />
            {t('Cancel')}
          </Button>
        )}
        {!active && (
          <Button
            variant='ghost'
            size='sm'
            className='text-destructive h-7 px-2 text-xs'
            disabled={props.busy}
            onClick={() => props.onDelete(task.task_id)}
          >
            <Trash2 className='size-3.5' />
            {t('Delete')}
          </Button>
        )}
      </div>
    </li>
  )
}
