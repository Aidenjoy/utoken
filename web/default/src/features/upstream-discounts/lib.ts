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
import type { ChannelRecalcTask } from './types'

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

/**
 * 带符号金额展示：正数显式补 +（充值），负数保留格式化器的 - 号（作废/扣回）。
 * format 由调用方注入（formatQuotaWithCurrency），保持本模块纯函数可单测。
 */
export function formatSignedAmount(
  quota: number,
  format: (quota: number) => string
): string {
  const text = format(quota)
  if (quota > 0 && !text.startsWith('+')) return `+${text}`
  return text
}

/**
 * 金额输入校验（amount 类记录）：必填、有限、非 0、绝对值不超上限。
 * 返回 i18n 键（英文源串），null = 合法。与后端口径一致，不依赖前端隐藏。
 */
export function offerAmountInputError(amountText: string): string | null {
  const value = Number(amountText)
  if (amountText.trim() === '' || !Number.isFinite(value) || value === 0) {
    return 'Amount is required and cannot be zero'
  }
  if (value > 1e9 || value < -1e9) {
    return 'Amount exceeds the limit'
  }
  return null
}

/**
 * 未优惠时间输入校验（window 类记录）：起止成对必填、结束不早于开始。
 * 返回 i18n 键（英文源串），null = 合法。
 */
export function offerWindowInputError(
  startTs: number,
  endTs: number
): string | null {
  if (startTs <= 0 || endTs <= 0) {
    return 'Window start and end must be filled in pairs'
  }
  if (endTs < startTs) {
    return 'End time must not be earlier than start time'
  }
  return null
}

/**
 * 充值金额输入校验：必填、大于 0、最多两位小数、不超上限。
 * 返回 i18n 键（英文源串），null = 合法。与后端口径一致。
 */
export function topupAmountInputError(amountText: string): string | null {
  const text = amountText.trim()
  const value = Number(text)
  if (text === '' || !Number.isFinite(value) || value === 0) {
    return 'Amount is required and cannot be zero'
  }
  if (value < 0) return 'Amount must be greater than zero'
  // 两位小数判定用 toFixed 往返，避免大额数值乘 100 后的浮点尾差误报。
  if (Number(value.toFixed(2)) !== value) {
    return 'Amount can have at most two decimals'
  }
  if (value > 1e9) return 'Amount exceeds the limit'
  return null
}

/** 充值时间输入校验：必填。返回 i18n 键（英文源串），null = 合法。 */
export function topupTimeInputError(toppedUpAt: number): string | null {
  return toppedUpAt > 0 ? null : 'Top-up time is required'
}

/** 充值金额展示口径：固定两位小数、不缩写（配合 formatQuotaWithCurrency 使用）。 */
export const TOPUP_AMOUNT_FORMAT = {
  fixedDecimals: true,
  abbreviate: false,
  digitsSmall: 2,
} as const

// ============================================================================
// 渠道重算任务：轮询节奏 / 展示状态 / 单次错误提示（纯函数，便于单测）
// ============================================================================

export const RECALC_ACTIVE_POLL_INTERVAL_MS = 2500

/** 活动任务 = 排队中或执行中（终态后不再轮询）。 */
export function isRecalcTaskActive(task: ChannelRecalcTask): boolean {
  return task.status === 'pending' || task.status === 'running'
}

/**
 * 轮询节奏：查询出错（如 404/网络故障）立即停止，绝不循环重试刷屏；
 * 有活动任务时 2.5s 轮询进度；全部终态后停止。
 */
export function recalcJobsPollIntervalMs(
  jobs: ChannelRecalcTask[] | undefined,
  hasError: boolean
): number | false {
  if (hasError) return false
  return (jobs ?? []).some(isRecalcTaskActive)
    ? RECALC_ACTIVE_POLL_INTERVAL_MS
    : false
}

export type RecalcDisplayStatus = {
  labelKey: string
  variant: 'success' | 'warning' | 'danger' | 'info' | 'neutral'
}

/** 展示状态：框架 status 优先（排队/执行/失败），终态按 phase 细分。 */
export function recalcDisplayStatus(
  task: ChannelRecalcTask
): RecalcDisplayStatus {
  if (task.status === 'failed') return { labelKey: 'Failed', variant: 'danger' }
  if (task.status === 'pending') return { labelKey: 'Queued', variant: 'info' }
  if (task.status === 'running') return { labelKey: 'Running', variant: 'info' }
  const phase = task.result?.phase ?? task.state?.phase ?? ''
  switch (phase) {
    case 'cancelled':
      return { labelKey: 'Cancelled', variant: 'neutral' }
    case 'paused':
      return { labelKey: 'Paused', variant: 'warning' }
    case 'incomplete':
      return { labelKey: 'Incomplete', variant: 'warning' }
    default:
      return { labelKey: 'Completed', variant: 'success' }
  }
}

/** 错误提示只在「正常→出错」跳变时弹一次；持续出错不重复弹。 */
export function shouldToastQueryError(
  prevErrored: boolean,
  nowErrored: boolean
): boolean {
  return !prevErrored && nowErrored
}
