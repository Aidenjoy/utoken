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
import { useEffect } from 'react'

import { BRAND } from '../site/content'
import { DownloadSection } from '../site/download-section'
import { FeatureList } from '../site/feature-list'
import { Hero } from '../site/hero'
import { SiteFooter } from '../site/site-footer'
import { SiteHeader } from '../site/site-header'
import { useDetectedTarget } from './use-detected-target'
import { useDownloadConfig } from './use-download-config'

import '../site/long-page.css'

const SITE_TITLE = `${BRAND.name} · ${BRAND.tagline}`
const SITE_DESCRIPTION =
  '友画是面向电商、营销与内容创作者的 AI 多模态创作平台：智能无限画布、AI 视频工厂、AI 模特穿搭、AI 爆款主图与 AI 爆款设计，并支持 Windows 与 macOS 桌面客户端下载。'

function upsertMeta(
  selector: string,
  attribute: 'name' | 'property',
  key: string,
  content: string
) {
  let element = document.head.querySelector<HTMLMetaElement>(selector)
  if (!element) {
    element = document.createElement('meta')
    element.setAttribute(attribute, key)
    document.head.appendChild(element)
  }
  element.setAttribute('content', content)
  return () => {
    element?.remove()
  }
}

/** 长页面进入时设置独立的标题和分享信息。 */
function usePageMetadata() {
  useEffect(() => {
    const previousTitle = document.title
    document.title = SITE_TITLE
    const cleanups = [
      upsertMeta('meta[name="title"]', 'name', 'title', SITE_TITLE),
      upsertMeta(
        'meta[name="description"]',
        'name',
        'description',
        SITE_DESCRIPTION
      ),
      upsertMeta(
        'meta[property="og:title"]',
        'property',
        'og:title',
        SITE_TITLE
      ),
      upsertMeta(
        'meta[property="og:description"]',
        'property',
        'og:description',
        SITE_DESCRIPTION
      ),
      upsertMeta('meta[property="og:type"]', 'property', 'og:type', 'website'),
      upsertMeta(
        'meta[property="og:image"]',
        'property',
        'og:image',
        BRAND.logo
      ),
      upsertMeta('meta[name="theme-color"]', 'name', 'theme-color', '#0b0f20'),
    ]
    return () => {
      document.title = previousTitle
      cleanups.forEach((cleanup) => cleanup())
    }
  }, [])
}

/**
 * 友画官网长页面。
 *
 * 安装包信息仍来自站点根目录的 /downloads.json，不请求任何后台接口；
 * 登录态仅用于决定工作台入口指向，不改变既有业务路由。
 */
export function DownloadPage() {
  usePageMetadata()
  const detected = useDetectedTarget()
  const { byKey, isSettled } = useDownloadConfig()
  const detectedEntry = detected ? byKey[detected] : undefined

  return (
    <div className='yh-site'>
      <SiteHeader />
      <main>
        <Hero
          detected={detected}
          isSettled={isSettled}
          version={detectedEntry?.version}
          size={detectedEntry?.size}
          downloadUrl={detectedEntry?.url}
        />
        <FeatureList />
        <DownloadSection
          byKey={byKey}
          isSettled={isSettled}
          detected={detected}
        />
      </main>
      <SiteFooter />
    </div>
  )
}
