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
  Camera,
  Clapperboard,
  FileText,
  Gift,
  Image as ImageIcon,
  Images,
  Layers,
  Megaphone,
  Package,
  Scissors,
  ServerCog,
  Settings2,
  Shirt,
  ShoppingCart,
  UserRound,
  Users,
  Utensils,
  Workflow,
  ZoomIn,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'

import type { SidebarData } from '@/components/layout/types'

/**
 * 纯创作平台侧边栏：只包含四大业务（视频工厂、模特穿搭、爆款主图、爆款设计）
 * 与账户设置，不含任何钱包、额度、渠道、Token 或中转站后台入口。
 */
export function useSidebarData(): SidebarData {
  const { t } = useTranslation()

  const navGroups: SidebarData['navGroups'] = [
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
      id: 'account',
      title: t('Account'),
      items: [
        {
          title: t('Model Services'),
          url: '/model-services',
          icon: ServerCog,
        },
        {
          title: t('Asset Library'),
          url: '/director/assets',
          icon: Images,
        },
      ],
    },
  ]

  return { navGroups }
}
