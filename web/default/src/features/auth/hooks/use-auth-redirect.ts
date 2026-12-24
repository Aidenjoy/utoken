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
import { useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import i18n from 'i18next'

import type { User } from '@/features/auth/types'
import { getSelf } from '@/lib/api'
import { postLoginPath } from '@/lib/app-mode'
import { useAuthStore } from '@/stores/auth-store'

import { getDesktopAuthorizationPath } from '../lib/desktop-authorization'
import { removeUserId, saveUserId } from '../lib/storage'

function getSavedLanguage(user: User): string | undefined {
  const userData = user as unknown as Record<string, unknown>
  if (typeof userData.language === 'string') {
    return userData.language
  }

  if (typeof userData.setting !== 'string') {
    return undefined
  }

  try {
    const setting = JSON.parse(userData.setting) as { language?: unknown }
    return typeof setting.language === 'string' ? setting.language : undefined
  } catch {
    return undefined
  }
}

/**
 * Hook for handling authentication redirects and user data management
 */
export function useAuthRedirect() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { auth } = useAuthStore()

  /**
   * Handle successful login
   * @param userData - Optional user data from login response
   * @param redirectTo - Redirect path after login
   */
  const handleLoginSuccess = async (
    userData?: { id?: number } | null,
    redirectTo?: string
  ) => {
    const desktopPath = getDesktopAuthorizationPath(redirectTo)
    try {
      // 仅在新账号登录成功后清理旧身份，取消或登录失败时保留原会话。
      if (desktopPath) {
        queryClient.clear()
        removeUserId()
        auth.reset()
      }
      if (userData?.id) {
        saveUserId(userData.id)
      }

      const self = await getSelf()
      if (self?.success && self.data) {
        const user = self.data as User
        auth.setUser(user)

        // Update user ID if not already set
        if (user.id) {
          saveUserId(user.id)
        }

        // Restore saved language preference
        const savedLang = getSavedLanguage(user)
        if (savedLang && savedLang !== i18n.language) {
          i18n.changeLanguage(savedLang)
        }
      }
    } catch (error) {
      // eslint-disable-next-line no-console
      console.error('Failed to fetch user data:', error)
    }

    // 走完整页面请求，让服务端按新 Cookie 展示账号并生成新的确认表单。
    if (desktopPath) {
      window.location.replace(desktopPath)
      return
    }

    // Navigate to target page
    const targetPath = postLoginPath(redirectTo)
    navigate({ to: targetPath, replace: true })
  }

  /**
   * Redirect to login page
   */
  const redirectToLogin = () => {
    navigate({ to: '/sign-in', replace: true })
  }

  /**
   * Redirect to register page
   */
  const redirectToRegister = () => {
    navigate({ to: '/sign-up', replace: true })
  }

  return {
    handleLoginSuccess,
    redirectToLogin,
    redirectToRegister,
  }
}
