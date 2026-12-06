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

/** 毛利率 = 利润 / 收入 × 100。收入非正时无意义，返回 null 由 UI 显示占位符。 */
export function workbenchGrossMargin(
  profit: number,
  revenue: number
): number | null {
  if (!Number.isFinite(profit) || !Number.isFinite(revenue) || revenue <= 0) {
    return null
  }
  return (profit / revenue) * 100
}

/** ARPU = 个人现金消耗 / 活跃用户数（额度单位，由 UI 格式化）。 */
export function workbenchArpu(
  cashConsume: number,
  activeUsers: number
): number | null {
  if (!Number.isFinite(cashConsume) || activeUsers <= 0) return null
  return cashConsume / activeUsers
}

/** 使用率 = 已用 / 发放总量 × 100，用于优惠券等活动效果。 */
export function workbenchUsageRate(used: number, total: number): number | null {
  if (!Number.isFinite(used) || !Number.isFinite(total) || total <= 0) {
    return null
  }
  return (Math.max(0, used) / total) * 100
}

export function formatWorkbenchPercent(value: number | null): string {
  if (value === null) return '-'
  return `${value.toFixed(1)}%`
}
