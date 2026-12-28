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

export type CouponStatus = 'active' | 'expired' | 'used_up' | 'revoked'

export interface Coupon {
  id: number
  user_id: number
  amount_total: number
  amount_used: number
  /** JSON array of model names; empty string means all models. */
  models: string
  status: CouponStatus
  expires_at: number
  remark: string
  created_by: number
  revoked_at: number
  created_at: number
  updated_at: number
  /** Owner display info, filled in by the admin list; empty when the user is gone. */
  username?: string
  display_name?: string
  user_remark?: string
}

export interface CouponRecord {
  id: number
  request_id: string
  user_id: number
  coupon_id: number
  pre_consumed: number
  post_delta: number
  status: 'consumed' | 'refunded'
  created_at: number
  updated_at: number
}

export interface ApiResponse<T = unknown> {
  success: boolean
  message?: string
  data?: T
}

export interface GetCouponsParams {
  p?: number
  page_size?: number
  user_id?: number
  status?: string
}

export interface GetCouponsResponse {
  success: boolean
  message?: string
  data?: {
    items: Coupon[]
    total: number
    page: number
    page_size: number
  }
}

export interface CreateCouponsRequest {
  user_ids: number[]
  /** Face value in quota units (converted from dollars in the form). */
  amount: number
  /** Empty array means all models. */
  models: string[]
  expires_at: number
  remark?: string
}

export interface CreateCouponsResult {
  created: Coupon[]
  failed: { user_id: number; error: string }[]
}

export type CouponsDialogType = 'create' | 'revoke' | 'records'
