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
// Mirrors common/user_discount.go: personal per-model discount wins, else public.

export function sanitizeDiscountRatio(value: number | undefined): number {
  if (
    value === undefined ||
    !Number.isFinite(value) ||
    value <= 0 ||
    value > 1
  ) {
    return 1
  }
  return value
}

export function resolveEffectiveDiscount(
  modelName: string,
  userDiscounts: Record<string, number> | undefined,
  publicDiscount: number | undefined
): number {
  const userRatio = resolveUserDiscount(modelName, userDiscounts)
  if (userRatio < 1) return userRatio
  return sanitizeDiscountRatio(publicDiscount)
}

function resolveUserDiscount(
  modelName: string,
  discounts: Record<string, number> | undefined
): number {
  if (!modelName || !discounts) return 1

  const exact = discounts[modelName]
  if (exact !== undefined && isValidRatio(exact)) return exact

  let bestPrefix = ''
  let bestRatio = 1
  for (const [key, ratio] of Object.entries(discounts)) {
    if (!key.endsWith('*') || !isValidRatio(ratio)) continue
    const prefix = key.slice(0, -1)
    if (prefix === '' || !modelName.startsWith(prefix)) continue
    if (prefix.length > bestPrefix.length) {
      bestPrefix = prefix
      bestRatio = ratio
    }
  }
  return bestRatio
}

function isValidRatio(value: number): boolean {
  return Number.isFinite(value) && value > 0 && value <= 1
}

// One key serves both badge forms: zh reads "{{value}}折", others "{{percent}}% OFF".
export function discountBadgeParts(ratio: number): {
  value: number
  percent: number
} {
  const safe = sanitizeDiscountRatio(ratio)
  return {
    value: Math.round(safe * 100) / 10,
    percent: Math.round((1 - safe) * 1000) / 10,
  }
}
