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
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { useStatus } from '@/hooks/use-status'
import { parseHeaderNavModulesFromStatus } from '@/lib/nav-modules'
import { useAuthStore } from '@/stores/auth-store'

export type TopNavLink = {
  title: string
  href: string
  disabled?: boolean
  requiresAuth?: boolean
  external?: boolean
  sameTab?: boolean
  icon?: React.ElementType
  children?: TopNavLink[]
}

/**
 * Generate top navigation links based on HeaderNavModules configuration from backend /api/status
 * Backend format example (stringified JSON):
 * {
 *   home: true,
 *   console: true,
 *   pricing: { enabled: true, requireAuth: false },
 *   rankings: { enabled: true, requireAuth: false },
 *   docs: true,
 *   about: true
 * }
 */
export function useTopNavLinks(): TopNavLink[] {
  const { t } = useTranslation()
  const { status } = useStatus()
  const { auth } = useAuthStore()

  // Parse HeaderNavModules
  const modules = useMemo(() => {
    return parseHeaderNavModulesFromStatus(
      status as Record<string, unknown> | null
    )
  }, [status])

  // Documentation link (may be external)
  const docsLink: string | undefined = status?.docs_link as string | undefined

  const isAuthed = !!auth?.user

  const links: TopNavLink[] = []

  // 官网 — 外链跳转到云大师官网，置于「首页」之前
  links.push({
    title: t('Official Website'),
    href: 'https://www.yundashi.com/',
    external: true,
  })

  // 首页
  if (modules?.home !== false) {
    links.push({ title: t('Home'), href: '/' })
  }

  // Models and the dedicated price overview share the pricing module switch.
  const pricing = modules?.pricing
  if (pricing && typeof pricing === 'object' && pricing.enabled) {
    const requiresAuth = pricing.requireAuth && !isAuthed
    links.push({ title: t('Models'), href: '/pricing', requiresAuth })
    links.push({ title: t('Price'), href: '/prices', requiresAuth })
  }

  // Rankings — displayed as Models
  const rankings = modules?.rankings
  if (rankings && typeof rankings === 'object' && rankings.enabled) {
    const requiresAuth = rankings.requireAuth && !isAuthed
    links.push({ title: t('Models'), href: '/pricing', requiresAuth })
  }

  // 文档 — 原「教程」一级菜单提升为直链，统一命名为「文档」。
  // 联系客服不在此列，改由各页头/页脚独立渲染的 SupportPopover 弹窗承载。
  links.push({ title: t('Docs'), href: '/docs' })

  // 外部文档链接 — 仅在后台配置了外部 docsLink 时追加，避免出现重复的 /docs 菜单。
  if (modules?.docs === true && docsLink) {
    links.push({ title: t('Docs'), href: docsLink, external: true })
  }

  // About — hidden by default, enable via backend config
  if (modules?.about === true) {
    links.push({ title: t('About'), href: '/about' })
  }

  // 去除标题与地址完全相同的重复项（例如 pricing 与 rankings 同时开启）。
  return links.filter(
    (link, index) =>
      links.findIndex(
        (item) => item.title === link.title && item.href === link.href
      ) === index
  )
}
