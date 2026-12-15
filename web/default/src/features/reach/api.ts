import { useQuery } from '@tanstack/react-query'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import type { Entry, Placement } from './types'

type Result<T> = { success: boolean; data: T }

const options = {
  timeout: 8000,
  skipBusinessError: true,
  skipErrorHandler: true,
}

// A failed placement query must leave the underlying creative workspace usable.
export function useReach<T>(path: string, active = true) {
  const uid = useAuthStore((s) => s.auth.user?.id)
  return useQuery({
    queryKey: ['rewards', uid, 'reach', path],
    enabled: active && !!uid,
    retry: false,
    gcTime: 0,
    refetchInterval: 30000,
    refetchOnWindowFocus: true,
    queryFn: async ({ signal }) => {
      try {
        const { data } = await api.get<Result<T>>(`/api/reach${path}`, {
          ...options,
          signal,
          disableDuplicate: true,
        })
        return data.success ? data.data : null
      } catch {
        return null
      }
    },
  })
}

export async function requestPopup(context: Placement, trigger: string) {
  try {
    const { data } = await api.post<Result<Entry | null>>(
      '/api/reach/open',
      { ...context, Trigger: trigger },
      { ...options, headers: { 'X-Operation': '1' } }
    )
    return data.success ? data.data : null
  } catch {
    return null
  }
}

// Keep navigation and dismissal independent of the analytics endpoint.
export async function track(
  action: 'view' | 'click' | 'read' | 'close',
  item: Entry,
  context: Placement
) {
  try {
    const response = await fetch(`/api/reach/${action}`, {
      method: 'POST',
      keepalive: true,
      credentials: 'same-origin',
      headers: { 'X-Operation': '1', 'Content-Type': 'application/json' },
      body: JSON.stringify({
        ID: item.ID,
        Revision: item.Revision,
        Ticket: item.Ticket,
        ...context,
      }),
    })
    return response.ok && !!((await response.json()) as Result<unknown>).success
  } catch {
    return false
  }
}
