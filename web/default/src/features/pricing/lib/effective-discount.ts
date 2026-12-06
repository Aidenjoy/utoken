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
// 模型广场对所有人统一展示网站公开折扣；个人按模型折扣仅在后端计费链路生效。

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
