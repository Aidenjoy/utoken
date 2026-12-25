import { useQuery } from '@tanstack/react-query'

import { readBusiness } from '@/lib/operation-client'

import type { Permissions } from './permissions'

// 所有画布入口复用服务端过滤的权限。加载失败时只收起画布入口，不能降级放开。
export function usePermissions(uid: number) {
  return useQuery({
    queryKey: ['operation', uid, 'canvas-access'],
    queryFn: ({ signal }) =>
      readBusiness<Permissions>('/api/canvas/permissions', {
        signal,
        skipBusinessError: true,
        skipErrorHandler: true,
      }),
    enabled: !!uid,
    staleTime: 0,
    refetchOnWindowFocus: true,
    refetchInterval: 30000,
    gcTime: 0,
    retry: false,
  })
}
