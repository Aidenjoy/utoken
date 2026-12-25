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
import { create } from 'zustand'

/**
 * 登录用户身份。创作平台只用登录做身份识别、项目归属与数据隔离，
 * 不持有任何余额、额度、折扣、组织或代理等资金语义字段。
 */
export interface AuthUser {
  id: number
  username: string
  display_name?: string
  email?: string
  role: number
  status?: number
  /** 用户界面偏好（后端以 JSON 字符串下发） */
  setting?: Record<string, unknown> | string
}

interface AuthState {
  auth: {
    user: AuthUser | null
    setUser: (user: AuthUser | null) => void
    reset: () => void
  }
}

export const useAuthStore = create<AuthState>()((set) => {
  // 旧缓存没有本站身份标记，不能用它跳过登录。有效会话可通过 /user/self 恢复。
  const initUser = ((): AuthUser | null => {
    try {
      if (typeof window !== 'undefined') {
        const saved = window.localStorage.getItem('user')
        if (!saved) return null
        const cached = JSON.parse(saved) as { localUser?: AuthUser } | null
        if (cached?.localUser?.id) return cached.localUser
        window.localStorage.removeItem('user')
        window.localStorage.removeItem('uid')
      }
    } catch {
      // 存储不可用或内容损坏时由服务端复核会话。
    }
    return null
  })()

  return {
    auth: {
      user: initUser,
      setUser: (user) =>
        set((state) => {
          // Persist user to localStorage
          if (typeof window !== 'undefined') {
            if (user) {
              window.localStorage.setItem(
                'user',
                JSON.stringify({ localUser: user })
              )
            } else {
              window.localStorage.removeItem('user')
            }
          }
          return { ...state, auth: { ...state.auth, user } }
        }),
      reset: () =>
        set((state) => {
          if (typeof window !== 'undefined') {
            window.localStorage.removeItem('user')
          }
          return {
            ...state,
            auth: { ...state.auth, user: null },
          }
        }),
    },
  }
})
