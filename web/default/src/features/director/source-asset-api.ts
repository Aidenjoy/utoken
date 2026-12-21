import { isAxiosError } from 'axios'
import { t } from 'i18next'

import { api } from '@/lib/api'

// 原件与审核记录共用预览字段。管理 ID 按字符串传递，避免 JS 舍入 int64。
interface MediaAsset {
  id: string
  name: string
  source_url: string
  asset_type: 'Image' | 'Video' | 'Audio'
  status: string
  created_at: number
}

// 老库无稳定引用时，展示和复制使用 yun-<原件编号>。
export interface SourceAsset extends MediaAsset {
  ref_id?: string
  file_size: number
}

// 历史记录仍可管理，只有当前凭证下已审核通过的 asset_id 可用于视频。
export interface VirtualAsset extends MediaAsset {
  asset_id: string
  usable: boolean
}

// 历史桌面授权只能读写原件，查不到审核权限时不展示缓存副本或继续轮询。
export function reviewForbidden(error: unknown): boolean {
  return isAxiosError(error) && error.response?.status === 403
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
      '/pg/source-assets/upload?view=originals',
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

// 按原件查看审核记录或分页浏览方舟素材库，两处使用同一份展示字段。
export async function listVirtualAssets(
  params: { source_asset_id: string } | { start_idx: number },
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
    | { source_asset_id: string }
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

// 原件和渠道副本的管理 ID 可以相同，按记录类型选择各自的删除接口。
export async function deleteLibraryAsset(
  asset: SourceAsset | VirtualAsset
): Promise<void> {
  const path = 'asset_id' in asset ? '/pg/assets' : '/pg/source-assets'
  try {
    const { data } = await api.delete<{ success: boolean }>(
      `${path}/${asset.id}`,
      { skipErrorHandler: true, skipBusinessError: true }
    )
    if (data?.success === true) return
  } catch (error) {
    if (isAxiosError(error) && error.response?.status === 409) {
      throw new Error(
        t('This asset is still in use. Remove its references first.')
      )
    }
  }
  throw new Error(t('Operation failed'))
}
