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

export type ChannelRangePreset = 'today' | '7d' | 'month'

/** 快捷区间（本地日界，与用量日志筛选一致）：今日 / 近 7 天 / 整月。
 * end 为开边界（次日 0 点），后端按半开区间 [start, end) 查询。 */
export function presetRange(
  preset: ChannelRangePreset,
  now: Dayjs = dayjs()
): ChannelRange {
  if (preset === 'month') {
    return monthRange(now)
  }
  const end = now.add(1, 'day').startOf('day').unix()
  if (preset === 'today') {
    return { start: now.startOf('day').unix(), end }
  }
  return { start: now.subtract(6, 'day').startOf('day').unix(), end }
}

/** 整月：[当月 1 号 00:00, 次月 1 号 00:00)，本地时区，半开区间。 */
export function monthRange(month: Dayjs): ChannelRange {
  const start = month.startOf('month')
  return {
    start: start.unix(),
    end: start.add(1, 'month').startOf('month').unix(),
  }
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
