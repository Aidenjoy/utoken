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
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { CompactDateTimeRangePicker } from '@/features/usage-logs/components/compact-date-time-range-picker'

import type { ChannelRangePreset } from '../lib/range'
import type { ChannelRange } from '../types'

interface ChannelFilterBarProps {
  preset: ChannelRangePreset | 'custom'
  range: ChannelRange
  onPresetChange: (preset: ChannelRangePreset) => void
  onCustomRangeChange: (range: { start?: Date; end?: Date }) => void
}

const PRESETS: { key: ChannelRangePreset; labelKey: string }[] = [
  { key: 'today', labelKey: 'Today' },
  { key: '7d', labelKey: 'Last 7 Days' },
  { key: '30d', labelKey: 'Last 30 Days' },
]

export function ChannelFilterBar(props: ChannelFilterBarProps) {
  const { t } = useTranslation()
  const start =
    props.range.start > 0 ? new Date(props.range.start * 1000) : undefined
  const end = props.range.end > 0 ? new Date(props.range.end * 1000) : undefined

  return (
    <div className='border-border/60 bg-card rounded-xl border p-3 shadow-xs'>
      <div className='flex flex-wrap items-center gap-2'>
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
          'Revenue is total consume-log quota billed to users (coupons, subscriptions and enterprise pool included); upstream cost is the recorded paid snapshot, zero for trial channels.'
        )}
      </p>
    </div>
  )
}
