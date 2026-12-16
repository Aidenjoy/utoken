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
import { useQuery } from '@tanstack/react-query'
import { X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { PanelWrapper } from '@/features/dashboard/components/ui/panel-wrapper'

import { getChannelDashboardChannelDetail } from '../api'
import type { ChannelRange } from '../types'
import {
  DailyBreakdownTable,
  ModelBreakdownTable,
  UserBreakdownTable,
} from './channel-drilldown-tables'
import { ChannelLogExportActions } from './channel-log-export-actions'

interface ChannelDrilldownProps {
  channelId: number | null
  /** 表格行里的渠道名，作为详情返回前的占位（渠道可能已被删除）。 */
  fallbackName: string
  range: ChannelRange
  onClose: () => void
}

export function ChannelDrilldown(props: ChannelDrilldownProps) {
  const { t } = useTranslation()

  const detail = useQuery({
    queryKey: [
      'channel-dashboard-detail',
      props.channelId ?? 0,
      props.range.start,
      props.range.end,
    ],
    queryFn: async () => {
      if (props.channelId == null) return undefined
      const result = await getChannelDashboardChannelDetail(
        props.channelId,
        props.range
      )
      if (!result.success) {
        toast.error(result.message || t('Failed to load records'))
        return undefined
      }
      return result.data
    },
    enabled: props.channelId != null,
    placeholderData: (previous) => previous,
  })

  if (props.channelId == null) return null

  const name =
    detail.data?.channel_name || props.fallbackName || `#${props.channelId}`

  return (
    <PanelWrapper
      title={`${t('Channel Details')} · ${name}`}
      loading={detail.isLoading}
      headerActions={
        <div className='flex items-center gap-2'>
          <ChannelLogExportActions
            channelIds={[props.channelId]}
            range={props.range}
          />
          <Button variant='ghost' size='xs' onClick={props.onClose}>
            <X aria-hidden='true' />
            {t('Close')}
          </Button>
        </div>
      }
    >
      <div className='grid grid-cols-1 gap-4'>
        <ModelBreakdownTable
          rows={detail.data?.models ?? []}
          total={detail.data?.model_total ?? 0}
          loading={detail.isLoading}
          fetching={detail.isFetching}
        />
        <UserBreakdownTable
          rows={detail.data?.users ?? []}
          total={detail.data?.user_total ?? 0}
          loading={detail.isLoading}
          fetching={detail.isFetching}
        />
        <DailyBreakdownTable
          rows={detail.data?.daily ?? []}
          total={detail.data?.daily_total ?? 0}
          truncated={detail.data?.daily_truncated ?? false}
          loading={detail.isLoading}
          fetching={detail.isFetching}
        />
      </div>
    </PanelWrapper>
  )
}
