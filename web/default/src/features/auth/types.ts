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
import type { AuthUser } from '@/stores/auth-store'

/**
 * 登录用户身份。创作平台只关心身份、归属与界面偏好，
 * 不包含任何余额、额度、折扣、组织或代理等资金语义字段。
 */
export type User = AuthUser

// ============================================================================
// API Payloads
// ============================================================================

export interface LoginPayload {
  username: string
  password: string
  turnstile?: string
}

export interface RegisterPayload {
  email?: string
  code?: string
  invite_code?: string
  agreement?: boolean
  username: string
  password: string
  turnstile?: string
}

// ============================================================================
// API Responses
// ============================================================================

export interface LoginResponse {
  success: boolean
  message: string
  data?: {
    id?: number
    username?: string
    display_name?: string
    role?: number
    status?: number
  }
}

export interface ApiResponse {
  success: boolean
  message: string
  data?: unknown
}

// ============================================================================
// System Status
// ============================================================================

export interface SystemStatus {
  success?: boolean
  message?: string
  data?: {
    version?: string
    app_mode?: string
    start_time?: number
    system_name?: string
    logo?: string
    footer_html?: string
    server_address?: string
    password_login?: boolean
    local_login_enabled?: boolean
    password_register?: boolean
    register_enabled?: boolean
    turnstile_check?: boolean
    turnstile_site_key?: string
    setup?: boolean
    user_agreement_enabled?: boolean
    privacy_policy_enabled?: boolean
    [key: string]: unknown
  }
  // Allow direct access to common properties
  version?: string
  app_mode?: string
  system_name?: string
  logo?: string
  footer_html?: string
  server_address?: string
  password_login?: boolean
  local_login_enabled?: boolean
  password_register?: boolean
  register_enabled?: boolean
  turnstile_check?: boolean
  turnstile_site_key?: string
  setup?: boolean
  user_agreement_enabled?: boolean
  privacy_policy_enabled?: boolean
  [key: string]: unknown
}

// ============================================================================
// Form Props
// ============================================================================

export interface AuthFormProps extends React.HTMLAttributes<HTMLFormElement> {
  redirectTo?: string
}
