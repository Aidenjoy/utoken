import { useQuery } from '@tanstack/react-query'

import { readBusiness } from '@/lib/operation-client'
import { useAuthStore } from '@/stores/auth-store'

type Offer = {
  Business: string
  Code: string
  Model: string
  Service: string
  Spec: string
  Unit: string
  Maximum: number
  Price: number
  Minimum: number
  Points: number
}

type Catalog = { Offers: Offer[] }

// The optional points catalog must not interrupt creation using a personal key.
export function useBillingCatalog() {
  const uid = useAuthStore((s) => s.auth.user?.id)
  return useQuery({
    queryKey: ['billing-catalog', uid],
    enabled: !!uid,
    retry: false,
    refetchInterval: 20000,
    queryFn: ({ signal }) =>
      readBusiness<Catalog>('/api/billing/catalog', {
        signal,
        skipBusinessError: true,
        skipErrorHandler: true,
      }),
  })
}
