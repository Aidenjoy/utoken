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
import type { PermissionCatalog } from '@/lib/admin-permissions'
import { api } from '@/lib/api'

import type {
  User,
  GetUsersParams,
  GetUsersResponse,
  SearchUsersParams,
  UserFormData,
  ManageUserAction,
  ManageUserQuotaPayload,
  ApiResponse,
} from './types'

// ============================================================================
// User Management APIs
// ============================================================================

/**
 * Get paginated users list
 */
export async function getUsers(
  params: GetUsersParams = {}
): Promise<GetUsersResponse> {
  const { p = 1, page_size = 10 } = params
  const res = await api.get(`/api/user/?p=${p}&page_size=${page_size}`)
  return res.data
}

/**
 * Search users by keyword, group and attribution (agent / organization)
 */
export async function searchUsers(
  params: SearchUsersParams
): Promise<GetUsersResponse> {
  const {
    keyword = '',
    group = '',
    role = '',
    status = '',
    agent = '',
    org = '',
    p = 1,
    page_size = 10,
  } = params
  const queryParams = new URLSearchParams()
  queryParams.set('keyword', keyword)
  queryParams.set('group', group)
  if (role) queryParams.set('role', role)
  if (status) queryParams.set('status', status)
  if (agent) queryParams.set('agent', agent)
  if (org) queryParams.set('org', org)
  queryParams.set('p', String(p))
  queryParams.set('page_size', String(page_size))
  const res = await api.get(`/api/user/search?${queryParams.toString()}`)
  return res.data
}

/**
 * Get single user by ID
 */
export async function getUser(id: number): Promise<ApiResponse<User>> {
  const res = await api.get(`/api/user/${id}`)
  return res.data
}

/**
 * Create a new user
 */
export async function createUser(
  data: UserFormData
): Promise<ApiResponse<User>> {
  const res = await api.post('/api/user/', data)
  return res.data
}

/**
 * Update an existing user
 */
export async function updateUser(
  data: UserFormData & { id: number }
): Promise<ApiResponse<Partial<User>>> {
  const res = await api.put('/api/user/', data)
  return res.data
}

/**
 * Delete a single user (hard delete)
 */
export async function deleteUser(id: number): Promise<ApiResponse> {
  const res = await api.delete(`/api/user/${id}/`)
  return res.data
}

/**
 * Manage user (promote, demote, enable, disable, delete)
 */
export async function manageUser(
  id: number,
  action: ManageUserAction
): Promise<ApiResponse<Partial<User>>> {
  const res = await api.post('/api/user/manage', { id, action })
  return res.data
}

/**
 * Set a user's token consumption rate from two discounts: the server computes
 * rate = expectedDiscount / purchaseDiscount. Passing 0 for both clears the
 * rate (restoring the default 1.0x multiplier). Only affects seedance video
 * task billing.
 */
export async function updateUserTokenRate(
  id: number,
  expectedDiscount: number,
  purchaseDiscount: number
): Promise<ApiResponse> {
  const res = await api.put(`/api/user/${id}/token_rate`, {
    expected_discount: expectedDiscount,
    purchase_discount: purchaseDiscount,
  })
  return res.data
}

/**
 * Get a user's per-model discounts (admin only). Values are ratios in (0, 1]
 * keyed by the request model name; a key may end with `*` to match a prefix.
 * An empty object means no discount (original price).
 */
export async function getUserModelDiscounts(
  id: number
): Promise<
  ApiResponse<{ discounts: Record<string, number>; template_id: number }>
> {
  const res = await api.get(`/api/user/${id}/model_discounts`)
  return res.data
}

/**
 * Replace a user's per-model discounts (admin only). Passing an empty object
 * clears every discount. Only wallet billing is affected; subscription
 * deductions and top-up bonuses stay at full price. A positive templateId
 * links the user to that template and adopts its current discounts; 0 saves
 * the submitted values and unlinks any template.
 */
export async function updateUserModelDiscounts(
  id: number,
  discounts: Record<string, number>,
  templateId = 0
): Promise<
  ApiResponse<{ discounts: Record<string, number>; template_id: number }>
