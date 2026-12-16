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

import type { AdminCapabilities } from '@/lib/admin-permissions'

export type UserPermissions = {
  sidebar_settings?: boolean
  sidebar_modules?: Record<string, unknown>
  admin_permissions?: AdminCapabilities
}

export interface AuthUser {
  id: number
  username: string
  display_name?: string
  email?: string
  role: number
  status?: number
  group?: string
  quota?: number
  used_quota?: number
  /** Lifetime coupon consumption, already included in `used_quota`. */
  coupon_quota_used?: number
  request_count?: number
  aff_code?: string
  aff_count?: number
  aff_quota?: number
  aff_history_quota?: number
  inviter_id?: number
  github_id?: string
  oidc_id?: string
  wechat_id?: string
  telegram_id?: string
  linux_do_id?: string
  setting?: Record<string, unknown> | string
  stripe_customer?: string
  sidebar_modules?: string
  permissions?: UserPermissions
  /**
   * Organization (enterprise) context pushed by `/api/user/self`.
   * `org_id` is 0 when the user does not belong to any organization, which is a
   * normal state rather than an error. `org_role` is an organization-scoped role
   * ('admin' | 'member') and is unrelated to the system `role` above.
   */
  org_id?: number
  org_name?: string
  org_role?: string
  /**
   * Member sub-quota inside the organization (`org_members.quota_limit` /
   * `quota_used`). `org_quota_limit <= 0` means the organization did not cap
   * the member. The creation-page quota gate treats an active membership with
   * an unlimited or non-exhausted sub-quota as a valid funding source even
   * when the personal wallet is empty.
   */
  org_quota_limit?: number
  org_quota_used?: number
  /**
   * Reseller context pushed by `/api/user/self`. `is_agent` marks a user
   * promoted to reseller, gating the agent-console entry (independent of
   * `role`). `agent_model_discounts` is that agent's own authorization config
   * — `{model name: deepest discount it may grant}` — and is an empty object
   * for everyone else. The agent console uses it to constrain the member
   * discount editor's model picker and per-model percentage floor.
   */
  is_agent?: boolean
  agent_model_discounts?: Record<string, number>
  /**
   * Sidebar feature menus this agent is allowed to see (keys such as
   * `experience`, `video_factory`, `model_styling`, `viral_hero`,
   * `viral_design`, `asset_library`, `prompt_library`). Empty/undefined means
   * every gated menu is hidden — the default for agents, who only develop
   * customers. Admins toggle it per agent in Agent Management; non-agents
   * ignore it entirely (no menu is ever hidden for them).
   */
  agent_menu_visibility?: string[]
  /**
   * Whether an admin configured at least one effective per-model discount
   * (ratio < 1) for this user. Pushed by `/api/user/self`; the discount details
   * themselves stay on the admin-only endpoint. Drives the default visibility
   * of the usage-log "original price / discount" columns: users without a
   * discount would only ever see "original price = cost, 100%".
   */
  has_model_discount?: boolean
}

interface AuthState {
  auth: {
    user: AuthUser | null
    setUser: (user: AuthUser | null) => void
    reset: () => void
  }
}

export const useAuthStore = create<AuthState>()((set) => {
  // Restore user info from localStorage
  const initUser = (() => {
    try {
      if (typeof window !== 'undefined') {
        const saved = window.localStorage.getItem('user')
        return saved ? JSON.parse(saved) : null
      }
    } catch {
      // Clear dirty data when parsing fails
      if (typeof window !== 'undefined') {
        window.localStorage.removeItem('user')
      }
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
              window.localStorage.setItem('user', JSON.stringify(user))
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
