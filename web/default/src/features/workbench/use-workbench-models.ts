import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import {
  useAvailableModels,
  type ModelOption,
} from '@/features/model-services/use-available-models'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

type Offer = {
  Business: string
  Code: string
  Model: string
  Spec: string
  Points: number
}

// Keep the selected user model first. A platform choice always requires an explicit quote.
export function useWorkbenchModels() {
  const { t } = useTranslation()
  const uid = useAuthStore((s) => s.auth.user?.id)
  const { options } = useAvailableModels('image')
  const { data } = useQuery({
    queryKey: ['workbench-prices', uid],
    queryFn: async () => {
      const { data } = await api.get('/api/billing/catalog')
      return (data.data?.Offers ?? []) as Offer[]
    },
    retry: false,
    refetchInterval: 20000,
  })
  const extra: ModelOption[] = (data ?? [])
    .filter((x) => x.Business === 'workbench')
    .map((x) => ({
      value: `points:${x.Code}`,
      label: [t('Billing points'), x.Model, x.Spec, x.Points].join(' · '),
      model: x.Model,
      serviceId: 0,
      serviceName: t('Billing points'),
      categorySource: 'manual',
    }))
  return {
    options: extra.length
      ? [
          ...options.map((x) => ({
            ...x,
            label: `${t('Billing legacy')} · ${x.label}`,
          })),
          ...extra,
        ]
      : options,
  }
}
