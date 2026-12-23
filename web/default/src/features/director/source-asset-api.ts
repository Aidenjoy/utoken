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

// 同一原件在各渠道分别审核。channel_id 为 0 表示旧记录没有可确认的渠道。
export interface VirtualAsset extends MediaAsset {
  asset_id: string
  channel_id: number
  usable: boolean
}

// 只展示审核接口提供的纯文本提示，不把异常响应体或序列化的上游错误带到页面。
function reviewMessage(value: unknown): string {
  const message = typeof value === 'string' ? value.trim() : ''
  return /^[{[<]/.test(message) ? '' : message
}

// 读取站内审核接口的错误提示。无有效文案时由调用方按操作提供本地化提示。
export function reviewErrorMessage(error: unknown): string {
  if (!isAxiosError(error)) return ''
  const data = error.response?.data
  return reviewMessage(data?.message) || reviewMessage(data?.error?.message)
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

// 保留每个渠道的审核记录，手动送审资格由服务端按当前渠道独立判定。
export async function listVirtualAssets(
  params: { source_asset_id: string } | { start_idx: number },
  signal: AbortSignal
) {
  const { data } = await api.get<{
    assets: VirtualAsset[]
    already_submitted?: boolean
    review_message?: string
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
  if (data.review_message) {
    data.review_message =
      reviewMessage(data.review_message) ||
      t('Review is unavailable. Please contact an administrator.')
  }
  return data
}

// 原件与链接共用送审接口，渠道由后端预查确定。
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
    const message = reviewErrorMessage(error)
    if (message) throw new Error(message)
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
