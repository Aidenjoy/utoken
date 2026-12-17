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
import { t } from 'i18next'
import { toast } from 'sonner'

import {
  createDirectorAsset,
  uploadDirectorAsset,
} from '@/features/director/api'
import type { WorkbenchScene } from '@/features/director/types'
import { useAuthStore } from '@/stores/auth-store'

// 同一用户复用同一原图时不重复上传。只缓存摘要，不留存文件、URL 或模型输出。
const recent = new Set<string>()

/** 共享库沿用旧的前端成片登记，独立库由生成服务登记。入库失败不触发模型重试。 */
export async function saveWorkbenchImages({
  userId,
  scene,
  title,
  unified,
  inputs,
  results,
  onArchived,
}: {
  userId: number
  scene: WorkbenchScene
  title: string
  unified: boolean
  inputs: Set<string>
  results: string[]
  onArchived?: (ids: number[]) => void
}): Promise<void> {
  let saved = 0
  let failed = 0

  if (!unified) {
    const ids: number[] = []
    for (const [index, url] of results.entries()) {
      if (userId !== useAuthStore.getState().auth.user?.id) return
      try {
        let id: number | undefined
        if (url.startsWith('data:')) {
          const blob = await (await fetch(url)).blob()
          if (userId !== useAuthStore.getState().auth.user?.id) return
          const res = await uploadDirectorAsset({
            file: new File([blob], `${title}-${index + 1}.png`, {
              type: blob.type || 'image/png',
            }),
            scene,
            category: 'generated',
          })
          if (!res.success) throw new Error()
          id = res.data?.asset?.id
        } else {
          const res = await createDirectorAsset({
            url,
            scene,
            type: 'image',
            category: 'generated',
            name: title,
          })
          if (!res.success) throw new Error()
          id = res.data?.id
        }
        if (id) ids.push(id)
        saved++
      } catch {
        failed++
      }
    }
    if (userId !== useAuthStore.getState().auth.user?.id) return
    if (ids.length) onArchived?.(ids)
  }

  let index = 0
  for (const src of inputs) {
    if (userId !== useAuthStore.getState().auth.user?.id) return
    let key = ''
    try {
      const blob = await (await fetch(src)).blob()
      if (crypto.subtle) {
        const hash = await crypto.subtle.digest(
          'SHA-256',
          await blob.arrayBuffer()
        )
        key = `${unified}/${userId}/${[...new Uint8Array(hash)].join('.')}`
        if (recent.has(key)) continue
        if (recent.size >= 256) {
          recent.delete(recent.values().next().value ?? '')
        }
      }
      if (userId !== useAuthStore.getState().auth.user?.id) return
      if (key) recent.add(key)
      const extension = blob.type.match(/^image\/([a-z0-9]+)$/i)?.[1] ?? 'png'
      const res = await uploadDirectorAsset({
        file: new File([blob], `${title}-${++index}.${extension}`, {
          type: blob.type,
        }),
        scene,
        workbench: unified ? scene : undefined,
        category: 'upload',
      })
      if (!res.success) throw new Error()
      saved++
    } catch {
      if (key) recent.delete(key)
      failed++
    }
  }
  if (userId !== useAuthStore.getState().auth.user?.id) return
  if (saved) {
    toast.success(
      unified
        ? t('Saved {{count}} input images to the asset library', { count: saved })
        : t('Saved {{count}} images to the asset library', { count: saved })
    )
  }
  if (failed) toast.error(t('Operation failed'))
}
