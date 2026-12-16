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
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { MultiSelect } from '@/components/multi-select'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { getChannels } from '@/features/channels/api'
import { CompactDateTimeRangePicker } from '@/features/usage-logs/components/compact-date-time-range-picker'
import dayjs from '@/lib/dayjs'

import type { ChannelRangePreset } from '../lib/range'
import type { ChannelRange } from '../types'

interface ChannelFilterBarProps {
  preset: ChannelRangePreset | 'custom'
  range: ChannelRange
  month: Dayjs
  channelSel: string[]
  /** 选中渠道的最早数据时刻（秒）；0=无数据，undefined=加载中。 */
  firstDataAt?: number
  onPresetChange: (preset: ChannelRangePreset) => void
  onMonthChange: (month: Dayjs) => void
  onCustomRangeChange: (range: { start?: Date; end?: Date }) => void
  onChannelSelChange: (values: string[]) => void
}

const PRESETS: { key: ChannelRangePreset; labelKey: string }[] = [
  { key: 'today', labelKey: 'Today' },
  { key: '7d', labelKey: 'Last 7 Days' },
  { key: 'month', labelKey: 'Full Month' },
]

/** 月份下拉覆盖最近 36 个自然月；更早的月份可用自定义区间兜底。 */
const MONTH_OPTION_COUNT = 36

export function ChannelFilterBar(props: ChannelFilterBarProps) {
  const { t } = useTranslation()
  const start =
    props.range.start > 0 ? new Date(props.range.start * 1000) : undefined
  // range.end 是开边界；展示时还原为闭边界（-1 秒），与自定义选择器语义一致。
  const end =
    props.range.end > 0 ? new Date((props.range.end - 1) * 1000) : undefined

  // 渠道选项与账单中心同构：名称 (#ID) 展示，MultiSelect 本地搜索同时匹配名称与 ID。
  const { data: channelOptions = [] } = useQuery({
    queryKey: ['channel-dashboard-channel-options'],
    queryFn: async () => {
      const result = await getChannels({ p: 1, page_size: 1000 })
      return (result.data?.items ?? []).map((channel) => ({
        label: `${channel.name} (#${channel.id})`,
        value: String(channel.id),
      }))
    },
    staleTime: 5 * 60 * 1000,
  })

  const monthOptions = useMemo(() => {
    const value = props.month.format('YYYY-MM')
    const options: string[] = []
    const now = dayjs()
    for (let i = 0; i < MONTH_OPTION_COUNT; i++) {
      options.push(now.subtract(i, 'month').format('YYYY-MM'))
    }
    if (!options.includes(value)) {
      options.push(value)
    }
    return options
  }, [props.month])

  return (
    <div className='border-border/60 bg-card rounded-xl border p-3 shadow-xs'>
      <div className='flex flex-wrap items-center gap-2'>
        <MultiSelect
          className='min-w-[220px] flex-1'
          options={channelOptions}
          selected={props.channelSel}
          onChange={props.onChannelSelChange}
          placeholder={t('All Channels')}
          maxVisibleChips={2}
        />
        {props.firstDataAt != null && (
          <span className='text-muted-foreground text-xs whitespace-nowrap'>
            {t('Channel start date: {{date}}', {
              date:
                props.firstDataAt > 0
                  ? dayjs.unix(props.firstDataAt).format('YYYY-MM-DD HH:mm:ss')
                  : t('No data'),
            })}
          </span>
        )}
        <div className='flex items-center gap-1'>
          {PRESETS.map((preset) => (
            <Button
              key={preset.key}
              variant={props.preset === preset.key ? 'secondary' : 'ghost'}
              size='sm'
              aria-pressed={props.preset === preset.key}
              onClick={() => props.onPresetChange(preset.key)}
            >
              {t(preset.labelKey)}
            </Button>
          ))}
        </div>
        {props.preset === 'month' && (
          <Select
            value={props.month.format('YYYY-MM')}
            onValueChange={(value) => {
              if (value) props.onMonthChange(dayjs(value))
            }}
          >
            <SelectTrigger className='w-[120px]' aria-label={t('Select Month')}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent alignItemWithTrigger={false}>
              {monthOptions.map((value) => (
                <SelectItem key={value} value={value}>
                  {value}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
        <CompactDateTimeRangePicker
          start={start}
          end={end}
          onChange={props.onCustomRangeChange}
        />
        {props.preset === 'custom' && (
          <span className='text-muted-foreground text-xs'>
            {t('Custom Range')}
          </span>
        )}
      </div>
      <p className='text-muted-foreground mt-2 text-xs'>
        {t(
          'Revenue is total consume-log quota billed to users (coupons, subscriptions and enterprise pool included); channel received is the recorded snapshot (receivable minus credit deduction), zero for trial channels.'
        )}
      </p>
    </div>
  )
}
