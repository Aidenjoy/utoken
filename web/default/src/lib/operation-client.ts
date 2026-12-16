import { api, type ApiRequestConfig } from '@/lib/api'

export type Row = Record<string, unknown>
export type BusinessResponse<T> = { success: boolean; data: T; message: string }

// Domain hooks own their query keys, cache lifetimes and polling policy.
export async function readBusiness<T>(url: string, config: ApiRequestConfig) {
  const { data } = await api.get<BusinessResponse<T>>(url, config)
  if (!data.success) throw new Error(data.message)
  return data.data
}

// Every mutation carries a request identifier. The caller supplies the stable ledger key.
export async function write(action: string, payload: Row) {
  const { data } = await api.post(
    action,
    { RequestID: crypto.randomUUID(), ...payload },
    { headers: { 'X-Operation': '1' } }
  )
  if (!data.success) throw new Error(data.message)
  return data.data
}
