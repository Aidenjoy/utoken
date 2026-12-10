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
import {
  ZoomIn,
  Workflow,
  Utensils,
  UserRound,
  ShoppingCart,
  Shirt,
  Settings2,
  Scissors,
  Package,
  Megaphone,
  Layers,
  Images,
  Image as ImageIcon,
  Gift,
  Clapperboard,
  Camera,
  Box,
  CreditCard,
  FileText,
  ListTodo,
  Radio,
  ServerCog,
  Settings,
  User,
  Users,
  Wallet,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { type SidebarData } from '@/components/layout/types'
import { ROLE } from '@/lib/roles'

/**
 * Root navigation groups for the application sidebar.
 *
 * These are shown when the URL does not match any nested sidebar view
 * registered in `layout/lib/sidebar-view-registry.ts`.
 */
export function useSidebarData(): SidebarData {
  const { t } = useTranslation()

  return {
    navGroups: [
    {
      id: 'director',
      title: t('Video Factory'),
      items: [
        {
          title: t('Smart Canvas'),
          url: '/canvas',
          icon: Workflow,
        },
        {
          title: t('Short Drama'),
          url: '/director/drama',
          icon: Clapperboard,
        },
        {
          title: t('E-commerce Video'),
          url: '/director/ecommerce',
          icon: ShoppingCart,
        },
        {
          title: t('Ad Video'),
          url: '/director/ad',
          icon: Megaphone,
        },
        {
          title: t('Daily Video'),
          url: '/director/daily',
          icon: Camera,
        },
        {
          title: t('Asset library'),
          url: '/director/source-assets',
          icon: Images,
        },
        {
          title: t('Model Settings'),
          url: '/director/settings',
          icon: Settings2,
        },
      ],
    },
    {
      id: 'try-on',
      title: t('Model Styling'),
      items: [
        {
          title: t('Dedicated Model'),
          url: '/try-on/model-studio',
          icon: UserRound,
        },
        {
          title: t('Free Try-On'),
          url: '/try-on/free',
          icon: Shirt,
        },
        {
          title: t('Multi-Item Try-On'),
          url: '/try-on/multi',
          icon: Layers,
        },
        {
          title: t('Duo Try-On'),
          url: '/try-on/duo',
          icon: Users,
        },
      ],
    },
    {
      id: 'viral-hero',
      title: t('Viral Hero Image'),
      items: [
        {
          title: t('Hero Image Design'),
          url: '/viral-hero/hero-design',
          icon: ImageIcon,
        },
        {
          title: t('Hero Image Set'),
          url: '/viral-hero/hero-set',
          icon: Images,
        },
        {
          title: t('Detail Page Images'),
          url: '/viral-hero/detail-page',
          icon: FileText,
        },
        {
          title: t('Detail Images'),
          url: '/viral-hero/detail-images',
          icon: ZoomIn,
        },
      ],
    },
    {
      id: 'viral-design',
      title: t('Viral Design'),
      items: [
        {
          title: t('Fashion Design'),
          url: '/viral-design/fashion',
          icon: Scissors,
        },
        {
          title: t('Merchandise Design'),
          url: '/viral-design/merchandise',
          icon: Package,
        },
        {
          title: t('Food Design'),
          url: '/viral-design/food',
          icon: Utensils,
        },
        {
          title: t('Packaging Design'),
          url: '/viral-design/packaging',
          icon: Gift,
        },
      ],
    },
      {
        id: 'general',
        title: t('General'),
        items: [
          {
            title: t('Usage Logs'),
            url: '/usage-logs/common',
            icon: FileText,
          },
          {
            title: t('Task Logs'),
            url: '/usage-logs/task',
            activeUrls: ['/usage-logs/drawing'],
            configUrls: ['/usage-logs/drawing', '/usage-logs/task'],
            icon: ListTodo,
          },
        ],
      },
      {
        id: 'personal',
        title: t('Personal'),
        items: [
          { title: t('Asset Library'), url: '/director/assets', icon: Images },
          {
            title: t('Wallet'),
            url: '/wallet',
            icon: Wallet,
          },
          {
            title: t('Profile'),
            url: '/profile',
            icon: User,
          },
        ],
      },
      {
        id: 'admin',
        title: t('Admin'),
        items: [
          {
            title: t('Channels'),
            url: '/channels',
            icon: Radio,
            requiredRole: ROLE.ADMIN,
          },
          {
            title: t('Models'),
            url: '/models/metadata',
            icon: Box,
            requiredRole: ROLE.ADMIN,
          },
          {
            title: t('Users'),
            url: '/users',
            icon: Users,
            requiredRole: ROLE.AGENT,
          },
          {
            title: t('Subscriptions'),
            url: '/subscriptions',
            icon: CreditCard,
            requiredRole: ROLE.ADMIN,
          },
          {
            title: t('System Info'),
            url: '/system-info',
            icon: ServerCog,
            requiredRole: ROLE.SUPER_ADMIN,
          },
          {
            title: t('System Settings'),
            url: '/system-settings/site',
            activeUrls: ['/system-settings'],
            icon: Settings,
            requiredRole: ROLE.ADMIN,
          },
        ],
      },
    ],
  }
}
