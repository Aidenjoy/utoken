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
import { api } from '@/lib/api'

import type {
  ApiResponse,
  Coupon,
  CouponRecord,
  CreateCouponsRequest,
  CreateCouponsResult,
  GetCouponsParams,
  GetCouponsResponse,
} from './types'

export async function getCoupons(
  params: GetCouponsParams = {}
): Promise<GetCouponsResponse> {
  const { p = 1, page_size = 10, user_id, status } = params
  const queryParams = new URLSearchParams()
  queryParams.set('p', String(p))
  queryParams.set('page_size', String(page_size))
  if (user_id) queryParams.set('user_id', String(user_id))
  if (status) queryParams.set('status', status)
  const res = await api.get(
    `/api/coupon/admin/coupons?${queryParams.toString()}`
  )
  return res.data
}

export async function createCoupons(
  data: CreateCouponsRequest
): Promise<ApiResponse<CreateCouponsResult>> {
  const res = await api.post('/api/coupon/admin/coupons', data)
  return res.data
}

export async function revokeCoupon(id: number): Promise<ApiResponse> {
  const res = await api.post(`/api/coupon/admin/coupons/${id}/revoke`)
  return res.data
}

export async function getCouponRecords(
  id: number,
  params: { p?: number; page_size?: number } = {}
): Promise<
  ApiResponse<{
    items: CouponRecord[]
    total: number
    page: number
    page_size: number
  }>
> {
  const { p = 1, page_size = 20 } = params
  const res = await api.get(
    `/api/coupon/admin/coupons/${id}/records?p=${p}&page_size=${page_size}`
  )
  return res.data
}

export async function getSelfCoupons(): Promise<ApiResponse<Coupon[]>> {
  const res = await api.get('/api/coupon/self')
  return res.data
}
