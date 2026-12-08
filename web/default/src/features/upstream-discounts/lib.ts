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

/** 进货折扣 map → 按模型名排序的 [model, ratio] 列表（悬停浮层展示用）。 */
export function sortUpstreamDiscountEntries(
  discounts: Record<string, number>
): Array<[string, number]> {
  return Object.entries(discounts).sort(([a], [b]) => a.localeCompare(b))
}

/**
 * 进货折扣百分比展示：与售价侧 formatModelDiscount 不同，显式 0（测试渠道）
 * 必须显示 0% 而不是回落 100%，1 显示 100%。非法值（脏数据）按原价 100% 兜底。
 */
export function formatUpstreamDiscountPercent(
  ratio: number,
  locale?: string
): string {
  const value = !Number.isFinite(ratio) || ratio < 0 || ratio > 1 ? 1 : ratio
  return new Intl.NumberFormat(locale, {
    style: 'percent',
    maximumFractionDigits: 2,
  }).format(value)
}

/**
 * 展示币种金额 → quota（测试额度/返利金额录入用）。口径与运营工作台
 * formatQuotaWithCurrency 互逆：quota = 金额 / 汇率 × quotaPerUnit。
 * TOKENS 展示模式下金额输入仍按计费币种（回落 USD，汇率 1），与
 * formatBillingCurrencyFromUSD 的「计费场景永不按 tokens」口径一致。
 */
export function displayAmountToQuota(
  amount: number,
  display: {
    config: { quotaPerUnit: number }
    meta: { kind: string; exchangeRate?: number }
  }
): number {
  if (!Number.isFinite(amount)) return 0
  const rate =
    display.meta.kind === 'tokens' ? 1 : (display.meta.exchangeRate ?? 1)
  return Math.round((amount / rate) * display.config.quotaPerUnit)
}

/** quota → 展示币种金额（编辑回显用），与 displayAmountToQuota 互逆。 */
export function quotaToDisplayAmount(
  quota: number,
  display: {
    config: { quotaPerUnit: number }
    meta: { kind: string; exchangeRate?: number }
  }
): number {
  if (!Number.isFinite(quota)) return 0
  const rate =
    display.meta.kind === 'tokens' ? 1 : (display.meta.exchangeRate ?? 1)
  return (quota / display.config.quotaPerUnit) * rate
}

/** 秒级时间戳 → datetime-local 输入值（本地时区，分钟精度）。 */
export function timestampToDatetimeLocal(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds <= 0) return ''
  const date = new Date(seconds * 1000)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

/** datetime-local 输入值 → 秒级时间戳（空串返回 0）。 */
export function datetimeLocalToTimestamp(value: string): number {
  if (!value) return 0
  const ms = new Date(value).getTime()
  return Number.isFinite(ms) ? Math.floor(ms / 1000) : 0
}
