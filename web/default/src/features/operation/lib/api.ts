import { useQuery } from '@tanstack/react-query'

import { type Row, readBusiness, write as send } from '@/lib/operation-client'

export type { Row }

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
export type Page = { Rows: Row[]; Total: number }

const base = '/api/operation/admin/'

// Queries are scoped to the operator so protected data never crosses logins.
export function useOperation<T>(resource: string, uid: number) {
  return useQuery({
    queryKey: ['operation', uid, resource],
    queryFn: ({ signal }) =>
      readBusiness<T>(resource.startsWith('/') ? resource : base + resource, {
        signal,
      }),
    // 写入来源包括画布和支付等独立页面，回到日志时重新读取最新记录。
    ...(resource.startsWith('audit?') && { staleTime: 0, gcTime: 0 }),
    retry: false,
  })
}

// Preserve relative admin paths for the existing console.
export function write(action: string, payload: Row, inlineError = false) {
  return send(
    action.startsWith('/') ? action : base + action,
    payload,
    inlineError
  )
}
