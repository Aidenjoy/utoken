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
// 后端把折扣存成 (0,1] 的小数并保留 4 位，UI 以百分比输入/展示（80 → 0.8）。
export const MIN_PERCENT = 0.1
export const MAX_PERCENT = 100
const RATIO_PRECISION = 10000

export interface DiscountRow {
  /** 稳定的行 id，模型名是固定 label，但通配行可被删除，行序号仍需稳定 */
  id: string
  model: string
  percent: string
  /** 分时计价勾选（仅上游折扣页启用）：空闲时段应收再乘 0.5 */
  offpeak?: boolean
}

let rowSeq = 0

export function nextDiscountRowId(): string {
  rowSeq += 1
  return `discount-row-${rowSeq}`
}

function ratioToPercent(ratio: number): string {
  return String(Math.round(ratio * 100 * 100) / 100)
}

/**
 * 行清单 = 在线模型 ∪ 折扣键，未配置的停在原价 100%。
 * 折扣键由后端按在线模型过滤后下发，因此这里只会额外带入命中的 `prefix*` 通配行。
 */
export function buildDiscountRows(
  models: string[],
  discounts: Record<string, number>
): DiscountRow[] {
  const catalog = new Set<string>()
  for (const model of models) {
    if (model.trim()) catalog.add(model.trim())
  }
  for (const key of Object.keys(discounts)) catalog.add(key)
  return [...catalog]
    .sort((a, b) => a.localeCompare(b))
    .map((model) => {
      const stored = discounts[model]
      const percent =
        typeof stored === 'number' && stored > 0 && stored < 1
          ? ratioToPercent(stored)
          : String(MAX_PERCENT)
      return { id: nextDiscountRowId(), model, percent }
    })
}

/**
 * 显式「无折扣」配置：非空且所有键都是全价 1.0。
 * 与「未配置」（空 map，不记录上游成本）区分：无折扣仍按原价 100% 记录上游成本。
 */
export function isNoDiscountMap(discounts: Record<string, number>): boolean {
  const values = Object.values(discounts)
  return values.length > 0 && values.every((value) => value === 1)
}

/**
 * 显式「测试渠道」配置：非空且所有键都是 0（上游 0 成本）。
 * 与「未配置」（空 map，不记录上游成本）区分：缺失键才是未配置，显式 0 是测试期。
 */
export function isTrialDiscountMap(discounts: Record<string, number>): boolean {
  const values = Object.values(discounts)
  return values.length > 0 && values.every((value) => value === 0)
}

/** 停在原价的行不提交：缺失键即原价，避免把 1.0 写进折扣表造成整表膨胀。
 * 例外：勾选分时计价的行 100% 也提交（否则空闲半价无从记录）。 */
export function discountRowsToMap(rows: DiscountRow[]): Record<string, number> {
  const discounts: Record<string, number> = {}
  for (const row of rows) {
    const percent = Number.parseFloat(row.percent)
    if (!Number.isFinite(percent)) continue
    if (percent >= MAX_PERCENT && row.offpeak !== true) continue
    discounts[row.model.trim()] =
      Math.round((Math.min(percent, MAX_PERCENT) / 100) * RATIO_PRECISION) /
      RATIO_PRECISION
  }
  return discounts
}

/** 与后端 NormalizeModelDiscounts 对齐，但错误就地提示而不是等 400。 */
export function validateDiscountRows(
  rows: DiscountRow[],
  t: (key: string, options?: Record<string, unknown>) => string
): string {
  const seen = new Set<string>()
  for (const row of rows) {
    const model = row.model.trim()
    if (!model) return t('Model name is required')
    if (seen.has(model)) return t('Duplicate model name')
    seen.add(model)
    const percent = Number.parseFloat(row.percent)
    if (
      row.percent.trim() === '' ||
      !Number.isFinite(percent) ||
      percent < MIN_PERCENT ||
      percent > MAX_PERCENT
    ) {
      return t('Discount must be between {{min}} and {{max}}', {
        min: MIN_PERCENT,
        max: MAX_PERCENT,
      })
    }
  }
  return ''
}
