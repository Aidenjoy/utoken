import { isAxiosError } from 'axios'
import { t } from 'i18next'

import { api, type ApiRequestConfig } from '@/lib/api'

export type Row = Record<string, unknown>
export type BusinessResponse<T> = { success: boolean; data: T; message: string }

// Domain hooks own their query keys, cache lifetimes and polling policy.
export async function readBusiness<T>(url: string, config: ApiRequestConfig) {
  const { data } = await api.get<BusinessResponse<T>>(url, config)
  if (!data.success) throw new Error(data.message)
  return data.data
}

// 局域网 HTTP 页面可能没有 randomUUID。保留安全随机源，生成后端认可的请求标识。
export function operationRequestId() {
  if (typeof crypto.randomUUID === 'function') return crypto.randomUUID()
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), (byte) =>
    byte.toString(16).padStart(2, '0')
  ).join('')
}

// Every mutation carries a request identifier. The caller supplies the stable ledger key.
export async function write(action: string, payload: Row, inlineError = false) {
  const { data } = await api
    .post(
      action,
      { RequestID: operationRequestId(), ...payload },
      {
        headers: { 'X-Operation': '1' },
        skipBusinessError: inlineError,
        skipErrorHandler: inlineError,
      }
    )
    .catch((err: unknown) => {
      if (!inlineError || !isAxiosError(err)) throw err
      throw new Error(operationMessage(err.response?.data?.message))
    })
  if (!data.success) throw new Error(operationMessage(data.message))
  return data.data
}

// 网关可能返回结构化错误，确认框只呈现可读的业务提示。
function operationMessage(message: unknown) {
  if (
    typeof message !== 'string' ||
    !message.trim() ||
    /^\s*[[{<]/.test(message)
  ) {
    return t('Request failed')
  }
  return message
}
