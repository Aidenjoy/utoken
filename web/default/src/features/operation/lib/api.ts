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
// 名称只属于当前页，原始账号编号仍用于关联和提交。
export type Usernames = Record<string, string>
export type Page = { Rows: Row[]; Total: number; Usernames?: Usernames }

const base = '/api/operation/admin/'

// Queries are scoped to the operator so protected data never crosses logins.
export function useOperation<T>(resource: string, uid: number, enabled = true) {
  return useQuery({
    enabled,
    queryKey: ['operation', uid, resource],
    queryFn: ({ signal }) =>
      readBusiness<T>(resource.startsWith('/') ? resource : base + resource, {
        signal,
      }),
    // 用户、账户和流水权限可动态撤销，离开后不复用敏感记录。
    ...(/^(audit|users|account|records|batches)\?/.test(resource) && {
      staleTime: 0,
      gcTime: 0,
    }),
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
