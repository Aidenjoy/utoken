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
import { api } from '@/lib/api'

import { buildReconFormData } from './lib/recon'
import type {
  UpstreamReconApiResponse,
  UpstreamReconChannelOption,
  UpstreamReconResult,
  UpstreamReconRunParams,
} from './types'

// 上游对账接口全部挂在 /api/operations 组（AdminAuth + 运营工作台权限）。
// run/export 为无状态 multipart：export 携带同一份文件由后端重新对账，
// 因此对账可能较慢，超时放宽到 120s（默认 10s 不够）。
const RECON_TIMEOUT_MS = 120000

export async function fetchUpstreamReconChannels(): Promise<
  UpstreamReconApiResponse<UpstreamReconChannelOption[]>
> {
  const res = await api.get('/api/operations/upstream-recon/channels', {
    disableDuplicate: true,
  })
  return res.data
}

export async function downloadUpstreamReconTemplate(): Promise<void> {
  const res = await api.get('/api/operations/upstream-recon/template', {
    responseType: 'blob',
    disableDuplicate: true,
  })
  triggerBlobDownload(res.data as Blob, 'upstream-recon-template.xlsx')
}

export async function runUpstreamRecon(
  params: UpstreamReconRunParams,
  file: File
): Promise<UpstreamReconApiResponse<UpstreamReconResult>> {
  const res = await api.post(
    '/api/operations/upstream-recon/run',
    buildReconFormData(params, file),
    {
      headers: { 'Content-Type': 'multipart/form-data' },
      timeout: RECON_TIMEOUT_MS,
      disableDuplicate: true,
    }
  )
  return res.data
}

export async function exportUpstreamRecon(
  params: UpstreamReconRunParams,
  file: File
): Promise<void> {
  const res = await api.post(
    '/api/operations/upstream-recon/export',
    buildReconFormData(params, file),
    {
      headers: { 'Content-Type': 'multipart/form-data' },
      responseType: 'blob',
      timeout: RECON_TIMEOUT_MS,
      disableDuplicate: true,
    }
  )
  const blob = res.data as Blob
  // 后端业务错误以 HTTP 200 + JSON 返回；blob 场景需识别并抛出中文信息。
  if (blob.type.includes('application/json')) {
    const text = await blob.text()
    let message = ''
    try {
      message = (JSON.parse(text) as { message?: string }).message ?? ''
    } catch {
      // 非 JSON 内容按通用导出失败处理
    }
    throw new Error(message || 'Export failed')
  }
  triggerBlobDownload(blob, 'upstream-recon-result.xlsx')
}

function triggerBlobDownload(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = filename
  document.body.appendChild(anchor)
  anchor.click()
  anchor.remove()
  URL.revokeObjectURL(url)
}
