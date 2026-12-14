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
  DiscountTemplate,
  DiscountTemplatePayload,
  GetDiscountTemplatesResponse,
  GetDiscountTemplateUsersResponse,
} from './types'

export async function getDiscountTemplates(
  params: { p?: number; page_size?: number; keyword?: string } = {}
): Promise<GetDiscountTemplatesResponse> {
  const { p = 1, page_size = 20, keyword } = params
  const query = new URLSearchParams()
  query.set('p', String(p))
  query.set('page_size', String(page_size))
  if (keyword) query.set('keyword', keyword)
  const res = await api.get(`/api/discount_template/?${query.toString()}`)
  return res.data
}

export async function getAllDiscountTemplates(): Promise<
  ApiResponse<DiscountTemplate[]>
> {
  const res = await api.get('/api/discount_template/all')
  return res.data
}

export async function createDiscountTemplate(
  payload: DiscountTemplatePayload
): Promise<ApiResponse<DiscountTemplate>> {
  const res = await api.post('/api/discount_template/', payload)
  return res.data
}

export async function updateDiscountTemplate(
  id: number,
  payload: DiscountTemplatePayload
): Promise<ApiResponse> {
  const res = await api.put(`/api/discount_template/${id}`, payload)
  return res.data
}

export async function deleteDiscountTemplate(id: number): Promise<ApiResponse> {
  const res = await api.delete(`/api/discount_template/${id}`)
  return res.data
}

export async function getDiscountTemplateUsers(
  id: number,
  params: { p?: number; page_size?: number } = {}
): Promise<GetDiscountTemplateUsersResponse> {
  const { p = 1, page_size = 100 } = params
  const query = new URLSearchParams()
  query.set('p', String(p))
  query.set('page_size', String(page_size))
  const res = await api.get(
    `/api/discount_template/${id}/users?${query.toString()}`
  )
  return res.data
}

export async function assignDiscountTemplateUsers(
  id: number,
  userIds: number[]
): Promise<ApiResponse> {
  const res = await api.post(`/api/discount_template/${id}/users`, {
    user_ids: userIds,
  })
  return res.data
}

export async function removeDiscountTemplateUsers(
  id: number,
  userIds: number[]
): Promise<ApiResponse> {
  const res = await api.post(`/api/discount_template/${id}/users/remove`, {
    user_ids: userIds,
  })
  return res.data
}
