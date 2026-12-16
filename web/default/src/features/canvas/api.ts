import { useQuery } from '@tanstack/react-query'

import { api } from '@/lib/api'
import { type BusinessResponse, readBusiness } from '@/lib/operation-client'
import { useAuthStore } from '@/stores/auth-store'

export type Offer = {
  Code: string
  Model: string
  Service: string
  Capability: string
  CanvasMode: string
  Unit: string
  Spec: string
  Maximum: number
  Price: number
  InputLimit: number
  InputPrice: number
  Quantity: number
  Revision: number
  Original: number
  Rate: number
  Points: number
  Free: boolean
  Promotion: boolean
  MemberOnly: boolean
  Quote: string
}
export type Catalog = {
  UserID: number
  Balance: string
  Frozen: string
  Level: string
  EndsAt: number
  Offers: Offer[]
}
export type Draft = {
  Key: string
  After: string
  UseParentText?: boolean
  Code: string
  Quantity: number
  Prompt: string
  Image?: File
  Mask?: File
  Audio?: File
}
export type Node = Omit<Draft, 'Audio' | 'Image' | 'Mask'> & {
  ID: string
  Model: string
  Spec: string
  CanvasMode: string
  Capability: string
  Status: string
  Points: number
  Frozen: number
  Settled: number
  Returned: number
  InputTokens: number
  OutputTokens: number
  Results: string[] | null
}
export type Run = {
  ID: string
  RequestID: string
  CreatedAt: string
  Nodes: Node[]
  Total: number
  Frozen: number
  Settled: number
  Returned: number
}
export type Estimate = { Total: number; Offers: Offer[] }
const base = '/api/canvas/'

// Keep workflow queries scoped to the signed-in account, including after re-login.
export function useCanvas<T>(resource: string, interval: number) {
  const uid = useAuthStore((s) => s.auth.user?.id)
  return useQuery({
    queryKey: ['canvas', uid, resource],
    enabled: !!uid,
    retry: false,
    refetchInterval: interval,
    queryFn: ({ signal }) => readBusiness<T>(base + resource, { signal }),
  })
}

export async function canvasWrite<T>(action: string, body: unknown) {
  const { data } = await api.post<BusinessResponse<T>>(base + action, body, {
    headers: { 'X-Operation': '1' },
    skipBusinessError: true,
  })
  if (!data.success) throw new Error(data.message)
  return data.data
}

// A quoted request is sent unchanged on retries, including its idempotency key.
export async function readMedia(file?: File) {
  if (!file) return ''
  const reader = new FileReader()
  const encoded = await new Promise<string>((resolve, reject) => {
    reader.addEventListener('load', () => resolve(String(reader.result)))
    reader.addEventListener('error', () => reject(reader.error))
    reader.readAsDataURL(file)
  })
  return encoded.replace(/^data:audio\/(x-wav|wave);/, 'data:audio/wav;')
}
