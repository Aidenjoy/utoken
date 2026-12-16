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
import type { Dayjs } from 'dayjs'
import { TriangleAlert } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { SectionPageLayout } from '@/components/layout'
import { PanelWrapper } from '@/features/dashboard/components/ui/panel-wrapper'
import dayjs from '@/lib/dayjs'

import {
  getChannelDashboardChannels,
  getChannelDashboardFirstData,
  getChannelDashboardOverview,
} from './api'
import { ChannelDrilldown } from './components/channel-drilldown'
import { ChannelFilterBar } from './components/channel-filter-bar'
import { ChannelLogExportActions } from './components/channel-log-export-actions'
import { ChannelStatCards } from './components/channel-stat-cards'
import { ChannelTable } from './components/channel-table'
import { ChannelTrendChart } from './components/channel-trend-chart'
import {
  monthRange,
  presetRange,
  toUnixSeconds,
  type ChannelRangePreset,
} from './lib/range'
import type { ChannelDashboardChannelRow, ChannelRange } from './types'

interface SelectedChannel {
  id: number
  name: string
}

export function ChannelDashboard() {
  const { t } = useTranslation()
  const [preset, setPreset] = useState<ChannelRangePreset | 'custom'>('7d')
  const [range, setRange] = useState<ChannelRange>(() => presetRange('7d'))
  const [month, setMonth] = useState<Dayjs>(() => dayjs())
  const [channelSel, setChannelSel] = useState<string[]>([])
  const [selected, setSelected] = useState<SelectedChannel | null>(null)

  // 渠道 ID 排序后下发：勾选顺序不影响请求参数与查询缓存键。
  const channelIds = useMemo(
    () => channelSel.map(Number).sort((a, b) => a - b),
    [channelSel]
  )

  const overview = useQuery({
    queryKey: [
      'channel-dashboard-overview',
      range.start,
      range.end,
      channelIds,
    ],
    queryFn: async () => {
      const result = await getChannelDashboardOverview(range, channelIds)
      if (!result.success) {
        toast.error(result.message || t('Failed to load records'))
        return undefined
      }
      return result.data
    },
    placeholderData: (previous) => previous,
  })

  const channels = useQuery({
    queryKey: [
      'channel-dashboard-channels',
      range.start,
      range.end,
      channelIds,
    ],
    queryFn: async () => {
      const result = await getChannelDashboardChannels(range, channelIds)
      if (!result.success) {
        toast.error(result.message || t('Failed to load records'))
        return undefined
      }
      return result.data
    },
    placeholderData: (previous) => previous,
  })

  // 渠道开始日期：选中渠道（未选为全部）的最早数据时刻，与时间筛选无关；
  // 后端 5 分钟 TTL 缓存，前端 staleTime 同口径，切换渠道不重复打库。
  const firstData = useQuery({
    queryKey: ['channel-dashboard-first-data', channelIds],
    queryFn: async () => {
      const result = await getChannelDashboardFirstData(channelIds)
      if (!result.success) {
        toast.error(result.message || t('Failed to load records'))
        return undefined
      }
      return result.data
    },
    placeholderData: (previous) => previous,
    staleTime: 5 * 60 * 1000,
  })

  const exportDisabled =
    overview.data?.data_export_enabled === false ||
    channels.data?.data_export_enabled === false

  const applyPreset = (next: ChannelRangePreset) => {
    setPreset(next)
    setRange(next === 'month' ? monthRange(month) : presetRange(next))
  }

  const applyMonth = (next: Dayjs) => {
    setMonth(next)
    setPreset('month')
    setRange(monthRange(next))
  }

  const applyCustomRange = (draft: { start?: Date; end?: Date }) => {
    setPreset('custom')
    setRange({
      start: toUnixSeconds(draft.start),
      // 自定义选择器终点为闭边界（分钟精度），+1 秒转开边界，保留「含该分钟」语义。
      end: draft.end ? toUnixSeconds(draft.end) + 1 : 0,
    })
  }

  const applyChannelSel = (values: string[]) => {
    setChannelSel(values)
    // 下钻中的渠道被筛掉时关闭下钻，保持筛选口径一致。
    if (
      values.length > 0 &&
      selected != null &&
      !values.includes(String(selected.id))
    ) {
      setSelected(null)
    }
  }

  const selectChannel = (row: ChannelDashboardChannelRow) => {
    setSelected((previous) => {
      if (previous?.id === row.channel_id) return null
      return { id: row.channel_id, name: row.channel_name }
    })
  }

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>
        {t('Channel Dashboard')}
      </SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='space-y-3'>
          <ChannelFilterBar
            preset={preset}
            range={range}
            month={month}
            channelSel={channelSel}
            firstDataAt={firstData.data?.first_data_at}
            onPresetChange={applyPreset}
            onMonthChange={applyMonth}
            onCustomRangeChange={applyCustomRange}
            onChannelSelChange={applyChannelSel}
          />

          {exportDisabled && (
            <div className='bg-warning/10 text-warning flex items-start gap-2 rounded-xl border px-3 py-2 text-xs'>
              <TriangleAlert className='size-4 shrink-0' aria-hidden='true' />
              <span>
                {t(
                  'Data export is disabled, so dashboard aggregates are frozen and may lag behind live traffic.'
                )}
              </span>
            </div>
          )}

          <ChannelStatCards
            current={overview.data?.current}
            previous={overview.data?.previous}
            loading={overview.isLoading}
          />

          <ChannelTrendChart
            points={overview.data?.trend ?? []}
            granularity={overview.data?.granularity ?? 'day'}
            truncated={overview.data?.trend_truncated}
            loading={overview.isLoading}
          />

          <PanelWrapper
            title={t('Channels')}
            headerActions={
              <ChannelLogExportActions channelIds={channelIds} range={range} />
            }
          >
            <ChannelTable
              rows={channels.data?.rows ?? []}
              total={channels.data?.total ?? 0}
              loading={channels.isLoading}
              fetching={channels.isFetching}
              selectedChannelId={selected?.id ?? null}
              onSelect={selectChannel}
            />
          </PanelWrapper>

          {selected != null && (
            <ChannelDrilldown
              channelId={selected.id}
              fallbackName={selected.name}
              range={range}
              onClose={() => setSelected(null)}
            />
          )}
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
