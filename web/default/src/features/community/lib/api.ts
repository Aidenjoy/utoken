import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useRef } from 'react'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

type Result<T> = { success: boolean; data: T; message: string }
type Command = { action: string; body: Record<string, unknown> }
const publicBase = '/api/community/'
const adminBase = '/api/operation/community/'

// Never reuse a cached gallery or a moderation view across sessions or roles.
export function useCommunity<T>(path: string, admin = false, enabled = true) {
  const user = useAuthStore((s) => s.auth.user)
  const url = path.startsWith('/api/')
    ? path
    : (admin ? adminBase : publicBase) + path
  const query = useQuery({
    queryKey: [admin ? 'operation' : 'community', user?.id, user?.role, url],
    enabled: !!user?.id && enabled,
    retry: false,
    gcTime: 0,
    refetchInterval: 30000,
    queryFn: async ({ signal }) => {
      const { data } = await api.get<Result<T>>(url, {
        signal,
        disableDuplicate: true,
        skipBusinessError: true,
      })
      if (!data.success) throw new Error(data.message)
      return data.data
    },
  })
  return { ...query, data: query.isError || !enabled ? undefined : query.data }
}

// Keep a request ID across uncertain retries of the same action and body.
export function useChange<T = boolean>(admin = false) {
  const client = useQueryClient()
  const last = useRef<{ payload: string; id: string } | null>(null)
  return useMutation({
    retry: false,
    mutationFn: async (input: Command) => {
      const payload = JSON.stringify(input)
      if (last.current?.payload !== payload) {
        last.current = { payload, id: crypto.randomUUID() }
      }
      const { data } = await api.post<Result<T>>(
        (admin ? adminBase : publicBase) + input.action,
        { ...input.body, RequestID: last.current.id },
        { headers: { 'X-Operation': '1' } }
      )
      last.current = null
      if (!data.success) throw new Error(data.message)
      return data.data
    },
    // Refetching may unmount a deleted or blocked detail view. Allow its success callback to navigate first.
    onSuccess: () => {
      void Promise.all([
        client.invalidateQueries({ queryKey: ['community'] }),
        client.invalidateQueries({ queryKey: ['inbox'] }),
        admin
          ? client.invalidateQueries({ queryKey: ['operation'] })
          : undefined,
      ])
    },
  })
}
