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

/** 利润率 = 利润 / 用户实收 × 100。实收非正时无意义，返回 null 由 UI 显示占位符。 */
export function channelProfitMargin(
  profit: number,
  revenue: number
): number | null {
  if (!Number.isFinite(profit) || !Number.isFinite(revenue) || revenue <= 0) {
    return null
  }
  return (profit / revenue) * 100
}

/** 环比变化率 = (本期 − 上期) / |上期| × 100。上期为 0 或非有限值时返回 null。 */
export function channelPeriodDelta(
  current: number,
  previous: number
): number | null {
  if (
    !Number.isFinite(current) ||
    !Number.isFinite(previous) ||
    previous === 0
  ) {
    return null
  }
  return ((current - previous) / Math.abs(previous)) * 100
}

/** 利润率环比（百分点差）：任一期利润率无意义时返回 null。 */
export function channelMarginDeltaPoints(
  currentProfit: number,
  currentRevenue: number,
  previousProfit: number,
  previousRevenue: number
): number | null {
  const current = channelProfitMargin(currentProfit, currentRevenue)
  const previous = channelProfitMargin(previousProfit, previousRevenue)
  if (current === null || previous === null) return null
  return current - previous
}

export function formatChannelPercent(value: number | null): string {
  if (value === null) return '-'
  return `${value.toFixed(1)}%`
}

/** 环比展示：+12.3% / -4.5%；无法计算时显示占位符。 */
export function formatChannelDelta(delta: number | null): string {
  if (delta === null) return '—'
  const sign = delta > 0 ? '+' : ''
  return `${sign}${delta.toFixed(1)}%`
}

/** 利润率环比展示（百分点数值部分），单位由 UI 追加 i18n 文案。 */
export function formatChannelMarginDelta(points: number | null): string {
  if (points === null) return '—'
  const sign = points > 0 ? '+' : ''
  return `${sign}${points.toFixed(1)}`
}
