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
import type { UserProfile, UserSettings } from './types'

/** 解析后端下发的 setting JSON 字符串 */
export function parseUserSettings(setting?: string): UserSettings {
  if (!setting) return {}
  try {
    const parsed = JSON.parse(setting) as UserSettings
    return parsed && typeof parsed === 'object' ? parsed : {}
  } catch {
    return {}
  }
}

/** 展示名优先于用户名 */
export function getDisplayName(profile: UserProfile | null): string {
  if (!profile) return ''
  return profile.display_name?.trim() || profile.username
}
