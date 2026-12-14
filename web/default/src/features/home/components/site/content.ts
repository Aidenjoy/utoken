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

/** 官网品牌信息：Logo 复用项目原有 /icon.png，产品名统一为「友画」。 */
export const BRAND = {
  name: '友画',
  logo: '/icon.png',
  tagline: 'AI 多模态创作画布',
} as const

export type NavLink = { id: string; label: string }

/** 导航全部使用页面内真实区块锚点，不新增业务路由。 */
export const NAV_LINKS: readonly NavLink[] = [
  { id: 'top', label: '友画' },
  { id: 'canvas', label: '智能画布' },
  { id: 'video', label: '视频工厂' },
  { id: 'tryon', label: 'AI 图片' },
  { id: 'downloads', label: '客户端下载' },
]

export const HERO = {
  badge: 'AI 多模态创作平台',
  titleLine: '友画',
  titleAccent: '让创意，',
  titleGradient: '自由生长',
  lead: 'AI 图片 · AI 视频 · 一站式创作画布',
  body: '面向电商、营销与内容创作者的 AI 创作平台，将灵感、素材、模型与协作流程整合在统一智能画布上，高效生成高质量的图片与视频内容。',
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
    title: '智能无限画布',
    description: '把灵感、素材、模型和工作流放在一张画布上',
    bullets: [
      '节点式创作流程',
      '多模型素材编排',
      '图片与视频自由组合',
      '灵活、高效的创作体验',
    ],
    image: '/youhua/sections/infinite-canvas.webp',
    width: 586,
    height: 150,
    alt: '智能无限画布：参考图经节点生成图片与视频',
    Icon: CanvasIcon,
  },
  {
    id: 'video',
    title: 'AI 视频工厂',
    description: '从创意到成片，高效的短视频 / 短剧创作',
    bullets: [
      '短剧与剧情视频创作',
      '分镜与镜头设计',
      '视频内容生成与合成',
      '多场景素材管理',
    ],
    image: '/youhua/sections/video-factory.webp',
    width: 577,
    height: 158,
    alt: 'AI 视频工厂：封面、分镜与时间轴',
    Icon: VideoFactoryIcon,
  },
  {
    id: 'tryon',
    title: 'AI 模特穿搭',
    description: '虚拟模特与服装展示，高效生成穿搭内容',
    bullets: [
      '单品试穿与搭配展示',
      '多模特多风格生成',
      '服装上身效果自然',
      '适用于电商与内容营销',
    ],
    image: '/youhua/sections/model-try-on.webp',
    width: 606,
    height: 151,
    alt: 'AI 模特穿搭：虚拟模特服装上身效果案例',
    Icon: ModelTryOnIcon,
  },
  {
    id: 'product',
    title: 'AI 爆款主图',
    description: '快速生成高品质的商品主图与套图',
    bullets: [
      '电商主图 / 详情图生成',
      '多角度 / 多场景展示',
      '商品卖点视觉设计',
      '提升商品视觉表现力',
    ],
    image: '/youhua/sections/product-hero.webp',
    width: 607,
    height: 139,
    alt: 'AI 爆款主图：香水等商品主图案例',
    Icon: ProductHeroIcon,
  },
  {
    id: 'design',
    title: 'AI 爆款设计',
    description: '覆盖服装、产品、包装、美食等创意设计',
    bullets: [
      '服装设计与款式生成',
      '产品设计与创意渲染',
      '包装设计与视觉延展',
      '美食设计与场景合成',
    ],
    image: '/youhua/sections/creative-design.webp',
    width: 604,
    height: 140,
    alt: 'AI 爆款设计：服装、耳机、包装与美食案例',
    Icon: CreativeDesignIcon,
  },
]

export const DOWNLOAD_SECTION = {
  title: '下载友画客户端',
  subtitle: '在你的设备上，获得更流畅、更稳定的创作体验',
} as const

export const INSTALL_TIPS: readonly string[] = [
  'Windows：首次运行若出现 SmartScreen 提示，点击「更多信息 → 仍要运行」即可。',
  'macOS：首次打开若提示无法验证开发者，请在「系统设置 → 隐私与安全性」中允许本次打开。',
]

/**
 * 页脚备案与版权信息：企业主体、ICP 备案、药品医疗器械备案、公安备案。
 * 按行分组，宽屏两行、窄屏自动折行，避免四段信息挤成一整行。
 */
export const LEGAL_NOTICE: readonly (readonly string[])[] = [
  [
    '北京博研盛科科技有限公司 京ICP备20014826号-2',
    'Copyright © 2023 北京博研盛科科技有限公司 版权所有',
  ],
  [
    '药品医疗器械网络信息服务备案：(京)网药械信息备字（2023）第00228号',
    '京公网安备11010502054533',
  ],
]
