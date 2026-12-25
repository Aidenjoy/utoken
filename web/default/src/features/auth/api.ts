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
  LoginPayload,
  LoginResponse,
  RegisterPayload,
} from './types'

// ============================================================================
// Authentication APIs
// ============================================================================

// 固定请求本站登录，避免分批部署时旧服务按默认方式处理账号密码。
export async function login(payload: LoginPayload) {
  const res = await api.post<LoginResponse>(
    '/api/user/login',
    {
      provider: 'local',
      username: payload.username,
      password: payload.password,
    },
    { params: { turnstile: payload.turnstile ?? '' } }
  )
  return res.data
}

// 退出登录
export async function logout(): Promise<ApiResponse> {
  const res = await api.post('/api/user/logout')
  return res.data
}

// 注册本站账号并使用服务端建立的会话。
export async function register(
  payload: RegisterPayload
): Promise<LoginResponse> {
  const res = await api.post<LoginResponse>(
    '/api/user/register',
    {
      username: payload.username,
      password: payload.password,
      email: payload.email,
      code: payload.code,
      invite_code: payload.invite_code,
      agreement: payload.agreement,
    },
    { params: { turnstile: payload.turnstile ?? '' } }
  )
  return res.data
}
