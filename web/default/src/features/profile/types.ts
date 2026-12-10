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
// ============================================================================
// Profile Type Definitions
// ============================================================================

/**
 * Generic API response
 */
export interface ApiResponse<T = unknown> {
  success: boolean
  message?: string
  data?: T
}

/**
 * 用户身份信息。创作平台只返回身份与界面偏好，
 * 不包含余额、额度、请求数、折扣、邀请或任何资金语义字段。
 */
export interface UserProfile {
  id: number
  username: string
  display_name?: string
  email?: string
  role: number
  status: number
  /** 用户界面偏好（后端以 JSON 字符串下发） */
  setting?: string
}

/**
 * Parsed user settings
 */
export interface UserSettings {
  /** Preferred interface/API response language */
  language?: string
}

/**
 * 用户可修改的身份字段
 */
export interface UpdateUserRequest {
  display_name?: string
  language?: string
}
