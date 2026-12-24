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
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'

import {
  type DownloadEntry,
  type DownloadTargetKey,
  DOWNLOAD_TARGETS,
  isUsableDownloadUrl,
} from './platforms'

const CONFIG_URL = '/api/downloads'
const TARGET_KEYS = new Set<string>(
  DOWNLOAD_TARGETS.map((target) => target.key)
)

export type DownloadConfig = {
  /** 接口实时返回的可用平台列表 */
  items: DownloadEntry[]
  /** 按平台键索引的实时下载配置 */
  byKey: Partial<Record<DownloadTargetKey, DownloadEntry>>
  /** 是否正在请求实时版本接口 */
  loading: boolean
  /** 接口请求失败时的错误信息；成功时为 null */
  error: string | null
  /** 强制刷新实时版本（携带 ?refresh=1 跳过服务端短缓存） */
  reload: () => void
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
    if (!isUsableDownloadUrl(url)) continue
    entries.push({
      key: key as DownloadTargetKey,
      version: typeof record.version === 'string' ? record.version.trim() : '',
      size: typeof record.size === 'string' ? record.size.trim() : '',
      updatedAt:
        typeof record.updatedAt === 'string' ? record.updatedAt.trim() : '',
      url,
    })
  }
  return entries
}

/**
 * 实时读取后端公开接口 /api/downloads，无任何静态兜底。
 */
export function useDownloadConfig(): DownloadConfig {
  const [items, setItems] = useState<DownloadEntry[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const abortRef = useRef<AbortController | null>(null)

  const load = useCallback((refresh: boolean) => {
    abortRef.current?.abort()
    const controller = new AbortController()
    abortRef.current = controller
    const { signal } = controller

    setLoading(true)
    setError(null)

    const url = refresh ? `${CONFIG_URL}?refresh=1` : CONFIG_URL
    fetch(url, { cache: 'no-store', signal })
      .then(async (response) => {
        if (!response.ok) {
          throw new Error(`HTTP ${response.status}`)
        }
        return (await response.json()) as unknown
      })
      .then((payload) => {
        if (signal.aborted) return
        const rawItems =
          payload && typeof payload === 'object' && 'items' in payload
            ? (payload as { items: unknown }).items
            : payload
        setItems(normalizeEntries(rawItems))
        setLoading(false)
      })
      .catch((err: unknown) => {
        if (signal.aborted) return
        setItems([])
        setError(
          err instanceof Error && err.message
            ? err.message
            : '暂时无法获取最新版本信息'
        )
        setLoading(false)
      })
  }, [])

  useEffect(() => {
    load(false)
    return () => abortRef.current?.abort()
  }, [load])

  const reload = useCallback(() => {
    load(true)
  }, [load])

  const byKey = useMemo(() => {
    const map: Partial<Record<DownloadTargetKey, DownloadEntry>> = {}
    for (const entry of items) {
      map[entry.key] = entry
    }
    return map
  }, [items])

  return { items, byKey, loading, error, reload }
}
