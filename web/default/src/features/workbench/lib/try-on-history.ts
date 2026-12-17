import { z } from 'zod'

import { getDirectorAssets } from '@/features/director/api'
import { api } from '@/lib/api'
import { displayAssetUrl } from '@/lib/asset-url'

import { TRY_ON_COUNTS, TRY_ON_RATIOS, TRY_ON_SIZES } from '../constants'

/** 按用户保存本标签页的结果索引和非敏感输出参数，不保存图片、链接或模型凭证。 */
const historySchema = z.object({
  batch: z.string().max(64),
  size: z.string().refine((size) => TRY_ON_SIZES.some((n) => n === size)),
  ratio: z
    .string()
    .refine((ratio) => TRY_ON_RATIOS.some((r) => r.value === ratio)),
  count: z.number().refine((count) => TRY_ON_COUNTS.some((n) => n === count)),
  orders: z
    .array(z.string().regex(/^[1-9]\d{0,18}$/))
    .max(TRY_ON_COUNTS.length),
  assets: z.array(z.number().int().positive()).max(TRY_ON_COUNTS.length),
})
export type TryOnHistory = z.infer<typeof historySchema>

/** null 表示主动清空，undefined 表示没有本地索引，允许从旧版素材库读取。 */
export function readTryOnHistory(
  userId: number
): TryOnHistory | null | undefined {
  if (!userId) return null
  try {
    const raw = sessionStorage.getItem(`workbench:free-try-on:${userId}`)
    if (raw === null) return undefined
    return historySchema.nullable().parse(JSON.parse(raw))
  } catch {
    return null
  }
}

/** 快照为可选功能，存储不可用时仍然可以正常创作。 */
export function saveTryOnHistory(userId: number, history: TryOnHistory | null) {
  if (!userId) return
  try {
    sessionStorage.setItem(
      `workbench:free-try-on:${userId}`,
      JSON.stringify(history)
    )
  } catch {
    // Private browsing can disable session storage.
  }
}

type SettledImage = {
  ID: string
  Status: string
  Business: string
  Results: string[] | null
}

/** 恢复只读本人订单或成片，绝不重发模型请求或再次登记素材。 */
export async function loadTryOnResults(
  userId: number,
  history: TryOnHistory | null | undefined,
  names: string[],
  signal: AbortSignal
): Promise<string[]> {
  if (!userId || history === null) return []
  if (history?.orders.length) {
    const urls = await Promise.all(
      history.orders.map(async (id) => {
        const { data } = await api.get<{
          success: boolean
          data?: { Rows: SettledImage[] }
        }>('/api/billing/orders', { params: { id, user: userId }, signal })
        const order = data.data?.Rows?.[0]
        if (
          !data.success ||
          order?.ID !== id ||
          order.Status !== 'settled' ||
          order.Business !== 'workbench'
        ) {
          return ''
        }
        return order.Results?.[0] ?? ''
      })
    )
    return urls.filter(Boolean).map(displayAssetUrl)
  }

  // 多种换衣页面共用同一场景。新版优先按归档编号选择，旧版只取名称匹配的最新单张。
  const response = await getDirectorAssets({
    scene: 'try-on',
    type: 'image',
    category: 'generated',
    p: 1,
    page_size: 100,
  })
  const assets =
    response.data?.list?.filter(
      (asset) =>
        asset.userId === userId &&
        asset.scene === 'try-on' &&
        asset.category === 'generated' &&
        asset.type === 'image' &&
        asset.url &&
        (/^https?:\/\//i.test(asset.url) ||
          displayAssetUrl(asset.url) !== asset.url)
    ) ?? []
  if (history?.assets.length) {
    return history.assets.flatMap((id) => {
      const asset = assets.find((item) => item.id === id)
      return asset ? [displayAssetUrl(asset.url)] : []
    })
  }
  const latest = assets.find((item) =>
    names.includes(item.name.replace(/-\d+$/, ''))
  )
  return latest ? [displayAssetUrl(latest.url)] : []
}
