import { useQuery } from '@tanstack/react-query'
import { api } from '@/lib/api'

type Capability = 'text' | 'image' | 'video' | 'audio'

export function useAvailableModels(category: Capability) {
  return useQuery({
    queryKey: ['creative-models', category],
    queryFn: async () => {
      const { data } = await api.get('/api/creative/models', { params: { category } })
      if (!data.success || !Array.isArray(data.data)) {
        throw new Error(data.message)
      }
      return (data.data as { model: string }[]).map(({ model }) => ({
        value: model,
        label: model,
      }))
    },
    staleTime: 60_000,
  })
}
