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

// 只有确认使用旧部署时才查询积分目录，单渠道不轮询报价。
export function useBillingCatalog(enabled = true) {
  const uid = useAuthStore((s) => s.auth.user?.id)
  return useQuery({
    queryKey: ['billing-catalog', uid],
    enabled: !!uid && enabled,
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
