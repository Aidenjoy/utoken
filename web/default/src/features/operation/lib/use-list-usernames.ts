import { useQuery } from '@tanstack/react-query'
import { createContext, useContext } from 'react'

import { readBusiness } from '@/lib/operation-client'

import type { Usernames } from './api'

// 只有当前操作人具备目录权限时，才允许查询手填名单中的账号。
export const DirectoryOperator = createContext(0)

// 手填名单回显与批量导入共用目录查询，不存在或已注销的用户不会出现在结果中。
export async function lookupUsernames(ids: number[], signal?: AbortSignal) {
  const names: Usernames = {}
  for (let i = 0; i < ids.length; i += 200) {
    const batch = ids.slice(i, i + 200)
    const result = await readBusiness<{ Usernames: Usernames }>(
      `/api/operation/admin/users?ids=${batch.join(',')}`,
      { signal, skipBusinessError: true, skipErrorHandler: true }
    )
    Object.assign(names, result.Usernames)
  }
  return names
}

// 合并当前可见的新旧名单，分批查重。区分待加载、读取失败和未授权，便于复核时提示。
export function useListUsernames(...lists: unknown[]) {
  const uid = useContext(DirectoryOperator)
  const ids = [
    ...new Set(
      lists
        .flat()
        .filter(
          (id): id is number =>
            typeof id === 'number' && Number.isSafeInteger(id) && id > 0
        )
    ),
  ].sort((a, b) => a - b)
  const query = useQuery({
    queryKey: ['operation', uid, 'list-usernames', ids],
    enabled: !!uid && ids.length > 0,
    gcTime: 0,
    retry: false,
    queryFn: ({ signal }) => lookupUsernames(ids, signal),
  })
  return {
    names: query.isError ? undefined : query.data,
    loading: query.isLoading,
    failed: query.isError,
    restricted: !uid && ids.length > 0,
    retry: query.refetch,
  }
}

export type UserLookup = ReturnType<typeof useListUsernames>
