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
import type { ComponentType } from 'react'

import {
  CanvasIcon,
  CreativeDesignIcon,
  ModelTryOnIcon,
  ProductHeroIcon,
  VideoFactoryIcon,
} from './icons'

export type NavLink = { id: string; label: string }

/** 导航全部使用页面内真实区块锚点，不新增业务路由。 */
export const NAV_LINKS: readonly NavLink[] = [
  { id: 'top', label: '' },
  { id: 'canvas', label: 'Smart canvas' },
  { id: 'video', label: 'Video Factory' },
  { id: 'tryon', label: 'AI images' },
  { id: 'downloads', label: 'Desktop downloads' },
]

export const HERO = {
  badge: 'Multimodal AI creation platform',
  titleAccent: 'Give your ideas',
  titleGradient: 'room to grow',
  lead: 'AI images · AI video · One creative canvas',
  body: 'Bring ideas, assets, models and team workflows together on one canvas. Create high-quality images and videos for e-commerce, marketing and content creation.',
  visual: '/youhua/hero/hero-canvas.webp',
} as const

export type Feature = {
  id: string
  title: string
  description: string
  bullets: readonly string[]
  image: string
  /** 素材原始尺寸，用于预留版位、避免懒加载跳动 */
  width: number
  height: number
  alt: string
  Icon: ComponentType<{ className?: string }>
}

/** 五个功能区：顺序、文案与配图均对齐设计稿。 */
export const FEATURES: readonly Feature[] = [
  {
    id: 'canvas',
    title: 'Infinite AI canvas',
    description: 'Keep ideas, assets, models and workflows on a single canvas',
    bullets: [
      'Node-based workflows',
      'Arrange assets across multiple models',
      'Combine images and video freely',
      'Work at your own pace with flexible tools',
    ],
    image: '/youhua/sections/infinite-canvas.webp',
    width: 586,
    height: 150,
    alt: 'Infinite canvas with nodes that turn a reference image into images and video',
    Icon: CanvasIcon,
  },
  {
    id: 'video',
    title: 'AI video factory',
    description: 'Take short videos and dramas from idea to final cut',
    bullets: [
      'Create short dramas and narrative videos',
      'Plan storyboards and shots',
      'Generate and composite video',
      'Manage assets across scenes',
    ],
    image: '/youhua/sections/video-factory.webp',
    width: 577,
    height: 158,
    alt: 'AI video factory with a cover, storyboard and timeline',
    Icon: VideoFactoryIcon,
  },
  {
    id: 'tryon',
    title: 'AI model styling',
    description:
      'Show clothing on virtual models and create outfit photos quickly',
    bullets: [
      'Show individual items and coordinated outfits',
      'Generate images with different models and styles',
      'Show how clothes fit naturally',
      'For e-commerce and content marketing',
    ],
    image: '/youhua/sections/model-try-on.webp',
    width: 606,
    height: 151,
    alt: 'Examples of virtual models wearing different outfits',
    Icon: ModelTryOnIcon,
  },
  {
    id: 'product',
    title: 'AI product photography',
    description: 'Quickly generate polished product images and matching sets',
    bullets: [
      'Generate cover images and product details',
      'Show products from different angles and in different settings',
      'Highlight product features visually',
      'Make product images stand out',
    ],
    image: '/youhua/sections/product-hero.webp',
    width: 607,
    height: 139,
    alt: 'Examples of AI product images for perfume and other goods',
    Icon: ProductHeroIcon,
  },
  {
    id: 'design',
    title: 'AI creative design',
    description: 'Design apparel, products, packaging and food presentations',
    bullets: [
      'Design clothing and generate style variations',
      'Design and render product concepts',
      'Adapt packaging designs across formats',
      'Style food and compose scenes',
    ],
    image: '/youhua/sections/creative-design.webp',
    width: 604,
    height: 140,
    alt: 'AI design examples for clothing, headphones, packaging and food',
    Icon: CreativeDesignIcon,
  },
]

export const DOWNLOAD_SECTION = {
  title: 'Download {{name}} for desktop',
  subtitle:
    'PLAVO is the desktop app for Yundashi Canvas. You can download it without signing in. Online creation requires an account.',
} as const

export const INSTALL_TIPS: readonly string[] = [
  'Windows requires a 64-bit version of Windows 10 or 11.',
  'On macOS, select the installer for Apple Silicon or Intel.',
]
