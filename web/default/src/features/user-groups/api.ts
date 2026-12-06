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
  PageInfo,
  UserGroup,
  UserGroupMember,
  UserGroupPayload,
} from './types'

export async function getUserGroups(
  params: { p?: number; page_size?: number; keyword?: string } = {}
): Promise<ApiResponse<PageInfo<UserGroup>>> {
  const { p = 1, page_size = 20, keyword } = params
  const query = new URLSearchParams()
  query.set('p', String(p))
  query.set('page_size', String(page_size))
  if (keyword) query.set('keyword', keyword)
  const res = await api.get(`/api/user_group/?${query.toString()}`, {
    skipBusinessError: true,
  })
  return res.data
}

export async function createUserGroup(
  payload: UserGroupPayload
): Promise<ApiResponse<UserGroup>> {
  const res = await api.post('/api/user_group/', payload)
  return res.data
}

export async function updateUserGroup(
  id: number,
  payload: UserGroupPayload
): Promise<ApiResponse> {
  const res = await api.put(`/api/user_group/${id}`, payload)
  return res.data
}

export async function deleteUserGroup(id: number): Promise<ApiResponse> {
  const res = await api.delete(`/api/user_group/${id}`)
  return res.data
}

export async function getUserGroupMembers(
  id: number,
  params: { p?: number; page_size?: number } = {}
): Promise<ApiResponse<PageInfo<UserGroupMember>>> {
  const { p = 1, page_size = 100 } = params
  const res = await api.get(
    `/api/user_group/${id}/members?p=${p}&page_size=${page_size}`
  )
  return res.data
}

export async function addUserGroupMembers(
  id: number,
  userIds: number[]
): Promise<ApiResponse<{ added: number }>> {
  const res = await api.post(`/api/user_group/${id}/members`, {
    user_ids: userIds,
  })
  return res.data
}

export async function removeUserGroupMembers(
  id: number,
  userIds: number[]
): Promise<ApiResponse<{ removed: number }>> {
  const res = await api.post(`/api/user_group/${id}/members/remove`, {
    user_ids: userIds,
  })
  return res.data
}

export async function getUserGroupDiscounts(
  id: number
): Promise<ApiResponse<{ discounts: Record<string, number> }>> {
  const res = await api.get(`/api/user_group/${id}/model_discounts`)
  return res.data
}

export async function updateUserGroupDiscounts(
  id: number,
  discounts: Record<string, number>
): Promise<ApiResponse> {
  const res = await api.put(`/api/user_group/${id}/model_discounts`, {
    discounts,
  })
  return res.data
}