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
/**
 * 客户端下载页的平台定义与静态配置结构。
 *
 * 安装包信息集中在 web/default/public/downloads.json（部署后为站点根 /downloads.json），
 * 使用内嵌部署时需要发布包含新配置的版本。
 */
export type DownloadTargetKey = 'windows-x64' | 'macos-arm64' | 'macos-x64'

export type DownloadTarget = {
  key: DownloadTargetKey
  /** 卡片标题 */
  title: string
  /** 卡片副标题，说明适用机型 */
  subtitle: string
  /** 安装包格式提示 */
  format: string
}

export const DOWNLOAD_TARGETS: readonly DownloadTarget[] = [
  {
    key: 'windows-x64',
    title: 'Windows (x64)',
    subtitle: 'Windows 10 / 11 64-bit',
    format: 'EXE installer',
  },
  {
    key: 'macos-arm64',
    title: 'macOS (Apple silicon)',
    subtitle: 'Apple Silicon (M series)',
    format: 'DMG installer',
  },
  {
    key: 'macos-x64',
    title: 'macOS (Intel)',
    subtitle: 'Intel-based Macs',
    format: 'DMG installer',
  },
]

/** 单个平台的下载配置，对应 downloads.json 中 items 的一项。 */
export type DownloadEntry = {
  key: DownloadTargetKey
  version?: string
  size?: string
  updatedAt?: string
  /** 安装包直链或站点内相对路径；为空表示暂未发布 */
  url?: string
}

/**
 * 内联兜底配置：downloads.json 缺失或格式异常时使用。
 * 全部留空，页面只会把按钮置灰为「暂未发布」。
 */
export const DEFAULT_DOWNLOAD_ENTRIES: readonly DownloadEntry[] = [
  { key: 'windows-x64', version: '', size: '', updatedAt: '', url: '' },
  { key: 'macos-arm64', version: '', size: '', updatedAt: '', url: '' },
  { key: 'macos-x64', version: '', size: '', updatedAt: '', url: '' },
]

/** 只接受绝对 HTTP(S) 直链或站点内绝对路径，避免渲染出无效链接。 */
export function isUsableDownloadUrl(value: string | undefined | null): boolean {
  if (!value) return false
  const url = value.trim()
  if (!url || /[\\\s]/.test(url)) return false
  if (url.startsWith('/') && !url.startsWith('//')) return true
  try {
    const parsed = new URL(url)
    return (
      !parsed.username &&
      !parsed.password &&
      (parsed.protocol === 'http:' || parsed.protocol === 'https:')
    )
  } catch {
    return false
  }
}
