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
import { useQuery } from '@tanstack/react-query'
import DOMPurify from 'dompurify'

import { api } from '@/lib/api'
import { isLikelyHtml } from '@/lib/content-format'

import type { LegalDocumentResponse } from './types'

export type LegalDocumentKey = 'user-agreement' | 'privacy-policy'

/** 注册与公开页共享已发布的正文。失败留在当前页面重试，保留正在填写的表单。 */
export function useLegalDocument(key: LegalDocumentKey, enabled = true) {
  const query = useQuery({
    queryKey: [key],
    enabled,
    retry: false,
    staleTime: 10 * 60 * 1000,
    queryFn: async () => {
      const { status, data } = await api.get<LegalDocumentResponse>(
        `/api/${key}`,
        {
          timeout: 10_000,
          skipBusinessError: true,
          // 由下方统一判断响应，避免全局 500 跳转丢失已填内容。
          validateStatus: () => true,
          skipErrorHandler: true,
        }
      )
      const content = typeof data?.data === 'string' ? data.data.trim() : ''
      if (status !== 200 || data?.success !== true || !content) {
        throw new Error(`Cannot load ${key}`)
      }
      // 空的 HTML 模板或仅含样式、脚本的响应不能作为已发布正文。
      if (isLikelyHtml(content)) {
        const text = DOMPurify.sanitize(content, {
          ALLOWED_TAGS: [],
          RETURN_DOM_FRAGMENT: true,
        }).textContent
        if (!text?.trim()) throw new Error(`Empty document: ${key}`)
      }
      return content
    },
  })
  return {
    enabled,
    content: enabled && query.isSuccess ? query.data : '',
    loading: enabled && query.isFetching,
    retry: query.refetch,
  }
}
