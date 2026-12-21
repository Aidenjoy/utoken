import { useQuery } from '@tanstack/react-query'

import { useAuthStore } from '@/stores/auth-store'

import { getDirectorSettings } from '../api'

export const DIRECTOR_SETTINGS_QUERY_KEY = ['director', 'settings'] as const

/** 按用户共享模型绑定。读取完成前或失败时不展示个人服务和旧计费入口。 */
export function useDirectorSettings() {
  const uid = useAuthStore((s) => s.auth.user?.id)
  const query = useQuery({
    queryKey: [...DIRECTOR_SETTINGS_QUERY_KEY, uid],
    queryFn: getDirectorSettings,
    enabled: !!uid,
    retry: false,
  })
  const data = query.isSuccess && query.data.success ? query.data.data : null
  return {
    settings: data?.settings,
    isPending: query.isPending,
    legacyModels: !!data && !data.channelOnly,
  }
}
