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
import { Download, ListTodo } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { createLogExport } from '@/features/log-export/api'
import { LogExportDrawer } from '@/features/log-export/components/log-export-drawer'
import type { LogExportCreateInput } from '@/features/log-export/types'
import { LOG_TYPE_ENUM } from '@/features/usage-logs/constants'

import type { ChannelRange } from '../types'

// 渠道看板「导出 / 导出任务」入口：复用使用日志异步导出（表格完全一致），
// 但口径限定为计费行——状态成功 + 类型仅 consume/refund（退款冲销为负，
// 与看板 quota_data 聚合同源），失败请求与 API 审计行不计费也不导出。
// 时间为看板同款半开区间 [start, end)，日志筛选终点为闭边界故 -1 秒。
export function ChannelLogExportActions(props: {
  channelIds: number[]
  range: ChannelRange
}) {
  const { t } = useTranslation()
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [creating, setCreating] = useState(false)

  const exportNow = async () => {
    if (creating) return
    setCreating(true)
    try {
      const now = new Date()
      const pad = (n: number) => String(n).padStart(2, '0')
      const stamp = `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}-${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`
      const input: LogExportCreateInput = {
        kind: 'usage',
        filename: `channel-usage-logs-${stamp}.csv`,
        start_timestamp: props.range.start > 0 ? props.range.start : undefined,
        end_timestamp: props.range.end > 0 ? props.range.end - 1 : undefined,
        status: 'success',
        log_types: [LOG_TYPE_ENUM.CONSUME, LOG_TYPE_ENUM.REFUND],
        channel_ids: props.channelIds.length > 0 ? props.channelIds : undefined,
      }
      const result = await createLogExport(input)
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
        size='xs'
        disabled={creating}
        onClick={() => void exportNow()}
      >
        <Download className='size-4' />
        {creating ? t('Exporting...') : t('Export')}
      </Button>
      <Button variant='outline' size='xs' onClick={() => setDrawerOpen(true)}>
        <ListTodo className='size-4' />
        {t('Export Tasks')}
      </Button>
      <LogExportDrawer open={drawerOpen} onOpenChange={setDrawerOpen} />
    </>
  )
}
