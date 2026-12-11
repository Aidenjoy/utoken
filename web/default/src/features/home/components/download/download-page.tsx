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
import { Link } from '@tanstack/react-router'
import { useEffect } from 'react'

import { useAuthStore } from '@/stores/auth-store'

import { PlatformCard } from './platform-card'
import {
  DOWNLOAD_TARGETS,
  type DownloadTargetKey,
  isUsableDownloadUrl,
} from './platforms'
import { useDetectedTarget } from './use-detected-target'
import { useDownloadConfig } from './use-download-config'

const BRAND_NAME = '友药柜画布'
const BRAND_LOGO = '/icon.png'
const BRAND_FAVICON = '/icon.png?v=2'
const SITE_TITLE = `${BRAND_NAME} · 客户端下载`
const SITE_DESCRIPTION =
  '友药柜画布桌面客户端下载：支持 Windows（x64）、macOS（Apple 芯片）与 macOS（Intel），选择对应平台安装包即可开始使用。'

const TARGET_LABELS: Record<DownloadTargetKey, string> = {
  'windows-x64': 'Windows（x64）',
  'macos-arm64': 'macOS（Apple 芯片）',
  'macos-x64': 'macOS（Intel）',
}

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

/** 下载页进入时设置独立的标题、图标和分享信息。 */
function usePageMetadata() {
  useEffect(() => {
    const previousTitle = document.title
    const favicons = document.head.querySelectorAll<HTMLLinkElement>(
      'link[rel~="icon"]'
    )
    const previousFavicons = Array.from(favicons, (link) => ({
      link,
      href: link.href,
    }))
    document.title = SITE_TITLE
    favicons.forEach((link) => {
      link.href = BRAND_FAVICON
    })
    const cleanups = [
      upsertMeta('meta[name="title"]', 'name', 'title', SITE_TITLE),
      upsertMeta(
        'meta[name="description"]',
        'name',
        'description',
        SITE_DESCRIPTION
      ),
      upsertMeta('meta[property="og:title"]', 'property', 'og:title', BRAND_NAME),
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
        BRAND_LOGO
      ),
      upsertMeta('meta[name="theme-color"]', 'name', 'theme-color', '#EC662A'),
    ]
    return () => {
      document.title = previousTitle
      previousFavicons.forEach(({ link, href }) => {
        link.href = href
      })
      cleanups.forEach((cleanup) => cleanup())
    }
  }, [])
}

/** 顶部极简导航：品牌标 + 名称 + 登录入口。 */
function BrandHeader() {
  const { auth } = useAuthStore()

  return (
    <header className='border-border/60 bg-background/80 sticky top-0 z-10 border-b backdrop-blur'>
      <div className='mx-auto flex h-16 max-w-5xl items-center gap-3 px-5'>
        <img
          src={BRAND_LOGO}
          alt={`${BRAND_NAME} 标志`}
          width={236}
          height={86}
          className='h-8 w-auto'
        />
        <span className='text-[15px] font-semibold tracking-tight'>
          {BRAND_NAME}
        </span>
        <div className='ml-auto flex items-center gap-3'>
          <span className='text-muted-foreground hidden text-xs sm:inline'>
            桌面客户端下载
          </span>
          {auth.user ? (
            <Link
              to='/canvas'
              className='inline-flex h-9 items-center justify-center rounded-lg bg-[#EC662A] px-4 text-sm font-medium text-white transition-colors hover:bg-[#d95a22]'
            >
              进入工作台
            </Link>
          ) : (
            <Link
              to='/login'
              className='border-border hover:bg-muted inline-flex h-9 items-center justify-center rounded-lg border px-4 text-sm font-medium transition-colors'
            >
              登录
            </Link>
          )}
        </div>
      </div>
    </header>
  )
}

