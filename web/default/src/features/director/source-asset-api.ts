import { isAxiosError } from 'axios'
import { t } from 'i18next'

import { api } from '@/lib/api'

// 原件状态和虚拟素材审核结果独立，两个列表共用预览字段。
interface MediaAsset {
  id: number
  name: string
  source_url: string
  asset_type: 'Image' | 'Video' | 'Audio'
  status: string
  created_at: number
}

export interface SourceAsset extends MediaAsset {
  ref_id: string
  file_size: number
}

// id 仅用于管理记录，审核通过后使用 asset_id 引用虚拟素材。
export interface VirtualAsset extends MediaAsset {
  asset_id: string
}

// 普通上传只保存原件；虚拟真人送审复用返回的原件 ID。
export async function uploadSourceAsset(
  file: File,
  name?: string
): Promise<SourceAsset> {
  const body = new FormData()
  body.append('file', file, file.name.replaceAll(/[?#%]/g, '_'))
  body.append('name', name?.trim() || file.name)
  const media = file.type.split('/')[0]
  if (media === 'image') body.append('asset_type', 'Image')
  if (media === 'video') body.append('asset_type', 'Video')
  if (media === 'audio') body.append('asset_type', 'Audio')
  try {
    const { data } = await api.post<SourceAsset>(
      '/pg/source-assets/upload',
      body,
      { skipErrorHandler: true, skipBusinessError: true }
    )
    if (data?.id) return data
  } catch {
    // 存储服务的原始错误不直接展示给用户。
    throw new Error(t('Upload failed'))
  }
  throw new Error(t('Upload failed'))
}

// 按原件查看审核记录或分页浏览虚拟真人库，两处使用同一份展示字段。
export async function listVirtualAssets(
  params: { source_asset_id: number } | { start_idx: number },
  signal: AbortSignal
) {
  const { data } = await api.get<{
    assets: VirtualAsset[]
    already_submitted?: boolean
  }>('/pg/virtual-assets', {
    params,
    signal,
    skipErrorHandler: true,
    skipBusinessError: true,
    disableDuplicate: true,
  })
  if (!Array.isArray(data?.assets)) {
    throw new Error(t('Failed to load assets'))
  }
  return data
}

// 同一接口负责原件与链接送审。只显示本地翻译的错误，不透传服务端内部信息。
export async function submitForReview(
  input:
    | { source_asset_id: number }
    | {
        url: string
        asset_type: SourceAsset['asset_type']
        name: string
      }
): Promise<void> {
  try {
    const { data } = await api.post<{ asset_id: string; status: string }>(
      '/pg/virtual-assets',
      input,
      { skipErrorHandler: true, skipBusinessError: true }
    )
    if (
      data?.asset_id &&
      (data.status === 'pending' || data.status === 'active')
    ) {
      return
    }
  } catch (error) {
    if (
      isAxiosError(error) &&
      error.response?.data?.error?.type === 'review_unavailable'
    ) {
      throw new Error(
        t('Review is unavailable. Please contact an administrator.')
      )
    }
  }
  throw new Error(t('Failed to submit for review. Please try again.'))
}

// 虚拟素材使用管理记录 ID 删除，保留原件。
export async function deleteVirtualAsset(id: number) {
  const { data } = await api.delete<{ success: boolean }>(`/pg/assets/${id}`, {
    skipErrorHandler: true,
    skipBusinessError: true,
  })
  if (data?.success !== true) throw new Error(t('Operation failed'))
}
