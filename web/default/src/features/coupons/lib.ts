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
import type { Coupon } from './types'

/** Parse the stored models JSON; empty/invalid means all models. */
export function parseCouponModels(models: string): string[] {
  if (!models) return []
  try {
    const parsed: unknown = JSON.parse(models)
    if (!Array.isArray(parsed)) return []
    return parsed.filter((item): item is string => typeof item === 'string')
  } catch {
    return []
  }
}

export function couponRemaining(coupon: Coupon): number {
  return Math.max(0, coupon.amount_total - coupon.amount_used)
}

/** Active status can lag the cron; treat a past expiry as expired for display. */
export function isCouponExpired(coupon: Coupon): boolean {
  return (
    coupon.status === 'expired' ||
    (coupon.status === 'active' && coupon.expires_at <= Date.now() / 1000)
  )
}
