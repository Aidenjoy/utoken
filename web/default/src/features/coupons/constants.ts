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
import type { TFunction } from 'i18next'

import type { StatusBadgeProps } from '@/components/status-badge'

import type { CouponStatus } from './types'

export const COUPON_STATUS_VALUES = [
  'active',
  'expired',
  'used_up',
  'revoked',
] as const

// labelKey values are i18n keys; use t(config.labelKey) in components
export const COUPON_STATUSES: Record<
  CouponStatus,
  Pick<StatusBadgeProps, 'variant'> & { labelKey: string }
> = {
  active: { labelKey: 'Active', variant: 'success' },
  expired: { labelKey: 'Expired', variant: 'warning' },
  used_up: { labelKey: 'Used Up', variant: 'neutral' },
  revoked: { labelKey: 'Revoked', variant: 'neutral' },
} as const

export function getCouponStatusOptions(t: TFunction) {
  return COUPON_STATUS_VALUES.map((value) => ({
    label: t(COUPON_STATUSES[value].labelKey),
    value,
  }))
}

export const COUPON_VALIDATION = {
  MAX_BATCH_USERS: 100,
  MAX_MODELS: 200,
  MAX_REMARK_LENGTH: 255,
} as const
