import { useMutation, useQueryClient } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { api } from '@/lib/api'
import { operationRequestId } from '@/lib/operation-client'

import { base } from './api'

// Reuse the same join key across uncertain outcomes, never retry a write automatically.
export function useParticipation() {
  const client = useQueryClient()
  const keys = useRef(new Map<string, string>())
  const { t } = useTranslation()
  return useMutation({
    retry: false,
    mutationFn: async ({
      action,
      id,
    }: {
      action: 'join' | 'checkin' | 'claim'
      id: string
    }) => {
      if (!keys.current.has(id)) keys.current.set(id, operationRequestId())
      const { data } = await api.post(
        base + action,
        { ID: id, request_key: keys.current.get(id) },
        {
          headers: { 'X-Operation': '1' },
          timeout: 8000,
          skipBusinessError: true,
        }
      )
      if (!data.success) throw new Error(data.message)
      keys.current.delete(id)
      if (
        Array.isArray(data.data) &&
        data.data.every((row: { Status: string }) => row.Status === 'limited')
      ) {
        return t('Limit reached')
      }
      if (action === 'checkin') return t('Check-in recorded')
      return t('Request recorded')
    },
    onSuccess: (message) => {
      toast.success(message)
    },
    onError: (error) => {
      // HTTP errors are already handled by the shared interceptor.
      if (isAxiosError(error)) return
      toast.error(error.message || t('Check the latest status before retrying.'))
    },
    onSettled: () => client.invalidateQueries({ queryKey: ['rewards'] }),
  })
}
export type Participation = ReturnType<typeof useParticipation>
