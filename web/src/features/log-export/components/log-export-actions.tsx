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
import { useSearch } from '@tanstack/react-router'
import { Download, ListTodo } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import type { UsageLogsSearch } from '@/features/usage-logs/lib/search-schema'
import {
  buildApiParams,
  buildBaseParams,
} from '@/features/usage-logs/lib/utils'

import { createLogExport } from '../api'
import type { LogExportCreateInput, LogExportKind } from '../types'
import { LogExportDrawer } from './log-export-drawer'

// 管理端日志页「导出 / 导出任务」入口：按当前 URL 筛选（含列筛选，已同步进
// search keys）创建异步 CSV 导出，复用日志列表同款参数构造口径。
function exportFilename(kind: LogExportKind): string {
  const now = new Date()
  const pad = (n: number) => String(n).padStart(2, '0')
  const stamp = `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}-${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`
  return `${kind === 'task' ? 'task-logs' : 'usage-logs'}-${stamp}.csv`
}

export function LogExportActions(props: { logCategory: 'common' | 'task' }) {
  const { t } = useTranslation()
  const searchParams = useSearch({ strict: false }) as UsageLogsSearch
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [creating, setCreating] = useState(false)

  const buildInput = (): LogExportCreateInput => {
    const kind: LogExportKind = props.logCategory === 'task' ? 'task' : 'usage'
    const filename = exportFilename(kind)
    if (kind === 'usage') {
      const params = buildApiParams({
        page: 1,
        pageSize: 1,
        searchParams,
        columnFilters: [],
        scope: 'admin',
      })
      return {
        kind,
        filename,
        start_timestamp: params.start_timestamp,
        end_timestamp: params.end_timestamp,
        username: params.username,
        task_id: params.task_id,
        status: params.status,
        log_type: params.type ?? 0,
        model_name: params.model_name,
        token_name: params.token_name,
        channel: params.channel,
        group: params.group,
        request_id: params.request_id,
        upstream_request_id: params.upstream_request_id,
      }
    }
    const base = buildBaseParams({
      page: 1,
      pageSize: 1,
      searchParams,
      scope: 'admin',
      useMilliseconds: false,
    })
    return {
      kind,
      filename,
      start_timestamp: base.start_timestamp,
      end_timestamp: base.end_timestamp,
      channel_id: base.channel_id,
      task_id: searchParams.filter,
      status: searchParams.status,
      username: searchParams.username,
    }
  }

  const exportNow = async () => {
    if (creating) return
    setCreating(true)
    try {
      const result = await createLogExport(buildInput())
      if (!result.success) {
        toast.error(result.message || t('Failed to create export task'))
        return
      }
      toast.success(t('Export task created'))
      setDrawerOpen(true)
    } catch (e: unknown) {
      toast.error(
        e instanceof Error ? e.message : t('Failed to create export task')
      )
    } finally {
      setCreating(false)
    }
  }

  return (
    <>
      <Button
        variant='outline'
        size='sm'
        disabled={creating}
        onClick={() => void exportNow()}
      >
        <Download className='size-4' />
        {creating ? t('Exporting...') : t('Export')}
      </Button>
      <Button variant='outline' size='sm' onClick={() => setDrawerOpen(true)}>
        <ListTodo className='size-4' />
        {t('Export Tasks')}
      </Button>
      <LogExportDrawer open={drawerOpen} onOpenChange={setDrawerOpen} />
    </>
  )
}