> {
  const res = await api.put(`/api/user/${id}/model_discounts`, {
    discounts,
    template_id: templateId,
  })
  return res.data
}

/**
 * Set the identity tag of one or more users (admin only). An empty tag clears
 * the classification. The tag only changes how trial quota is grouped on the
 * funding dashboard; it never moves quota.
 */
export async function updateUsersIdentityTag(
  userIds: number[],
  identityTag: string
): Promise<ApiResponse> {
  const res = await api.put('/api/user/identity_tag', {
    user_ids: userIds,
    identity_tag: identityTag,
  })
  return res.data
}

/**
 * Adjust user quota atomically (add/subtract/override)
 */
export async function adjustUserQuota(
  payload: ManageUserQuotaPayload
): Promise<ApiResponse<Partial<User>>> {
  const res = await api.post('/api/user/manage', payload)
  return res.data
}

/**
 * Reset user's Passkey registration
 */
export async function resetUserPasskey(id: number): Promise<ApiResponse> {
  const res = await api.delete(`/api/user/${id}/reset_passkey`)
  return res.data
}

/**
 * Reset user's Two-Factor Authentication setup
 */
export async function resetUserTwoFA(id: number): Promise<ApiResponse> {
  const res = await api.delete(`/api/user/${id}/2fa`)
  return res.data
}

/**
 * Get all available groups
 */
export async function getGroups(): Promise<ApiResponse<string[]>> {
  const res = await api.get('/api/group/')
  return res.data
}

/**
 * Get the permission catalog (resources, actions, and role baselines).
 * Source of truth lives in the backend authz package.
 */
export async function getPermissionCatalog(): Promise<PermissionCatalog> {
  const res = await api.get('/api/authz/catalog')
  return {
    resources: res.data?.data?.resources ?? [],
    roles: res.data?.data?.roles ?? [],
  }
}

// ============================================================================
// Admin Binding Management APIs
// ============================================================================

export interface OAuthBinding {
  provider_id: string
  provider_name: string
  user_id?: number
  external_id?: string
}

/**
 * Get user's custom OAuth bindings (admin)
 */
export async function getUserOAuthBindings(
  userId: number
): Promise<ApiResponse<OAuthBinding[]>> {
  const res = await api.get(`/api/user/${userId}/oauth/bindings`)
  return res.data
}

/**
 * Clear a user's built-in binding (admin)
 */
export async function adminClearUserBinding(
  userId: number,
  bindingType: string
): Promise<ApiResponse> {
  const res = await api.delete(`/api/user/${userId}/bindings/${bindingType}`)
  return res.data
}

/**
 * Unbind custom OAuth for a user (admin)
 */
export async function adminUnbindCustomOAuth(
  userId: number,
  providerId: string
): Promise<ApiResponse> {
  const res = await api.delete(
    `/api/user/${userId}/oauth/bindings/${providerId}`
  )
  return res.data
}

/**
 * Bind an email for a user on behalf of an admin. Only accounts without an
 * email can be bound; an already-bound account gets a business error from the
 * server, which the caller toasts itself, hence the interceptor is silenced.
 */
export async function adminBindUserEmail(
  userId: number,
  email: string
): Promise<ApiResponse> {
  const res = await api.put(
    `/api/user/${userId}/email`,
    { email },
    { skipBusinessError: true }
  )
  return res.data
}

/**
 * Bind (or unbind, with agentId 0) a user to a reseller on behalf of an admin.
 * Binding mirrors registering with the reseller's invite code: the user becomes
 * the reseller's member, is confined to its authorized models, and receives the
 * per-model discounts the reseller configures. Business errors (missing or
 * disabled reseller) are toasted by the caller, so the interceptor is silenced.
 */
export async function adminBindUserAgent(
  userId: number,
  agentId: number
): Promise<ApiResponse> {
  const res = await api.put(
    `/api/user/${userId}/agent`,
    { agent_id: agentId },
    { skipBusinessError: true }
  )
  return res.data
}
