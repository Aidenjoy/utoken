import { useQuery } from '@tanstack/react-query'

import { api } from '@/lib/api'

export type Fields = Record<
  string,
  string | number | boolean | number[] | string[] | null
>
export type Campaign = {
  ID: string
  Revision: number
  Status: string
  Code: string
  Runtime: string
  UpdateTime: string
  Rule: { Data: Fields }
  Proposal: { Data: Fields | null }
  Paid: number
  People: number
  Reserved: number
  Released: number
  Remaining: number
}
export type Config = { Revision: number; Settings: { Data: Fields } }
export type Row = Record<string, unknown>
export type Page = { Rows: Row[]; Total: number }

const base = '/api/operation/admin/'

// Queries are scoped to the operator so protected data never crosses logins.
export function useOperation<T>(resource: string, uid: number) {
  return useQuery({
    queryKey: ['operation', uid, resource],
    queryFn: async () => {
      const { data } = await api.get<{
        success: boolean
        data: T
        message: string
      }>(resource.startsWith('/') ? resource : base + resource)
      if (!data.success) throw new Error(data.message)
      return data.data
    },
    retry: false,
  })
}

// Every mutation carries a request identifier. The caller supplies the stable ledger key.
export async function write(action: string, payload: Row) {
  const { data } = await api.post(
    action.startsWith('/') ? action : base + action,
    { RequestID: crypto.randomUUID(), ...payload },
    { headers: { 'X-Operation': '1' } }
  )
  if (!data.success) throw new Error(data.message)
  return data.data
}
