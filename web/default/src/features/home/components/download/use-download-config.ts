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
import { useEffect, useState } from 'react'

import {
  DEFAULT_DOWNLOAD_ENTRIES,
  type DownloadEntry,
  type DownloadTargetKey,
  DOWNLOAD_TARGETS,
  isUsableDownloadUrl,
} from './platforms'

const CONFIG_URL = '/downloads.json'
const TARGET_KEYS = new Set<string>(DOWNLOAD_TARGETS.map((target) => target.key))

export type DownloadConfig = {
  /** 已填入有效链接的平台配置，按平台键索引 */
  byKey: Partial<Record<DownloadTargetKey, DownloadEntry>>
  /** 配置是否已读取结束（失败也视为结束） */
  isSettled: boolean
}

function normalizeEntries(raw: unknown): DownloadEntry[] {
  if (!Array.isArray(raw)) return []
  const entries: DownloadEntry[] = []
  for (const item of raw) {
    if (!item || typeof item !== 'object') continue
    const record = item as Record<string, unknown>
    const key = typeof record.key === 'string' ? record.key : ''
    if (!TARGET_KEYS.has(key)) continue
    const url = typeof record.url === 'string' ? record.url.trim() : ''
    entries.push({
      key: key as DownloadTargetKey,
      version: typeof record.version === 'string' ? record.version.trim() : '',
      size: typeof record.size === 'string' ? record.size.trim() : '',
      updatedAt:
        typeof record.updatedAt === 'string' ? record.updatedAt.trim() : '',
      // 无效链接一律当作未发布，保证页面不会出现点不动的下载按钮。
      url: isUsableDownloadUrl(url) ? url : '',
    })
  }
  return entries
}

/**
 * 读取官网静态下载配置 /downloads.json。
 *
 * 纯静态驱动：不请求任何后台接口；文件缺失或内容异常时退回内联兜底配置，
 * 页面只把对应平台置灰为「暂未发布」，不报错、不弹窗。
 */
export function useDownloadConfig(): DownloadConfig {
  const [byKey, setByKey] = useState<
    Partial<Record<DownloadTargetKey, DownloadEntry>>
  >({})
  const [isSettled, setIsSettled] = useState(false)

  useEffect(() => {
    let active = true
    const apply = (entries: readonly DownloadEntry[]) => {
      const next: Partial<Record<DownloadTargetKey, DownloadEntry>> = {}
      for (const entry of entries) {
        next[entry.key] = entry
      }
      setByKey(next)
    }

    fetch(CONFIG_URL, { cache: 'no-store' })
      .then((response) => {
        if (!response.ok) throw new Error('download config unavailable')
        return response.json() as Promise<unknown>
      })
      .then((payload) => {
        if (!active) return
        const rawItems =
          payload && typeof payload === 'object' && 'items' in payload
            ? (payload as { items: unknown }).items
            : payload
        const entries = normalizeEntries(rawItems)
        apply(entries.length > 0 ? entries : DEFAULT_DOWNLOAD_ENTRIES)
      })
      .catch(() => {
        if (!active) return
        apply(DEFAULT_DOWNLOAD_ENTRIES)
      })
      .finally(() => {
        if (active) setIsSettled(true)
      })

    return () => {
      active = false
    }
  }, [])

  return { byKey, isSettled }
}