/** 主下载区：定位语 + 当前系统推荐按钮。 */
function HeroSection(props: {
  detected: DownloadTargetKey | null
  isSettled: boolean
  version?: string
  size?: string
  downloadUrl?: string
}) {
  const { detected, isSettled, version, size, downloadUrl } = props
  const hasUrl = isUsableDownloadUrl(downloadUrl)
  const hint = detected
    ? `已识别你的系统：${TARGET_LABELS[detected]}`
    : '未识别到系统类型，请从下方卡片手动选择'

  return (
    <section className='mx-auto max-w-5xl px-5 pt-16 pb-10 text-center sm:pt-24'>
      <img
        src={BRAND_LOGO}
        alt={`${BRAND_NAME} 图标`}
        width={236}
        height={86}
        className='mx-auto h-auto w-48 sm:w-[236px]'
      />
      <h1 className='mt-7 text-3xl font-semibold tracking-tight sm:text-4xl'>
        {BRAND_NAME}
      </h1>
      <p className='text-muted-foreground mx-auto mt-3 max-w-xl text-[15px] leading-relaxed'>
        装在桌面上的智能画布：药品陈列、物料设计与出图，一次装好即可使用。
      </p>

      <div className='mt-8 flex flex-col items-center gap-3'>
        {hasUrl ? (
          <a
            href={downloadUrl}
            download
            rel='noopener noreferrer'
            className='inline-flex h-12 items-center justify-center rounded-xl bg-[#EC662A] px-7 text-[15px] font-medium text-white transition-colors hover:bg-[#d95a22]'
          >
            下载 {detected ? TARGET_LABELS[detected] : '安装包'}
            {version ? ` · v${version}` : ''}
          </a>
        ) : detected ? (
          <button
            type='button'
            disabled
            className='bg-muted text-muted-foreground inline-flex h-12 cursor-not-allowed items-center justify-center rounded-xl px-7 text-[15px] font-medium'
          >
            {isSettled
              ? `${TARGET_LABELS[detected]} 暂未发布`
              : '正在读取安装包'}
          </button>
        ) : (
          <a
            href='#downloads'
            className='inline-flex h-12 items-center justify-center rounded-xl bg-[#EC662A] px-7 text-[15px] font-medium text-white transition-colors hover:bg-[#d95a22]'
          >
            选择适合你的版本
          </a>
        )}
        <p className='text-muted-foreground text-xs'>
          {hint}
          {size ? ` · 安装包 ${size}` : ''}
        </p>
      </div>
    </section>
  )
}

/** 全平台下载卡片 + 安装提示 + 版权。 */
export function DownloadPage() {
  usePageMetadata()
  const detected = useDetectedTarget()
  const { byKey, isSettled } = useDownloadConfig()
  const detectedEntry = detected ? byKey[detected] : undefined

  return (
    <div className='bg-background text-foreground flex min-h-svh flex-col'>
      <BrandHeader />
      <main className='flex-1'>
        <HeroSection
          detected={detected}
          isSettled={isSettled}
          version={detectedEntry?.version}
          size={detectedEntry?.size}
          downloadUrl={detectedEntry?.url}
        />

        <section id='downloads' className='mx-auto max-w-5xl scroll-mt-20 px-5'>
          <div className='mb-4 flex items-baseline justify-between'>
            <h2 className='text-base font-semibold tracking-tight'>全部平台</h2>
            <span className='text-muted-foreground text-xs'>
              点击卡片按钮直接下载
            </span>
          </div>
          <div className='grid gap-4 sm:grid-cols-2 lg:grid-cols-3'>
            {DOWNLOAD_TARGETS.map((target) => (
              <PlatformCard
                key={target.key}
                target={target}
                entry={byKey[target.key]}
                recommended={detected === target.key}
                isSettled={isSettled}
              />
            ))}
          </div>
        </section>

        <section className='text-muted-foreground mx-auto mt-12 max-w-5xl space-y-2 px-5 text-xs leading-relaxed'>
          <p>
            Windows：首次运行若出现 SmartScreen
            提示，点击「更多信息 → 仍要运行」即可。
          </p>
          <p>
            macOS：首次打开若提示无法验证开发者，请在「系统设置 →
            隐私与安全性」中允许本次打开。
          </p>
        </section>
      </main>

      <footer className='border-border/60 mt-16 border-t'>
        <div className='mx-auto flex max-w-5xl flex-col gap-2 px-5 py-8 text-xs sm:flex-row sm:items-center sm:justify-between'>
          <p className='text-muted-foreground'>
            Copyright © 北京博研盛科科技有限公司
          </p>
          <p className='text-muted-foreground'>{BRAND_NAME} 桌面客户端</p>
        </div>
      </footer>
    </div>
  )
}
