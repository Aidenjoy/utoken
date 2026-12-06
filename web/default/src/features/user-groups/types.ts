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

// ---------------------------------------------------------------------------
// User Groups (mirrors model/user_group.go)
// ---------------------------------------------------------------------------

export interface UserGroup {
  id: number
  name: string
  remark: string
  model_discounts: string
  created_by: number
  created_at: number
  updated_at: number
  member_count: number
}

export interface UserGroupMember {
  user_id: number
  username: string
  display_name: string
  email: string
  org_id: number
  joined_at: number
}

export interface UserGroupPayload {
  name: string
  remark?: string
  user_ids?: number[]
}

export interface ApiResponse<T = unknown> {
  success: boolean
  message: string
  data?: T
}

export interface PageInfo<T> {
  page: number
  page_size: number
  total: number
  items: T[]
}