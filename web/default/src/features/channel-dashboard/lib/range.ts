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
import type { Dayjs } from 'dayjs'

import dayjs from '@/lib/dayjs'

import type { ChannelRange, ChannelTrendGranularity } from '../types'

export type ChannelRangePreset = 'today' | '7d' | '30d'

/** 快捷区间（本地日界，与用量日志筛选一致）：今日 / 近 7 天 / 近 30 天。 */
export function presetRange(
  preset: ChannelRangePreset,
  now: Dayjs = dayjs()
): ChannelRange {
  const end = now.endOf('day').unix()
  if (preset === 'today') {
    return { start: now.startOf('day').unix(), end }
  }
  if (preset === '7d') {
    return { start: now.subtract(6, 'day').startOf('day').unix(), end }
  }
  return { start: now.subtract(29, 'day').startOf('day').unix(), end }
}

/** Date → 秒级时间戳；缺省为 0（无界）。 */
export function toUnixSeconds(date?: Date): number {
  return date ? Math.floor(date.getTime() / 1000) : 0
}

/** 趋势粒度展示标签的 i18n 键（复用现有 Daily/Weekly/Monthly 词条）。 */
export function granularityLabelKey(
  granularity: ChannelTrendGranularity
): string {
  if (granularity === 'week') return 'Weekly'
  if (granularity === 'month') return 'Monthly'
  return 'Daily'
}
